package coder

// SessionStart is what a new coder session needs to come up. Task is optional:
// when it is set the CLI is started with that first prompt in its argv, which
// is the only delivery that cannot be lost. Typing into a pane that has not
// read stdin yet loses the text without a trace. Name is optional too: an
// empty one means the CLI is started without a name flag, and what the session
// is called is read back from the CLI's own record, so a runtime must never
// pass an empty name on. Model is optional the same way: empty means the CLI
// is started without a model flag and runs on its own default, exactly what
// every session did before a model could be picked, so a runtime never passes
// an empty model on either. Effort is optional the same way, empty starts
// the CLI on its own default level. A resume carries no model and no effort
// at all, see SessionRuntime.ResumeCommand. NativeID is the CLI's own id of a
// session a StartPreparer created ahead, empty everywhere else.
type SessionStart struct {
	SessionID         string
	Name              string
	Workdir           string
	AgentID           string
	AutomaticApproval bool
	Task              string
	Model             string
	Effort            string
	NativeID          string
}

// SessionRuntime builds coder-specific start and resume commands. A resume
// takes no model and no effort on purpose: a resumed session keeps the model
// and the level it has, and what somebody set inside it must never be
// overridden by a flag the cockpit puts back on the command line.
type SessionRuntime interface {
	UsesProvidedSessionID() bool
	StartCommand(start SessionStart) string
	ResumeCommand(sessionID, workdir string, automaticApproval bool) string
	Env() map[string]string
}

// StartPreparer is the optional step of a runtime that has to create
// something ahead of a start. It runs before the pane exists, so an error
// refuses the start, and what it answers is what StartCommand gets.
type StartPreparer interface {
	PrepareStart(start SessionStart) (SessionStart, error)
}

func prepareStart(r SessionRuntime, start SessionStart) (SessionStart, error) {
	if preparer, ok := r.(StartPreparer); ok {
		return preparer.PrepareStart(start)
	}
	return start, nil
}

// ResumePreparer is the optional step of a runtime ahead of a resume. It runs
// before the pane exists, an error refuses the resume.
type ResumePreparer interface {
	PrepareResume(sessionID string) error
}

func prepareResume(r SessionRuntime, sessionID string) error {
	if preparer, ok := r.(ResumePreparer); ok {
		return preparer.PrepareResume(sessionID)
	}
	return nil
}

// SessionNaming is the optional answer to whether the CLI carries the
// cockpit's chosen name into the session record it creates. A runtime that
// does not implement it is taken to name its sessions, which is what every
// coder before opencode did: copilot has --name, claude takes the whole id.
// A runtime that answers false has a CLI with no name flag and no id flag,
// so the promote step can never find the fresh session by its name and
// matches it on the working directory alone.
type SessionNaming interface {
	NamesSessions() bool
}

// FixedPaneStyle is the optional answer of a runtime whose pane keeps one
// style, whatever the terminal's theme is. tmux answers a program's question
// for the background from the pane style, so this is what the CLI finds at
// its start. A runtime without it gets the terminal's own colors.
type FixedPaneStyle interface {
	PaneStyle() string
}

// PaneStyleFor is the style a coder's pane wears under a terminal that has
// the themed one.
func PaneStyleFor(c Coder, themed string) string {
	if fixed, ok := c.SessionRuntime().(FixedPaneStyle); ok {
		return fixed.PaneStyle()
	}
	return themed
}

type SessionStarter interface {
	SessionStarted(start SessionStart)
}
