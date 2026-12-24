package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/approval"
	"github.com/marein/dev-cockpit/internal/askpass"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/plaintext"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// ChatAssistants is the assistants as the chat bot of source uses them: a
// message of its owner or a user they invited starts one the way the page's
// New does and goes into one the way its composer sends, naming who wrote it
// and where, with its files stored the way the composer stores them, and the
// bot reads a thread and the files its messages carry or link the way the page
// shows them.
func (s *Server) ChatAssistants(source string) chatbot.Assistants {
	return chatAssistants{s: s, source: source}
}

type chatAssistants struct {
	s      *Server
	source string
}

func (a chatAssistants) New(coder string) (string, error) {
	created, _, err := a.s.startAssistant(assistant.Handover{CoderID: coder})
	return created.ID, err
}

func (s *Server) renderDisabledBot(c *gin.Context, path, source string) {
	label := assistant.SourceOf(source).Label
	if c.FullPath() != path {
		s.renderError(c, http.StatusNotFound, "Not found", label+" is not available here.")
		return
	}
	code := http.StatusOK
	if c.Request.Method == http.MethodPost {
		code = http.StatusForbidden
	}
	c.Header("Cache-Control", "no-store")
	c.HTML(code, "settings_bot_disabled", render.DisabledBotData{
		Page:        s.page(c, "Settings", "settings"),
		SettingsNav: s.settingsNav("assistant"),
		Section:     source,
		Label:       label,
	})
}

