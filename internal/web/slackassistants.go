package web

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"

	"github.com/marein/dev-cockpit/internal/approval"
	"github.com/marein/dev-cockpit/internal/askpass"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/slack"
)

// SlackAssistants is the assistants as the Slack bot uses them: a message of
// its owner or a user they invited starts one the way the page's New does and
// goes into one the way its composer sends, naming who wrote it, with its
// files stored the way the composer stores them, and the bot reads a thread
// and the files its answers link the way the page shows them.
func (s *Server) SlackAssistants() slack.Assistants { return slackAssistants{s: s} }

type slackAssistants struct{ s *Server }

func (a slackAssistants) New() (string, error) {
	created, _, err := a.s.startAssistant(assistant.Handover{})
	return created.ID, err
}

var errSlackFileLarge = errors.New("That file is too large.")

func (a slackAssistants) Attach(id, name string, size int64, src io.Reader) (string, error) {
	limit := a.s.maxUploadBytes()
	if size > limit {
		return "", errSlackFileLarge
	}
	dir, err := a.s.assistants.UploadDir(id)
	if err != nil {
		return "", err
	}
	saved, err := a.s.workspace.SaveUpload(dir, name, http.MaxBytesReader(nil, io.NopCloser(src), limit))
	var large *http.MaxBytesError
	switch {
	case errors.As(err, &large):
		return "", errSlackFileLarge
	case err != nil:
		log.Printf("slack: a file of a member could not be stored: %v", err)
		return "", errors.New("The file could not be stored.")
	}
	return saved.Name, nil
}

func (a slackAssistants) Send(id string, p slack.Prompt) (string, error) {
	if err := a.s.assistantWriteGuard(id); err != nil {
		return "", err
	}
	attachments, err := a.s.assistantAttachments(id, p.Files)
	if err != nil {
		return "", err
	}
	var others *assistant.Others
	if len(p.Others) > 0 {
		others = &assistant.Others{Where: p.Where}
		for _, m := range p.Others {
			others.Messages = append(others.Messages, assistant.OtherMessage{Name: m.Name, Bot: m.Bot, User: m.Member, At: m.At, Text: m.Text, Files: m.Files})
		}
	}
	run, err := a.s.assistants.PromptWith(id, p.Text, slackFrom(p.From), others, attachments)
	return run.UserMessageID, err
}

// slackFrom is where in Slack a message was written and by whom, the way
// the assistant reads it and the page shows it.
func slackFrom(from slack.From) *assistant.From {
	return &assistant.From{Source: assistant.FromSlack, Place: from.Place, Author: from.Name}
}

func (a slackAssistants) File(id, link string) (string, error) {
	rel, ok := workspaceLink(link)
	if !ok {
		return "", errors.New("No file of the workspace.")
	}
	return a.s.workspace.ResolveWorkspaceFile(id, rel)
}

func (a slackAssistants) Title(id string) string {
	if current, err := a.s.assistants.Get(id); err == nil && current.Title != "" {
		return current.Title
	}
	return assistant.DefaultTitle
}

func (a slackAssistants) Stamps() map[string]string {
	stamps := map[string]string{}
	for _, entry := range a.s.assistants.List() {
		stamps[entry.ID] = fmt.Sprintf("%d %d %t", entry.MessageCount, entry.LastMessageAt.UnixNano(), entry.Running)
	}
	return stamps
}

func (a slackAssistants) Read(id string) (slack.Thread, bool) {
	current, err := a.s.assistants.Get(id)
	if err != nil {
		return slack.Thread{}, false
	}
	thread := slack.Thread{Working: current.Running || !a.s.assistants.RunningSince(id).IsZero()}
	var drafts map[string][]assistant.Pick
	for i, m := range current.Messages {
		out := slackMessage(m)
		if choices, ok := m.Choices(); ok {
			if drafts == nil {
				draft, _ := a.s.assistants.Draft(id)
				drafts = draft.Answers
			}
			out.Ask = slackAsk(current.Messages, i, choices, drafts[m.ID])
		}
		thread.Messages = append(thread.Messages, out)
	}
	return thread, true
}

// slackAsk is the questions of the answer at index the way the page's card
// shows them: the picks sent once answered, the picks of the draft while
// open, none once the thread moved on past them.
func slackAsk(messages []assistant.Message, index int, choices assistant.Choices, draft []assistant.Pick) *slack.Ask {
	picks, answered, passed := assistant.Answered(messages, index)
	if !answered && !passed {
		picks = draft
	}
	ask := &slack.Ask{Fence: choices.Fence, Answered: answered, Passed: passed}
	for q, question := range choices.Questions {
		ask.Questions = append(ask.Questions, slack.Question{Text: question.Text, Options: question.Options, Multi: question.Multi})
		pick := slack.Pick{}
		if q < len(picks) {
			pick = slack.Pick{Options: picks[q].Picked(), Text: picks[q].Text}
		}
		ask.Picks = append(ask.Picks, pick)
	}
	return ask
}

