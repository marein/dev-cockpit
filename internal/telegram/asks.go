package telegram

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/chatbot"
)

const (
	// labelRunes is what a button shows of an option. A question with a
	// longer option lists its options in full above the buttons.
	labelRunes = 40
	// rowRunes is how much text a row of buttons holds, a question whose
	// options take more shows one per row.
	rowRunes = 30
	// maxData is what Telegram carries back of a button, in bytes.
	maxData = 64
)

// keyboard is the buttons under a message of the bot, row by row. An empty
// one takes the buttons a message had away.
type keyboard struct {
	Rows [][]button `json:"inline_keyboard"`
}

// button carries what it does and the id it acts on, never text, back to
// the bot as its callback data.
type button struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}

func noKeys() keyboard { return keyboard{Rows: [][]button{}} }

// idShape is an id a button carries: an answer's or an approval's.
var idShape = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,48}$`)

// optionShape is an option a pick carries, "<question>-<option>".
var optionShape = regexp.MustCompile(`^[0-9]{1,2}-[0-9]{1,2}$`)

// callbackData is what a button that acts on value carries, false where it
// does not fit what Telegram carries.
func callbackData(act chatbot.Act, value string) (string, bool) {
	data := string(act) + " " + value
	return data, idShape.MatchString(value) && len(data) <= maxData
}

// readData is a button's callback data as the click it stands for. Telegram
// hands it back as the button carried it, but a client may send any, so
// only the acts the bot's buttons do and ids of their shape count.
func readData(data string) (act chatbot.Act, value, option string, ok bool) {
	if len(data) > maxData {
		return "", "", "", false
	}
	action, value, found := strings.Cut(data, " ")
	if !found || !idShape.MatchString(value) {
		return "", "", "", false
	}
	if option, pick := strings.CutPrefix(action, string(chatbot.ActPick)); pick {
		return chatbot.ActPick, value, option, optionShape.MatchString(option)
	}
	if coder, start := strings.CutPrefix(action, string(chatbot.ActStart)); start {
		return chatbot.ActStart, value, coder, idShape.MatchString(coder)
	}
	switch act := chatbot.Act(action); act {
	case chatbot.ActSend, chatbot.ActApprove, chatbot.ActDecline:
		return act, value, "", true
	}
	return "", "", "", false
}

// callback is a click on a button of the bot.
type callback struct {
	ID      string   `json:"id"`
	From    *user    `json:"from"`
	Message *message `json:"message"`
	Data    string   `json:"data"`
}

// clicked hands a click to the core, which lets only members decide.
// Telegram waits for an answer to every click: one the core did not answer
// with a note is answered empty. The poll loop alone calls it, and Note
// answers within it.
func (r *session) clicked(q callback) {
	r.answering = q.ID
	defer func() {
		if r.answering != "" {
			r.answer(q.ID, "")
		}
	}()
	act, value, option, ok := readData(q.Data)
	if !ok || q.From == nil || q.From.IsBot || q.Message == nil {
		return
	}
	m := q.Message
	thread := ""
	if m.Topic && m.Thread > 0 {
		thread = id(m.Thread)
	}
	r.bot.Clicked(chatbot.Click{ID: q.ID, User: id(q.From.ID), Channel: id(m.Chat.ID), Thread: thread, Ref: id(m.ID), Act: act, Value: value, Option: option})
}

// answer answers a click, with a short note only the one who clicked sees.
func (r *session) answer(query, words string) {
	r.answering = ""
	params := map[string]any{"callback_query_id": query}
	if words != "" {
		params["text"] = chatbot.Cut(words, 200)
	}
	if err := r.api.call(r.ctx, "answerCallbackQuery", params, nil); err != nil {
		log.Printf("telegram: a click could not be answered: %v", err)
	}
}

// Note answers whoever clicked alone: in the answer to their click while
// it waits, else in a message of the chat the click came from.
func (r *session) Note(c chatbot.Click, words string) {
	if c.ID != "" && c.ID == r.answering {
		r.answer(c.ID, words)
		return
	}
	r.Say(c.Channel, c.Thread, words)
}

func (r *session) Refuse(c chatbot.Click, o chatbot.Owner) {
	words := "Only the owner of this bot can decide."
	if !o.In(r.Team()) {
		words = "Only the owner of this bot can decide, and it has none yet."
	}
	r.Note(c, words)
}

// Words is a form for one's own words, which Telegram has not: a message in
// the topic answers.
func (r *session) Words(chatbot.Click, chatbot.Tie, chatbot.Ask) error {
	return errors.New("Write the answer as a message in the topic.")
}

// shape is a short fingerprint of a message's text and buttons, so a
// message is put in place again only where what it shows changed.
func shape(text string, keys keyboard) string {
	encoded, _ := json.Marshal(keys)
	sum := sha256.Sum256(append([]byte(text+"\x00"), encoded...))
	return hex.EncodeToString(sum[:8])
}

// fitted is the lines of html where they fit in one message, else the same
// lines in plain words, cut to fit. whole says nothing was cut.
func fitted(html, plain []string) (text string, whole bool) {
	if text := strings.Join(html, "\n"); utf8.RuneCountInString(text) <= textLimit {
		return text, true
	}
	return esc(chatbot.Cut(strings.Join(plain, "\n"), textLimit)), false
}

// lines gathers a message as HTML and as plain words side by side.
type lines struct{ html, plain []string }

func (l *lines) add(open, text, close string) {
	l.html, l.plain = append(l.html, open+esc(text)+close), append(l.plain, text)
}

// ShowAsk shows the questions of an answer. Open: each question, its
// options as buttons, the picks marked, a note beside it, and Send answers.
// A question with a long option lists its options above the buttons.
// Answered: each question with its answer and no buttons. Passed: the
// questions and that they were not answered.
func (r *session) ShowAsk(t chatbot.Tie, ref, message string, ask chatbot.Ask, was string) (string, string, error) {
	open := !ask.Answered && !ask.Passed
	several := len(ask.Questions) > 1
	send, keyed := callbackData(chatbot.ActSend, message)
	var l lines
	keys := noKeys()
	done := 0
	for q, question := range ask.Questions {
		pick := chatbot.Pick{}
		if q < len(ask.Picks) {
			pick = ask.Picks[q]
		}
		if len(pick.Options) > 0 || strings.TrimSpace(pick.Text) != "" {
			done++
		}
		head, prefix := question.Text, ""
		if several {
			head, prefix = strconv.Itoa(q+1)+". "+question.Text, strconv.Itoa(q+1)+" · "
		}
		l.add("<b>", head, "</b>")
		if !open {
			answerLines(&l, question, pick, ask.Answered)
			continue
		}
		if !keyed || slices.ContainsFunc(question.Options, func(o string) bool { return utf8.RuneCountInString(o) > labelRunes }) {
			for o, option := range question.Options {
				l.add("", strconv.Itoa(o+1)+". "+option, "")
			}
		}
		if question.Multi {
			l.add("<i>", "Pick one or more.", "</i>")
		}
		if text := strings.TrimSpace(pick.Text); text != "" {
			word := "Note"
			if len(pick.Options) == 0 {
				word = "Your answer"
			}
			l.add("<i>", word+": "+chatbot.Cut(chatbot.OneLine(text, 2000), 300), "</i>")
		}
		var row []button
		for o, option := range question.Options {
			label := prefix + chatbot.Cut(chatbot.Flat(option), labelRunes)
			if slices.Contains(pick.Options, o) {
				label = "✓ " + label
			}
			data, _ := callbackData(chatbot.ActPick+chatbot.Act(strconv.Itoa(q)+"-"+strconv.Itoa(o)), message)
			row = append(row, button{Text: label, Data: data})
		}
		keys.Rows = append(keys.Rows, packed(row)...)
	}
	switch {
	case ask.Answered:
		l.add("<i>", "Answered.", "</i>")
	case ask.Passed:
		l.add("<i>", "Not answered.", "</i>")
	case keyed:
		l.add("<i>", fmt.Sprintf("%d of %d answered. Pick, then Send answers, or write the answer here.", done, len(ask.Questions)), "</i>")
		keys.Rows = append(keys.Rows, []button{{Text: "Send answers", Data: send}})
	default:
		l.add("<i>", "Answer in the cockpit, or write the answer here.", "</i>")
	}
	if !open || !keyed {
		keys = noKeys()
	}
	text, _ := fitted(l.html, l.plain)
	now := shape(text, keys)
	if ref != "" && now == was {
		return ref, now, nil
	}
	if ref != "" {
		return ref, now, r.edit(t.Channel, ref, text, keys)
	}
	ref, err := r.send(t.Channel, t.Thread, text, &keys)
	return ref, now, err
}

// packed lays the buttons of a question out: side by side where all of
// them fit in one row, else one per row.
func packed(buttons []button) [][]button {
	width := 0
	for _, b := range buttons {
		width += utf8.RuneCountInString(b.Text) + 4
	}
	if width <= rowRunes && len(buttons) <= 4 {
		return [][]button{buttons}
	}
	rows := make([][]button, len(buttons))
	for i, b := range buttons {
		rows[i] = []button{b}
	}
	return rows
}

// answerLines is how one question was answered, in the words the page
// shows.
func answerLines(l *lines, question chatbot.Question, pick chatbot.Pick, answered bool) {
	if !answered {
		return
	}
	switch {
	case len(pick.Options) == 0:
		l.add("", "Your answer: "+pick.Text, "")
		return
	case question.Multi:
		for o, option := range question.Options {
			box := "☐ "
			if slices.Contains(pick.Options, o) {
				box = "☑ "
			}
			l.add("", box+option, "")
		}
	default:
		if o := pick.Options[0]; o >= 0 && o < len(question.Options) {
			l.add("", "Answer: "+question.Options[o], "")
		}
	}
	if pick.Text != "" {
		l.add("", "Note: "+pick.Text, "")
	}
}

// PostApproval posts an approval with Approve and Decline. Approve stands
// only under a message that shows the whole action: one too long for a
// message, or with a value the cockpit cut, offers Decline alone and leaves
// Approve to the cockpit, so Approve never settles what the topic did not
// show.
func (r *session) PostApproval(t chatbot.Tie, a chatbot.Approval) (string, error) {
	l := lines{html: []string{"<b>" + esc(a.What) + "</b>"}, plain: []string{a.What}}
	for _, row := range a.Rows {
		label := chatbot.Flat(row.Label)
		switch {
		case row.Note:
			l.add("<i>", row.Value, "</i>")
		case row.Code:
			if label != "" {
				l.add("<b>", label, "</b>")
			}
			l.add("<pre>", row.Value, "</pre>")
		default:
			l.html, l.plain = append(l.html, "<b>"+esc(label)+":</b> "+esc(row.Value)), append(l.plain, label+": "+row.Value)
		}
	}
	text, whole := fitted(l.html, l.plain)
	whole = whole && !slices.ContainsFunc(a.Rows, func(row chatbot.Row) bool { return row.Cut })
	approve, keyed := callbackData(chatbot.ActApprove, a.ID)
	decline, _ := callbackData(chatbot.ActDecline, a.ID)
	keys := noKeys()
	switch {
	case !keyed:
		text += "\n<i>Approve or decline it in the cockpit.</i>"
	case whole:
		keys.Rows = [][]button{{{Text: "Approve", Data: approve}, {Text: "Decline", Data: decline}}}
	default:
		text += "\n<i>Too long to show in full. Approve it in the cockpit.</i>"
		keys.Rows = [][]button{{{Text: "Decline", Data: decline}}}
	}
	return r.send(t.Channel, t.Thread, text, &keys)
}

// AskCoder asks in a topic for the coder of its new assistant, with a button
// per coder. A button carries the coder and the message that waits.
func (r *session) AskCoder(t chatbot.Tie, coders []chatbot.Coder) (string, error) {
	var row []button
	for _, co := range coders {
		if data, ok := callbackData(chatbot.ActStart+chatbot.Act(co.ID), t.Wait.At); ok {
			row = append(row, button{Text: chatbot.Cut(co.Name, labelRunes), Data: data})
		}
	}
	keys := keyboard{Rows: packed(row)}
	return r.send(t.Channel, t.Thread, "<b>"+esc(chatbot.CoderQuestion)+"</b>", &keys)
}

// ShowClosed shows how a post closed, its buttons gone.
func (r *session) ShowClosed(t chatbot.Tie, ref, line, words string) error {
	return r.edit(t.Channel, ref, "<b>"+esc(line)+"</b>\n<i>"+esc(words)+"</i>", noKeys())
}
