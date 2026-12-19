package slack

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/markdown"
)

// maxAsks bounds the questions a thread keeps following, the oldest go.
const maxAsks = 20

// labelRunes is what a button shows of an option. A question with a longer
// option lists its options in full and numbers the buttons.
const labelRunes = 60

const (
	askPick  = "ask-pick-"
	askSend  = "ask-send"
	askWords = "ask-words"
	askForm  = "ask-form"
)

// askBlocks are the questions of an answer the way Slack shows them, and the
// text a notification reads. Open: a row of buttons under each question, the
// picks marked, what was written beside it, Send answers and a button for a
// note or one's own words. Answered: each question with its answer. Passed:
// the questions and that they were not answered.
func askBlocks(message string, ask Ask) (string, []block) {
	open := !ask.Answered && !ask.Passed
	var blocks []block
	var lines []string
	done := 0
	for q, question := range ask.Questions {
		pick := Pick{}
		if q < len(ask.Picks) {
			pick = ask.Picks[q]
		}
		if len(pick.Options) > 0 || strings.TrimSpace(pick.Text) != "" {
			done++
		}
		lines = append(lines, markdown.MrkdwnEscape(question.Text))
		head := "*" + markdown.MrkdwnEscape(question.Text) + "*"
		if !open {
			blocks = append(blocks, section(cut(head+answerLines(question, pick, ask.Answered), sectionLimit)))
			continue
		}
		long := slices.ContainsFunc(question.Options, func(o string) bool { return utf8.RuneCountInString(o) > labelRunes })
		if long {
			for o, option := range question.Options {
				head += "\n" + strconv.Itoa(o+1) + ". " + markdown.MrkdwnEscape(option)
			}
		}
		blocks = append(blocks, section(cut(head, sectionLimit)))
		var buttons []block
		for o, option := range question.Options {
			label := option
			if long {
				label = strconv.Itoa(o + 1)
			}
			style := ""
			if slices.Contains(pick.Options, o) {
				label, style = "✓ "+label, "primary"
			}
			buttons = append(buttons, button(cut(label, labelRunes+2), askPick+strconv.Itoa(q)+"-"+strconv.Itoa(o), message, style))
		}
		blocks = append(blocks, actions("q"+strconv.Itoa(q), buttons...))
		var notes []string
		if question.Multi {
			notes = append(notes, "Pick one or more.")
		}
		if text := strings.TrimSpace(pick.Text); text != "" {
			word := "Note"
			if len(pick.Options) == 0 {
				word = "Your answer"
			}
			notes = append(notes, word+": "+markdown.MrkdwnEscape(cut(oneLine(text, 2000), 300)))
		}
		if len(notes) > 0 {
			blocks = append(blocks, contextLine(strings.Join(notes, " ")))
		}
	}
	switch {
	case ask.Answered:
		blocks = append(blocks, contextLine("Answered."))
	case ask.Passed:
		blocks = append(blocks, contextLine("Not answered."))
	default:
		blocks = append(blocks,
			actions("ask", button("Send answers", askSend, message, "primary"), button("Note or own words", askWords, message, "")),
			contextLine(fmt.Sprintf("%d of %d answered.", done, len(ask.Questions))))
	}
	return cut("Questions: "+strings.Join(lines, " "), 3000), blocks
}

// answerLines is how one question was answered, in the words the page shows.
func answerLines(question Question, pick Pick, answered bool) string {
	if !answered {
		return ""
	}
	var b strings.Builder
	switch {
	case len(pick.Options) == 0:
		b.WriteString("\nYour answer: " + markdown.MrkdwnEscape(pick.Text))
		return b.String()
	case question.Multi:
		for o, option := range question.Options {
			box := "☐ "
			if slices.Contains(pick.Options, o) {
				box = "☑ "
			}
			b.WriteString("\n" + box + markdown.MrkdwnEscape(option))
		}
	default:
		if o := pick.Options[0]; o >= 0 && o < len(question.Options) {
			b.WriteString("\nAnswer: " + markdown.MrkdwnEscape(question.Options[o]))
		}
	}
	if pick.Text != "" {
		b.WriteString("\nNote: " + markdown.MrkdwnEscape(pick.Text))
	}
	return b.String()
}

