package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/markdown"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// assistantPin sets the pin of one message to the posted state and answers
// the pins as they stand, the reading the pins frame carries to every other
// page of the assistant. A guest reaches no POST of the assistants' tree.
func (s *Server) assistantPin(c *gin.Context, id string) {
	pinned, err := strconv.ParseBool(c.PostForm("pinned"))
	if err != nil {
		s.assistantActionError(c, id, errors.New("Say whether to pin the message."))
		return
	}
	pins, err := s.assistants.SetPin(id, c.PostForm("message"), pinned)
	if err != nil {
		s.assistantActionError(c, id, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"pins": pins})
}

// pinView is the pin of a message for its bubble, nil where it cannot be
// pinned. owner renders the control, a guest sees the mark alone.
func pinView(m assistant.Message, pins assistant.Pins, owner bool) *render.ChatPinView {
	if !m.Pinnable() {
		return nil
	}
	return &render.ChatPinView{Pinned: pins.Pinned(m.ID), Rev: pins.Rev, Owner: owner}
}

// handleAssistantPins answers the rows of the pin bar over an assistant's
// thread and its list, which the bar pulls once the thread's stream brings a
// newer reading of the pins or the thread moved.
func (s *Server) handleAssistantPins(c *gin.Context) {
	current, err := s.assistants.Get(c.Param("id"))
	if err != nil {
		c.String(http.StatusNotFound, noAssistant)
		return
	}
	c.HTML(http.StatusOK, "assistant_pins.gohtml", s.ownerPins(c, current))
}

// handleShareAssistantPins is the pin bar a guest's page pulls, the owner's
// without Unpin, every pin landing inside the link.
func (s *Server) handleShareAssistantPins(c *gin.Context) {
	g, _ := guestOf(c)
	c.HTML(http.StatusOK, "assistant_pins.gohtml", s.guestPins(g))
}

func (s *Server) ownerPins(c *gin.Context, current assistant.Instance) render.AssistantPinsData {
	base := "/assistants/" + current.ID
	data := s.pinsData(current, base, "You")
	data.CSRFToken = s.csrfToken(c)
	data.URL = base
	return data
}

func (s *Server) guestPins(g *guest) render.AssistantPinsData {
	data := s.pinsData(g.assistant, guestAssistantURL(g, g.assistant.ID), guestOwner)
	data.Access = g.access
	return data
}

// pinsData is the pin bar of an assistant, each pin with the message it
// points at as the thread holds it, landing on it under base, the page of the
// owner or of a guest's link, the owner's messages by the name owner. The
// reading of the pins holds no message that left the thread.
func (s *Server) pinsData(inst assistant.Instance, base, owner string) render.AssistantPinsData {
	pins := s.assistants.Pins(inst)
	at := make(map[string]int, len(inst.Messages))
	for i, m := range inst.Messages {
		at[m.ID] = i
	}
	data := render.AssistantPinsData{Rev: pins.Rev}
	for _, pin := range pins.Pins {
		if i, ok := at[pin.Message]; ok {
			m := inst.Messages[i]
			if m.Role != assistant.RoleUser {
				m.Content = s.workspace.Files(inst.ID).LinkSpaces(m.Content)
			}
			entry := s.pinEntry(inst.CoderID, m, base, owner)
			entry.Number = len(data.Pins) + 1
			data.Pins = append(data.Pins, entry)
		}
	}
	return data
}

// pinEntry is one pinned message as the bar and its list read it, its text
// as long as a note's preview. A user's words are plain text and stay as typed, the
// Markdown of an answer or a note is reduced to its words.
func (s *Server) pinEntry(coderID string, m assistant.Message, base, owner string) render.AssistantPinView {
	entry := render.AssistantPinView{
		ID:     m.ID,
		Author: render.CoderLabel(coderID),
		Note:   s.assistantNoteView(m.Note, m.Content),
		Time:   machineTime(m.CreatedAt),
		URL:    base + "?from=" + url.QueryEscape(m.ID) + "#message-" + url.PathEscape(m.ID),
	}
	if entry.Note == nil {
		entry.Note = s.assistantNoteView(m.Origin, m.Content)
	}
	text := m.Content
	if m.Role == assistant.RoleUser {
		entry.Author = owner
		if m.From != nil {
			entry.Author = m.From.Author
		}
		if m.Picked != nil {
			text = m.Picked.Note
		}
		text = markdown.Escape(text)
	}
	entry.Text, _ = markdown.Excerpt(text, assistant.PreviewRunes)
	if entry.Text == "" {
		for _, a := range m.Attachments {
			entry.Files = append(entry.Files, a.Name)
		}
	}
	return entry
}