// coderRefusal is the status a refused coder of a chat bot's tab answers
// with: a coder that is not installed is the request's fault.
func coderRefusal(err error) int {
	if errors.Is(err, chatbot.ErrCoder) {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

func (a chatAssistants) Coders() []chatbot.Coder {
	var out []chatbot.Coder
	for _, co := range a.s.assistantCoderOptions() {
		out = append(out, chatbot.Coder{ID: co.ID, Name: co.Label})
	}
	return out
}

var errChatFileLarge = errors.New("That file is too large.")

func (a chatAssistants) Attach(id, name string, size int64, src io.Reader) (string, error) {
	limit := a.s.maxUploadBytes()
	if size > limit {
		return "", errChatFileLarge
	}
	dir, err := a.s.assistants.UploadDir(id)
	if err != nil {
		return "", err
	}
	saved, err := a.s.workspace.SaveUpload(dir, name, http.MaxBytesReader(nil, io.NopCloser(src), limit))
	var large *http.MaxBytesError
	switch {
	case errors.As(err, &large):
		return "", errChatFileLarge
	case err != nil:
		log.Printf("%s: a file of a member could not be stored: %v", a.source, err)
		return "", errors.New("The file could not be stored.")
	}
	return saved.Name, nil
}

func (a chatAssistants) Send(id string, p chatbot.Prompt) (string, error) {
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
	run, err := a.s.assistants.PromptWith(id, p.Text, a.from(p.From), others, attachments)
	return run.UserMessageID, err
}

// from is where on the chat platform a message was written and by whom, the
// way the assistant reads it and the page shows it.
func (a chatAssistants) from(from chatbot.From) *assistant.From {
	return &assistant.From{Source: a.source, Place: from.Place, Author: from.Name, Voice: from.Voice}
}

var (
	errChatVoiceOff   = errors.New("Speech to text is off in the cockpit.")
	errChatVoiceLarge = errors.New("It is too large to transcribe.")
	errChatVoiceLost  = errors.New("It could not be transcribed.")
	errChatVoiceEmpty = errors.New("No words were heard in it.")
)

// Hear transcribes a voice message with the speech to text the composer's
// talk button uses, within the same size limit, while it is on.
func (a chatAssistants) Hear(ctx context.Context, clip []byte) (string, error) {
	switch {
	case a.s.voiceSTTOffKnown():
		return "", errChatVoiceOff
	case int64(len(clip)) > a.s.maxUploadBytes():
		return "", errChatVoiceLarge
	}
	transcript, err := a.s.voice.Transcribe(ctx, clip)
	if err != nil {
		log.Printf("%s: a voice message could not be transcribed: %v", a.source, err)
		return "", errChatVoiceLost
	}
	text := strings.TrimSpace(transcript.Text)
	if text == "" {
		return "", errChatVoiceEmpty
	}
	return text, nil
}

func (a chatAssistants) File(id, link string) (string, error) {
	_, real, ok := a.s.workspace.ResolveWorkspaceLink(id, link)
	if !ok {
		return "", errors.New("No file of the workspace.")
	}
	return real, nil
}

func (a chatAssistants) Title(id string) string {
	if current, err := a.s.assistants.Get(id); err == nil && current.Title != "" {
		return current.Title
	}
	return assistant.DefaultTitle
}

func (a chatAssistants) Stamps() map[string]string {
	stamps := map[string]string{}
	for _, entry := range a.s.assistants.List() {
		stamps[entry.ID] = fmt.Sprintf("%d %d %t", entry.MessageCount, entry.LastMessageAt.UnixNano(), entry.Running)
	}
	return stamps
}

func (a chatAssistants) Read(id string) (chatbot.Thread, bool) {
	current, err := a.s.assistants.Get(id)
	if err != nil {
		return chatbot.Thread{}, false
	}
	thread := chatbot.Thread{Working: current.Running || !a.s.assistants.RunningSince(id).IsZero()}
	var drafts map[string][]assistant.Pick
	for i, m := range current.Messages {
		out := chatMessage(m)
		if out.Kind != chatbot.KindTyped {
			out.Text = a.s.workspace.LinkSpaces(id, out.Text)
		}
		for f := range out.Files {
			out.Files[f].Path = a.s.attachmentPath(id, m.Attachments[f])
		}
		if choices, ok := m.Choices(); ok {
			if drafts == nil {
				draft, _ := a.s.assistants.Draft(id)
				drafts = draft.Answers
			}
			out.Ask = chatAsk(current.Messages, i, choices, drafts[m.ID])
		}
		thread.Messages = append(thread.Messages, out)
	}
	return thread, true
}

// chatAsk is the questions of the answer at index the way the page's card
// shows them: the picks sent once answered, the picks of the draft while
// open, none once the thread moved on past them.
func chatAsk(messages []assistant.Message, index int, choices assistant.Choices, draft []assistant.Pick) *chatbot.Ask {
	picks, answered, passed := assistant.Answered(messages, index)
	if !answered && !passed {
		picks = draft
	}
	ask := &chatbot.Ask{Fence: choices.Fence, Answered: answered, Passed: passed}
	for q, question := range choices.Questions {
		ask.Questions = append(ask.Questions, chatbot.Question{Text: question.Text, Options: question.Options, Multi: question.Multi})
		pick := chatbot.Pick{}
		if q < len(picks) {
			pick = chatbot.Pick{Options: picks[q].Picked(), Text: picks[q].Text}
		}
		ask.Picks = append(ask.Picks, pick)
	}
	return ask
}

func (a chatAssistants) Keep(id, message string, picks []chatbot.Pick) error {
	return a.s.keepAnswers(id, message, a.picks(id, message, picks))
}

func (a chatAssistants) Answer(id, message string, picks []chatbot.Pick, from chatbot.From) (string, error) {
	run, err := a.s.sendAnswers(id, message, a.picks(id, message, picks), a.from(from))
	return run.UserMessageID, err
}

// picks are the picks of a chat as the page posts them: one per question,
// the option picked, or the options where the question takes several. The
// service checks them against the questions like the page's.
func (a chatAssistants) picks(id, message string, picks []chatbot.Pick) []assistant.Pick {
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

func (a chatAssistants) Approvals() []chatbot.Approval {
	var out []chatbot.Approval
	for _, w := range a.s.approvals.Waiting() {
		item := chatbot.Approval{ID: w.ID, Assistant: w.Owner, What: w.What}
		for _, d := range w.Details {
			item.Rows = append(item.Rows, chatRow(d))
		}
		if w.Command != "" {
			command := "$ " + w.Command
			if w.Dir != "" {
				command = w.Dir + "\n" + command
			}
			item.Rows = append(item.Rows, chatbot.Row{Label: "command", Value: command, Code: true})
		}
		out = append(out, item)
	}
	return out
}

// chatRow is a detail of an approval with every text its dialog shows of
// it, so Approve in a chat hands over nothing the thread did not show: an
// item carries its ID and Place beside its name, which tell two items of one
// name apart.
func chatRow(d askpass.Detail) chatbot.Row {
	switch d.As {
	case askpass.AsWarning, askpass.AsNote:
		return chatbot.Row{Value: d.Value, Note: true, Cut: d.Cut}
	case askpass.AsCode, askpass.AsLong:
		return chatbot.Row{Label: d.Label, Value: d.Value, Code: true, Cut: d.Cut}
	case askpass.AsItem:
		shown := slices.DeleteFunc([]string{d.Value, d.ID, d.Place}, func(s string) bool { return s == "" })
		return chatbot.Row{Label: d.Label, Value: strings.Join(shown, " · "), Cut: d.Cut}
	}
	return chatbot.Row{Label: d.Label, Value: d.Value, Cut: d.Cut}
}

var errChatApprovalGone = errors.New("This approval is no longer open.")

// Decide settles an approval of the assistant the way the page's dialog
// does, through the question it stands as. The first decision wins.
func (a chatAssistants) Decide(id, approvalID string, approve bool) error {
	if !slices.ContainsFunc(a.s.approvals.Waiting(), func(w approval.Approval) bool { return w.ID == approvalID && w.Owner == id }) || a.s.askpassBroker == nil {
		return errChatApprovalGone
	}
	action := a.s.askpassBroker.Find(askpass.ApprovalKey(approvalID))
	if action == nil {
		return errChatApprovalGone
	}
	q := action.Question()
	if q == nil || !action.Decide(q.ID, askpass.Decision{Approved: approve}) {
		return errChatApprovalGone
	}
	return nil
}

// chatQuotes are the quotes of a user's message, each passage cut like its
// folded card. A chat has readers beside the owner, so it reads Owner, not You.
func chatQuotes(quotes []assistant.MessageQuote) []chatbot.Quote {
	var out []chatbot.Quote
	for _, q := range quotes {
		of := "Cockpit"
		switch {
		case q.File != "":
			of = "From " + plaintext.Visible(q.File)
		case q.Headline != "":
			of = q.Headline
		case q.Role == assistant.RoleAssistant:
			of = "Assistant"
		case q.Role == assistant.RoleUser && q.Author != "":
			of = q.Author
		case q.Role == assistant.RoleUser:
			of = guestOwner
		}
		out = append(out, chatbot.Quote{Of: of, Text: quoteStart(q.Text), Reply: q.Comment})
	}
	return out
}

// chatMessage is a message of the thread the way the bot forwards it. A
// message that waits in the queue is not settled: it goes once it went out.
func chatMessage(m assistant.Message) chatbot.Message {
	out := chatbot.Message{ID: m.ID, At: m.CreatedAt, Text: m.Content, Settled: m.State != assistant.StateStreaming && m.State != assistant.StateQueued}
	switch {
	case m.Role == assistant.RoleUser:
		out.Kind, out.Quotes = chatbot.KindTyped, chatQuotes(m.Quotes)
		if m.From != nil {
			out.Source = assistant.SourceOf(m.From.Source).Label
			if m.From.Source == assistant.FromLink {
				out.Guest = m.From.Author
			}
		}
		if m.Answers != nil {
			out.Answers = m.Answers.Message
		}
		for _, file := range m.Attachments {
			out.Files = append(out.Files, chatbot.File{Name: file.Name})
		}
	case m.Compact != nil:
		out.Kind, out.Headline, out.Text = chatbot.KindNote, compactHeadline(m), ""
	case m.IsNote():
		out.Kind, out.Headline = chatbot.KindNote, m.Note.Headline
	default:
		out.Kind = chatbot.KindAnswer
		if m.Origin != nil {
			out.Headline = m.Origin.Headline
		}
		if m.State != assistant.StateComplete {
			out.Ending = m.Error
		}
	}
	return out
}