// openAsk finds the questions of message in a thread's assistant while they
// still take answers, refusing in the words the member reads otherwise.
func (r *session) openAsk(t tie, message string) (Ask, error) {
	thread, alive := r.svc.apps.Read(t.Assistant)
	if !alive {
		return Ask{}, errors.New("This assistant was deleted.")
	}
	i := slices.IndexFunc(thread.Messages, func(m Message) bool { return m.ID == message })
	if i < 0 || thread.Messages[i].Ask == nil {
		return Ask{}, errors.New("These questions no longer exist.")
	}
	ask := *thread.Messages[i].Ask
	if ask.Answered || ask.Passed {
		return Ask{}, errors.New("These questions are already answered.")
	}
	return ask, nil
}

// askClicked acts on a button of the questions of an answer: a pick, Send
// answers, or Note or own words, which opens a form. The picks are kept and
// sent the way the page keeps and sends them, the answers from the member
// by.
func (r *session) askClicked(in interaction, t tie, by member, action, message string) {
	ask, err := r.openAsk(t, message)
	if err == nil {
		switch {
		case action == askSend:
			_, err = r.svc.apps.Answer(t.Assistant, message, ask.Picks, From{Place: r.place(event{Channel: t.Channel}), Name: r.person(by.User).text})
		case action == askWords:
			err = r.openForm(in.TriggerID, t, message, ask)
		default:
			err = r.pick(t, message, ask, strings.TrimPrefix(action, askPick))
		}
	}
	if err != nil {
		r.ephemeral(t.Channel, in.User.ID, t.Thread, err.Error())
	}
	r.kicked()
}

// pick picks an option, "<question>-<option>": the one a question takes,
// or one more or one less of a question that takes several.
func (r *session) pick(t tie, message string, ask Ask, which string) error {
	qs, os, _ := strings.Cut(which, "-")
	q, qErr := strconv.Atoi(qs)
	o, oErr := strconv.Atoi(os)
	if qErr != nil || oErr != nil || q < 0 || q >= len(ask.Questions) || o < 0 || o >= len(ask.Questions[q].Options) {
		return errors.New("That option does not exist.")
	}
	picks := slices.Clone(ask.Picks)
	for len(picks) < len(ask.Questions) {
		picks = append(picks, Pick{})
	}
	options := slices.Clone(picks[q].Options)
	switch {
	case !ask.Questions[q].Multi:
		options = []int{o}
	case slices.Contains(options, o):
		options = slices.DeleteFunc(options, func(x int) bool { return x == o })
	default:
		options = append(options, o)
		slices.Sort(options)
	}
	picks[q].Options = options
	return r.svc.apps.Keep(t.Assistant, message, picks)
}

// formPlace is where a form of own words belongs, carried through Slack in
// the form itself.
type formPlace struct {
	Channel string `json:"c"`
	Thread  string `json:"t"`
	Message string `json:"m"`
}

// openForm opens the form a note or one's own words for each question are
// written in, holding what was written so far.
func (r *session) openForm(trigger string, t tie, message string, ask Ask) error {
	if trigger == "" {
		return errors.New("Slack sent nothing to open the form with.")
	}
	place, _ := json.Marshal(formPlace{Channel: t.Channel, Thread: t.Thread, Message: message})
	var inputs []block
	for q, question := range ask.Questions {
		field := block{"type": "plain_text_input", "action_id": "words", "multiline": true, "max_length": 2000}
		if q < len(ask.Picks) && ask.Picks[q].Text != "" {
			field["initial_value"] = ask.Picks[q].Text
		}
		inputs = append(inputs, block{"type": "input", "block_id": "q" + strconv.Itoa(q), "optional": true, "label": plainText(question.Text, 2000), "element": field})
	}
	view, _ := json.Marshal(block{
		"type": "modal", "callback_id": askForm, "private_metadata": string(place),
		"title": plainText("Note or own words", 24), "submit": plainText("Save", 24), "close": plainText("Cancel", 24),
		"blocks": inputs,
	})
	return r.api.call(r.ctx, "views.open", r.tokens.Bot, url.Values{"trigger_id": {trigger}, "view": {string(view)}}, nil)
}