func (a slackAssistants) Keep(id, message string, picks []slack.Pick) error {
	return a.s.keepAnswers(id, message, a.picks(id, message, picks))
}

func (a slackAssistants) Answer(id, message string, picks []slack.Pick, from slack.From) (string, error) {
	run, err := a.s.sendAnswers(id, message, a.picks(id, message, picks), slackFrom(from))
	return run.UserMessageID, err
}

// picks are picks of Slack as the page posts them: one per question, the
// option picked, or the options where the question takes several. The
// service checks them against the questions like the page's.
func (a slackAssistants) picks(id, message string, picks []slack.Pick) []assistant.Pick {
	multi := map[int]bool{}
	if current, err := a.s.assistants.Get(id); err == nil {
		if i := slices.IndexFunc(current.Messages, func(m assistant.Message) bool { return m.ID == message }); i >= 0 {
			if choices, ok := current.Messages[i].Choices(); ok {
				for q, question := range choices.Questions {
					multi[q] = question.Multi
				}
			}
		}
	}
	out := make([]assistant.Pick, len(picks))
	for q, p := range picks {
		out[q] = assistant.Pick{Option: -1, Text: p.Text}
		if len(p.Options) == 1 && !multi[q] {
			out[q].Option = p.Options[0]
		} else {
			out[q].Options = p.Options
		}
	}
	return out
}

func (a slackAssistants) Approvals() []slack.Approval {
	var out []slack.Approval
	for _, w := range a.s.approvals.Waiting() {
		item := slack.Approval{ID: w.ID, Assistant: w.Owner, What: w.What}
		for _, d := range w.Details {
			item.Rows = append(item.Rows, slackRow(d))
		}
		if w.Command != "" {
			command := "$ " + w.Command
			if w.Dir != "" {
				command = w.Dir + "\n" + command
			}
			item.Rows = append(item.Rows, slack.Row{Label: "command", Value: command, Code: true})
		}
		out = append(out, item)
	}
	return out
}

// slackRow is a detail of an approval with every text its dialog shows of
// it, so Approve in Slack hands over nothing the thread did not show: an
// item carries its ID and Place beside its name, which tell two items of one
// name apart.
func slackRow(d askpass.Detail) slack.Row {
	switch d.As {
	case askpass.AsWarning, askpass.AsNote:
		return slack.Row{Value: d.Value, Note: true, Cut: d.Cut}
	case askpass.AsCode, askpass.AsLong:
		return slack.Row{Label: d.Label, Value: d.Value, Code: true, Cut: d.Cut}
	case askpass.AsItem:
		shown := slices.DeleteFunc([]string{d.Value, d.ID, d.Place}, func(s string) bool { return s == "" })
		return slack.Row{Label: d.Label, Value: strings.Join(shown, " · "), Cut: d.Cut}
	}
	return slack.Row{Label: d.Label, Value: d.Value, Cut: d.Cut}
}

var errSlackApprovalGone = errors.New("This approval is no longer open.")

// Decide settles an approval of the assistant the way the page's dialog
// does, through the question it stands as. The first decision wins.
func (a slackAssistants) Decide(id, approvalID string, approve bool) error {
	if !slices.ContainsFunc(a.s.approvals.Waiting(), func(w approval.Approval) bool { return w.ID == approvalID && w.Owner == id }) || a.s.askpassBroker == nil {
		return errSlackApprovalGone
	}
	action := a.s.askpassBroker.Find(askpass.ApprovalKey(approvalID))
	if action == nil {
		return errSlackApprovalGone
	}
	q := action.Question()
	if q == nil || !action.Decide(q.ID, askpass.Decision{Approved: approve}) {
		return errSlackApprovalGone
	}
	return nil
}

// slackMessage is a message of the thread the way the bot forwards it. A
// message that waits in the queue is not settled: it goes once it went out.
func slackMessage(m assistant.Message) slack.Message {
	out := slack.Message{ID: m.ID, At: m.CreatedAt, Text: m.Content, Settled: m.State != assistant.StateStreaming && m.State != assistant.StateQueued}
	switch {
	case m.Role == assistant.RoleUser:
		out.Kind = slack.KindTyped
		if m.Answers != nil {
			out.Answers = m.Answers.Message
		}
		for _, file := range m.Attachments {
			out.Files = append(out.Files, file.Name)
		}
	case m.Compact != nil:
		out.Kind, out.Headline, out.Text = slack.KindNote, compactHeadline(m), ""
	case m.IsNote():
		out.Kind, out.Headline = slack.KindNote, m.Note.Headline
	default:
		out.Kind = slack.KindAnswer
		if m.Origin != nil {
			out.Headline = m.Origin.Headline
		}
		if m.State != assistant.StateComplete {
			out.Ending = m.Error
		}
	}
	return out
}
