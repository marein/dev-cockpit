package web

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/approval"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/web/render"
)

const (
	quoteLongLines     = 4
	quoteLongRunes     = 260
	maxQuoteInputBytes = assistant.MaxPromptBytes * 4
)

type quoteInput struct {
	MessageID string `json:"messageId"`
	Text      string `json:"text"`
	Comment   string `json:"comment"`
	Whole     bool   `json:"whole"`
}

func parseQuoteInputs(raw string) ([]assistant.MessageQuote, error) {
	if len(raw) > maxQuoteInputBytes {
		return nil, errors.New("The quotes are too long.")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var inputs []quoteInput
	if err := json.Unmarshal([]byte(raw), &inputs); err != nil || inputs == nil {
		return nil, errors.New("The quotes could not be read.")
	}
	if len(inputs) == 0 {
		return nil, nil
	}
	out := make([]assistant.MessageQuote, 0, len(inputs))
	for _, in := range inputs {
		out = append(out, assistant.MessageQuote{
			MessageID: in.MessageID,
			Text:      in.Text,
			Comment:   in.Comment,
			Whole:     in.Whole,
		})
	}
	return out, nil
}

func quoteViews(quotes []assistant.MessageQuote, coderID, base string) []render.ChatQuoteView {
	if len(quotes) == 0 {
		return nil
	}
	out := make([]render.ChatQuoteView, 0, len(quotes))
	for _, q := range quotes {
		out = append(out, quoteView(q, coderID, base))
	}
	return out
}

func quoteView(q assistant.MessageQuote, coderID, base string) render.ChatQuoteView {
	tone, icon := quoteAppearance(q)
	jump := ""
	if base != "" && q.MessageID != "" {
		jump = base + "?from=" + url.QueryEscape(q.MessageID) + "#message-" + url.PathEscape(q.MessageID)
	}
	view := render.ChatQuoteView{
		MessageID: q.MessageID,
		Role:      string(q.Role),
		Author:    quoteAuthor(q, coderID),
		Headline:  q.Headline,
		Tone:      tone,
		Icon:      icon,
		Text:      q.Text,
		Comment:   q.Comment,
		Whole:     q.Whole,
		Long:      quoteIsLong(q.Text),
		URL:       jump,
	}
	if q.Comment != "" {
		view.CommentHTML = plainTextHTML(q.Comment)
	}
	return view
}

func quoteAuthor(q assistant.MessageQuote, coderID string) string {
	if q.Author != "" {
		return q.Author
	}
	switch q.Role {
	case assistant.RoleUser:
		return "You"
	case assistant.RoleAssistant:
		return render.CoderLabel(coderID)
	default:
		return "Cockpit"
	}
}

func quoteAppearance(q assistant.MessageQuote) (tone, icon string) {
	switch q.NoteSource {
	case assistant.NoteCheck:
		switch assistant.Verdict(q.NoteVerdict) {
		case assistant.VerdictDone:
			return "done", "ti-steering-wheel"
		case assistant.VerdictBlocked:
			return "blocked", "ti-steering-wheel"
		case assistant.VerdictExpired:
			return "info", "ti-steering-wheel-off"
		default:
			return "info", "ti-steering-wheel"
		}
	case assistant.NoteCompose:
		switch q.NoteVerdict {
		case assistant.ComposeKindDone:
			return "done", "ti-brand-docker"
		case assistant.ComposeKindFailed:
			return "failed", "ti-brand-docker"
		default:
			return "info", "ti-brand-docker"
		}
	case assistant.NoteApproval:
		switch q.NoteVerdict {
		case approval.Done:
			return "done", "ti-shield-check"
		case approval.Failed:
			return "failed", "ti-shield-check"
		default:
			return "info", "ti-shield-check"
		}
	case assistant.NoteEvent:
		return "event", "ti-bolt"
	}
	switch q.Role {
	case assistant.RoleUser:
		return "user", "ti-user"
	case assistant.RoleAssistant:
		return "assistant", "ti-sparkles"
	default:
		return "info", "ti-info-circle"
	}
}

func quoteIsLong(text string) bool {
	return strings.Count(text, "\n") >= quoteLongLines || utf8.RuneCountInString(text) > quoteLongRunes
}

func (s *Server) assistantDraftQuoteViews(current assistant.Instance, draft assistant.Draft) []render.ChatQuoteView {
	out := make([]render.ChatQuoteView, 0, len(draft.Quotes))
	if len(draft.Quotes) == 0 {
		return out
	}
	present := make(map[string]bool, len(current.Messages))
	for _, m := range current.Messages {
		present[m.ID] = true
	}
	base := "/assistants/" + current.ID
	for _, q := range draft.Quotes {
		if !present[q.MessageID] {
			continue
		}
		out = append(out, quoteView(q, current.CoderID, base))
	}
	return out
}

func (s *Server) assistantDraftQuotes(current assistant.Instance, draft assistant.Draft) string {
	quotes := s.assistantDraftQuoteViews(current, draft)
	if len(quotes) == 0 {
		return ""
	}
	out, err := json.Marshal(quotes)
	if err != nil {
		return ""
	}
	return string(out)
}
