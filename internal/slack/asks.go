package slack

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/markdown"
)

// labelRunes is what a button shows of an option. A question with a longer
// option lists its options in full and numbers the buttons.
const labelRunes = 60

const askForm = "ask-form"

// ShowAsk shows the questions of an answer. Open: a row of buttons under each
// question, the picks marked, what was written beside it, Send answers and a
// button for a note or one's own words. Answered: each question with its
// answer. Passed: the questions and that they were not answered.
func (r *session) ShowAsk(t chatbot.Tie, ts, message string, ask chatbot.Ask, was string) (string, string, error) {
	open := !ask.Answered && !ask.Passed
	var blocks []block
	var lines []string
	done := 0
	for q, question := range ask.Questions {
		pick := chatbot.Pick{}
		if q < len(ask.Picks) {
			pick = ask.Picks[q]
		}
		if len(pick.Options) > 0 || strings.TrimSpace(pick.Text) != "" {
			done++
		}
		lines = append(lines, markdown.MrkdwnEscape(question.Text))
		head := "*" + markdown.MrkdwnEscape(question.Text) + "*"
		if !open {
			blocks = append(blocks, section(chatbot.Cut(head+answerLines(question, pick, ask.Answered), sectionLimit)))
			continue
		}
		long := slices.ContainsFunc(question.Options, func(o string) bool { return utf8.RuneCountInString(o) > labelRunes })
		if long {
			for o, option := range question.Options {
				head += "\n" + strconv.Itoa(o+1) + ". " + markdown.MrkdwnEscape(option)
			}
		}
		blocks = append(blocks, section(chatbot.Cut(head, sectionLimit)))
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
			buttons = append(buttons, button(chatbot.Cut(label, labelRunes+2), chatbot.ActPick+chatbot.Act(strconv.Itoa(q)+"-"+strconv.Itoa(o)), message, style))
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
			notes = append(notes, word+": "+markdown.MrkdwnEscape(chatbot.Cut(chatbot.OneLine(text, 2000), 300)))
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
			actions("ask", button("Send answers", chatbot.ActSend, message, "primary"), button("Note or own words", chatbot.ActWords, message, "")),
			contextLine(fmt.Sprintf("%d of %d answered.", done, len(ask.Questions))))
	}
	now := shape(blocks)
	if ts != "" && now == was {
		return ts, now, nil
	}
	ts, err := r.send(t.Channel, t.Thread, ts, chatbot.Cut("Questions: "+strings.Join(lines, " "), 3000), blocks)
	return ts, now, err
}

// answerLines is how one question was answered, in the words the page shows.
func answerLines(question chatbot.Question, pick chatbot.Pick, answered bool) string {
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

// formPlace is where a form belongs, carried through Slack in the form.
type formPlace struct {
	Channel string `json:"c"`
	Thread  string `json:"t"`
	Message string `json:"m"`
}

func (r *session) Words(c chatbot.Click, t chatbot.Tie, ask chatbot.Ask) error {
	if c.ID == "" {
		return errors.New("Slack sent nothing to open the form with.")
	}
	place, _ := json.Marshal(formPlace{Channel: t.Channel, Thread: t.Thread, Message: c.Value})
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
	return r.api.call(r.ctx, "views.open", r.tokens.Bot, url.Values{"trigger_id": {c.ID}, "view": {string(view)}}, nil)
}

func (r *session) formSent(in interaction) {
	var place formPlace
	if json.Unmarshal([]byte(in.View.PrivateMetadata), &place) != nil {
		return
	}
	words := map[int]string{}
	for id, fields := range in.View.State.Values {
		q, err := strconv.Atoi(strings.TrimPrefix(id, "q"))
		if field, ok := fields["words"]; ok && err == nil && id == "q"+strconv.Itoa(q) {
			words[q] = field.Value
		}
	}
	r.bot.Write(chatbot.Click{User: in.User.ID, Channel: place.Channel, Thread: place.Thread, Value: place.Message}, words)
}

// PostApproval posts an approval the way the thread shows it while it waits:
// the line it is read by and its rows, whole, with Approve and Decline.
// Nothing of a row is cut on the way. One too long for a message of Slack,
// or with a row the cockpit cut, offers Decline alone and leaves Approve to
// the cockpit, so Approve never settles what the thread did not show.
func (r *session) PostApproval(t chatbot.Tie, a chatbot.Approval) (string, error) {
	texts := []string{"*" + markdown.MrkdwnEscape(a.What) + "*"}
	var notes []string
	for _, row := range a.Rows {
		value := markdown.MrkdwnEscape(row.Value)
		label := markdown.MrkdwnEscape(chatbot.Flat(row.Label))
		switch {
		case row.Note:
			notes = append(notes, chatbot.Flat(value))
		case row.Code:
			if label != "" {
				texts = append(texts, "*"+label+"*")
			}
			texts = append(texts, fence+"\n"+value+"\n"+fence)
		default:
			texts = append(texts, "*"+label+":* "+value)
		}
	}
	note := strings.Join(notes, " ")
	blocks, fits := sections(texts, maxBlocks-3)
	whole := fits && utf8.RuneCountInString(note) <= sectionLimit && !slices.ContainsFunc(a.Rows, func(row chatbot.Row) bool { return row.Cut })
	if note != "" {
		blocks = append(blocks, contextLine(chatbot.Cut(note, sectionLimit)))
	}
	var buttons []block
	if whole {
		buttons = append(buttons, button("Approve", chatbot.ActApprove, a.ID, "primary"))
	} else {
		blocks = append(blocks, contextLine("Too long to show in full. Approve it in the cockpit."))
	}
	blocks = append(blocks, actions("approval", append(buttons, button("Decline", chatbot.ActDecline, a.ID, "danger"))...))
	return r.send(t.Channel, t.Thread, "", chatbot.Cut("Approval needed: "+markdown.MrkdwnEscape(a.What), 3000), blocks)
}

func (r *session) ShowClosed(t chatbot.Tie, ts, line, words string) error {
	line = markdown.MrkdwnEscape(line)
	_, err := r.send(t.Channel, "", ts, chatbot.Cut(words+" "+line, 3000), []block{section(chatbot.Cut("*"+line+"*", sectionLimit)), contextLine(words)})
	return err
}

// AskCoder asks in a thread for the coder of its new assistant, with a
// button per coder.
func (r *session) AskCoder(t chatbot.Tie, coders []chatbot.Coder) (string, error) {
	var buttons []block
	for _, co := range coders {
		buttons = append(buttons, button(chatbot.Cut(co.Name, labelRunes), chatbot.ActStart+chatbot.Act(co.ID), t.Wait.At, ""))
	}
	line := markdown.MrkdwnEscape(chatbot.CoderQuestion)
	return r.send(t.Channel, t.Thread, "", line, []block{section("*" + line + "*"), actions("coder", buttons...)})
}
