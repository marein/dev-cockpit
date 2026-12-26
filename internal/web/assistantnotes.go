package web

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/approval"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/markdown"
	"github.com/marein/dev-cockpit/internal/settings"
	"github.com/marein/dev-cockpit/internal/web/render"
)

const assistantThreadSettingsPath = "/settings/assistant/thread"

// noteKind is one kind of message the cockpit writes into a thread unasked.
// Every kind arrives folded until it is switched on.
type noteKind struct {
	ID    string
	Label string
	Hint  string
}

const (
	noteKindDone     = "done"
	noteKindBlocked  = "blocked"
	noteKindStopped  = "stopped"
	noteKindEvent    = "event"
	noteKindCompose  = "compose"
	noteKindApproval = "approval"
)

var noteKinds = []noteKind{
	{ID: noteKindDone, Label: "Done", Hint: "Check found the job done."},
	{ID: noteKindBlocked, Label: "Blocked", Hint: "Check found the coder waiting."},
	{ID: noteKindStopped, Label: "Stopped", Hint: "Job out of checks or time."},
	{ID: noteKindEvent, Label: "Trigger answer", Hint: "Answer to a trigger."},
	{ID: noteKindCompose, Label: "Compose", Hint: "Result of a compose run."},
	{ID: noteKindApproval, Label: "Approval", Hint: "Result of an approval request."},
}

func noteUnfoldKey(id string) string { return "assistant-unfold-" + id }

// NoteUnfolded is whether a kind arrives unfolded. A store that is not there,
// which the handler tests build, leaves every kind folded.
func NoteUnfolded(store *settings.Store, id string) bool {
	if store == nil {
		return false
	}
	for _, kind := range noteKinds {
		if kind.ID == id {
			return store.Get(noteUnfoldKey(id)) == "on"
		}
	}
	return false
}

func setNoteUnfolded(store *settings.Store, kind noteKind, unfolded bool) {
	if store == nil {
		return
	}
	if !unfolded {
		store.Delete(noteUnfoldKey(kind.ID))
		return
	}
	store.Set(noteUnfoldKey(kind.ID), "on")
}

// noteKindOf is the kind a note is switched by. An origin is the note of an
// answer a trigger pushed, whatever its event was. A check writes to the
// thread only when its job closes, so a check of another verdict is an old
// stored report, it has no kind and arrives folded.
func noteKindOf(note *assistant.Note) string {
	switch note.Source {
	case assistant.NoteCheck:
		switch assistant.Verdict(note.Verdict) {
		case assistant.VerdictDone:
			return noteKindDone
		case assistant.VerdictBlocked:
			return noteKindBlocked
		case assistant.VerdictExpired:
			return noteKindStopped
		}
		return ""
	case assistant.NoteCompose:
		return noteKindCompose
	case assistant.NoteApproval:
		return noteKindApproval
	}
	return noteKindEvent
}

func (s *Server) handleSettingsAssistantThread(c *gin.Context) {
	s.renderSettingsAssistantThread(c, http.StatusOK, assistantPaste.form(s.settings))
}

// renderSettingsAssistantThread shows a switch as it was posted, else as it is
// stored.
func (s *Server) renderSettingsAssistantThread(c *gin.Context, code int, paste render.PasteSetting) {
	data := render.SettingsAssistantThreadData{
		Page:        s.page(c, "Settings", "settings"),
		SettingsNav: s.settingsNav("assistant"),
		Section:     "thread",
		Paste:       paste,
	}
	for _, kind := range noteKinds {
		unfolded, posted := postedUnfold(c, kind)
		if !posted {
			unfolded = NoteUnfolded(s.settings, kind.ID)
		}
		data.Kinds = append(data.Kinds, render.NoteKindRow{
			ID:       kind.ID,
			Label:    kind.Label,
			Hint:     kind.Hint,
			Unfolded: unfolded,
		})
	}
	c.HTML(code, "settings_assistant_thread.gohtml", data)
}

// postedUnfold reads the switch of a kind. A hidden field makes an unticked box
// a posted value.
func postedUnfold(c *gin.Context, kind noteKind) (unfolded, posted bool) {
	values := c.PostFormArray("unfold-" + kind.ID)
	if len(values) == 0 {
		return false, false
	}
	return values[len(values)-1] == "1", true
}

// handleSettingsAssistantThreadSave keeps what the form did not post.
func (s *Server) handleSettingsAssistantThreadSave(c *gin.Context) {
	paste, pasted := assistantPaste.posted(c, s.settings)
	if paste.Error != "" {
		s.renderSettingsAssistantThread(c, http.StatusUnprocessableEntity, paste)
		return
	}
	for _, kind := range noteKinds {
		if unfolded, posted := postedUnfold(c, kind); posted {
			setNoteUnfolded(s.settings, kind, unfolded)
		}
	}
	if pasted {
		assistantPaste.store(s.settings, paste)
	}
	s.redirectWithFlash(c, assistantThreadSettingsPath, "Settings saved.", "")
}

// assistantNoteView describes a note: where it came from, the line it is read
// by, the preview of the message it stands over and whether anything is folded
// behind that preview.
func (s *Server) assistantNoteView(note *assistant.Note, content string) *render.AssistantNoteView {
	if note == nil {
		return nil
	}
	view := &render.AssistantNoteView{
		Source:   note.Source,
		Kind:     noteKindOf(note),
		Headline: note.Headline,
		Verdict:  note.Verdict,
		Terminal: note.Terminal,
		Name:     note.Name,
	}
	if note.Source == assistant.NoteCheck {
		view.Done = note.Verdict == string(assistant.VerdictDone)
		view.Blocked = note.Verdict == string(assistant.VerdictBlocked)
		view.Expired = note.Verdict == string(assistant.VerdictExpired)
	}
	if note.Source == assistant.NoteCompose {
		view.Compose = true
		view.Done = note.Verdict == assistant.ComposeKindDone
		view.Failed = note.Verdict == assistant.ComposeKindFailed
	}
	if note.Source == assistant.NoteApproval {
		view.Approval = true
		view.Done = note.Verdict == approval.Done
		view.Failed = note.Verdict == approval.Failed
		view.Declined = note.Verdict == approval.Declined
	}
	if note.Terminal != "" {
		view.URL = "/coders/" + note.Terminal
		if view.Name == "" {
			view.Name = note.Terminal
		}
	}
	view.Preview, view.Rest = markdown.Excerpt(content, assistant.PreviewRunes)
	view.Unfolded = view.Rest && NoteUnfolded(s.settings, view.Kind)
	return view
}