// formSent keeps what a member wrote in the form beside the picks.
func (r *session) formSent(in interaction) {
	var place formPlace
	if json.Unmarshal([]byte(in.View.PrivateMetadata), &place) != nil {
		return
	}
	t, ok := r.tieAt(place.Channel, place.Thread)
	if !ok {
		return
	}
	ask, err := r.openAsk(t, place.Message)
	if err == nil {
		picks := slices.Clone(ask.Picks)
		for len(picks) < len(ask.Questions) {
			picks = append(picks, Pick{})
		}
		for q := range ask.Questions {
			if field, ok := in.View.State.Values["q"+strconv.Itoa(q)]["words"]; ok {
				picks[q].Text = field.Value
			}
		}
		err = r.svc.apps.Keep(t.Assistant, place.Message, picks)
	}
	if err != nil {
		r.ephemeral(t.Channel, in.User.ID, t.Thread, err.Error())
	}
	r.kicked()
}

// postAsk posts the questions of an answer into its thread and follows them
// from then on.
func (r *session) postAsk(t tie, m Message) (string, error) {
	text, blocks := askBlocks(m.ID, *m.Ask)
	ts, err := r.send(t.Channel, t.Thread, "", text, blocks)
	if err != nil {
		return "", err
	}
	line := ""
	for _, q := range m.Ask.Questions {
		line += " " + q.Text
	}
	r.svc.mu.Lock()
	r.svc.changeTie(t.key(), func(t *tie) {
		t.Asks = append(t.Asks, shown{ID: m.ID, TS: ts, Shape: shape(blocks), Line: oneLine(line, headlineRunes)})
		if len(t.Asks) > maxAsks {
			t.Asks = t.Asks[len(t.Asks)-maxAsks:]
		}
	})
	r.svc.mu.Unlock()
	return ts, nil
}

// followAsks puts the questions a thread posted in place again where what
// they show changed: a pick, an answer, a move past them, on either side.
// Questions whose answer is gone, its assistant too, show they were not
// answered. Questions that show their end are followed no more.
func (r *session) followAsks(t tie, messages []Message) {
	for _, posted := range t.Asks {
		if posted.Done {
			continue
		}
		i := slices.IndexFunc(messages, func(m Message) bool { return m.ID == posted.ID })
		if i < 0 || messages[i].Ask == nil {
			text, blocks := closedBlocks(posted.Line, "Not answered.")
			if _, err := r.send(t.Channel, "", posted.TS, text, blocks); err != nil {
				log.Printf("slack: the questions of the assistant %s could not be put in place: %v", t.Assistant, err)
				if !refused(err) {
					continue
				}
			}
			r.askShown(t, posted.ID, posted.Shape, true)
			continue
		}
		ask := *messages[i].Ask
		text, blocks := askBlocks(posted.ID, ask)
		now := shape(blocks)
		if now != posted.Shape {
			if _, err := r.send(t.Channel, "", posted.TS, text, blocks); err != nil {
				log.Printf("slack: the questions of the assistant %s could not be put in place: %v", t.Assistant, err)
				if refused(err) {
					r.askShown(t, posted.ID, posted.Shape, true)
				}
				continue
			}
		}
		if done := ask.Answered || ask.Passed; done || now != posted.Shape {
			r.askShown(t, posted.ID, now, done)
		}
	}
}

// askShown notes what the questions of message show now, and done where
// they show their end.
func (r *session) askShown(t tie, message, now string, done bool) {
	r.svc.mu.Lock()
	defer r.svc.mu.Unlock()
	r.svc.changeTie(t.key(), func(t *tie) {
		for i := range t.Asks {
			if t.Asks[i].ID == message {
				t.Asks[i].Shape, t.Asks[i].Done = now, done
			}
		}
	})
}

// openAsks says a thread follows questions that still take answers.
func openAsks(t tie) bool {
	return slices.ContainsFunc(t.Asks, func(a shown) bool { return !a.Done })
}

// askOf is the ts of the questions of message posted in a thread.
func askOf(t tie, message string) string {
	if i := slices.IndexFunc(t.Asks, func(a shown) bool { return a.ID == message }); i >= 0 {
		return t.Asks[i].TS
	}
	return ""
}
