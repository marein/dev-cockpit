package render

import (
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/filesystem"
)

// CoderChoice is one selectable coder in the new-coder form together with its
// agent choices and its model choices: the select the session's model is
// picked from (the empty entry is the CLI's own default, the list is what the
// coder offers, Other… reveals the typed way past it, the shape the
// assistant's selects share) and the one line under it that says where that
// list comes from, and the effort select beside the model over the coder's
// levels.
type CoderChoice struct {
	ID           string
	Agents       []coder.AgentOption
	DefaultAgent string
	// AgentNote stands in the agent field instead of a select for a coder
	// that starts no session as one of its agents (coder.NoAgentStart).
	AgentNote    string
	Model        AssistantModelPick
	Effort       AssistantModelPick
	ModelNote    string
	ModelWarning string
}

// CoderNewData is the model for the new-coder form. Project is chosen from a
// select that stands in the order the projects page is in; DefaultPath holds
// the project the form was opened from and is empty without one, then the first
// project of that order is the preselection.
type CoderNewData struct {
	Page
	Projects          []ProjectOption
	DefaultPath       string
	Coders            []CoderChoice
	SelectedCoder     string
	AutomaticApproval bool
	Return            string // where Cancel goes back to (the page you came from)
	// Panel marks a create opened from the editor's terminal picker,
	// the one caller whose create goes back to the editor instead of the
	// coder's page. It rides the query into the form and back out through the
	// POST, like Return does; Return alone cannot carry this, every quick nav
	// link on an editor page sends the same editor return for its Cancel. The
	// name stays from the terminal panel the editor once had, released links
	// carry it.
	Panel bool
	// Modal marks the render for the create dialog: the form comes back alone,
	// wears the dialog's body and footer, and carries the marker in its action
	// so the POST is answered the way an open dialog needs it (see
	// internal/web/formmodal.go).
	Modal bool
	// SplitGroup and SplitColumn carry a split view the new coder joins right
	// after it starts: the group id, and a member of the column it stacks into
	// (empty for a column of its own at the right edge). They ride the query
	// into the form and back out through the POST, like Return does.
	SplitGroup  string
	SplitColumn string
}

// CoderAttachData is the model for the attach page.
type CoderAttachData struct {
	Page
	Running         coder.Running
	Identifier      string
	Coder           string // owning coder id
	Launcher        string
	ProjectName     string // owning project, empty when CWD is outside the projects root
	ProjectURL      string
	Files           []filesystem.File
	MaxUploadSizeMB string
	Error           string
	Message         string
	StreamURL       string
	ResizeURL       string
	InputURL        string
	TextURL         string
	// ConversationURL serves the pages of the copy view.
	ConversationURL string
	PasteFile       PasteFile
}

// CoderFilesData is the model for the coder files HTML fragment.
type CoderFilesData struct {
	Page
	Identifier      string
	Files           []filesystem.File
	MaxUploadSizeMB string
	Error           string
	Message         string
	PasteFile       PasteFile
}

// PasteFile holds the characters, zero while off, and the bytes above which a
// paste into a coder becomes a file.
type PasteFile struct {
	Chars    int
	MaxBytes int
}
