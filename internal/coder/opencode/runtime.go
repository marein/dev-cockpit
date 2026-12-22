package opencode

import (
	"log"
	"strings"

	"github.com/marein/dev-cockpit/internal/clirun"
	"github.com/marein/dev-cockpit/internal/coder"
)

type runtime struct {
	sessions *sessionRepository
	// create is the session pre-creation, injected so tests never spawn a
	// server.
	create createFunc
	// ensureStarter writes startPlugin, see start.go; injected like
	// ensurePlugin.
	ensureStarter func() error
	// notifyInbox is the directory the injected notification plugin drops
	// its event files into; empty disables the injection, like claude's.
	notifyInbox string
	// ensurePlugin writes that plugin into opencode's config directory,
	// injected so tests never touch the real one.
	ensurePlugin func() error
	// ensureTheme writes the generated terminal theme, see theme.go; injected
	// like ensurePlugin.
	ensureTheme func() error
}

// UsesProvidedSessionID is false: opencode takes a caller's id only in its own
// `ses_…` form, which the key the cockpit starts a session under is not.
func (runtime) UsesProvidedSessionID() bool { return false }

// NamesSessions is false: the TUI has no name or title flag, so a session it
// creates itself has no title until the model invents one. The promote step
// therefore matches the fresh session on the working directory, see
// coder.SessionNaming.
func (runtime) NamesSessions() bool { return false }

// StartsAtEffort implements coder.EffortStarting: the TUI runs a session at
// the variant its model carries, above the one it remembers for that model
// (2.6.4). PrepareStart puts it there.
func (runtime) StartsAtEffort() bool { return true }

// explicitWidthEnv switches OpenTUI's explicit width off. OpenTUI probes once
// at start whether the terminal understands OSC 66 and asks the cursor
// position for the answer; under boot load render output slips between the
// probe and that query, the answer reads as column 2 or 3, and the process
// keeps explicit width on for its whole life, there is no second check. Every
// non-ASCII grapheme then leaves as an OSC 66 sequence, tmux does not know it
// and drops it, so the cell stays empty and umlauts disappear. The cockpit
// runs every session through tmux, where explicit width buys nothing anyway.
const explicitWidthEnv = "OPENTUI_FORCE_EXPLICIT_WIDTH"

// Env carries the notify inbox, the TUI settings and the explicit width
// switch into the session. All of them ride the tmux session environment and
// nothing else, so an opencode the cockpit did not start never sees them: the
// plugin stays inert, the user's own theme stands and the probe runs as it
// always did. A theme that could not be written costs the colors alone.
func (r runtime) Env() map[string]string {
	env := map[string]string{explicitWidthEnv: "0", cliConfigEnv: cliConfig}
	if r.notifyInbox != "" {
		env[notifyEnv] = r.notifyInbox
	}
	if r.ensureTheme != nil {
		if err := r.ensureTheme(); err != nil {
			log.Printf("opencode: the terminal theme could not be written: %v", err)
		}
	}
	return env
}

// injectNotifyPlugin puts the notification plugin in place for the session
// about to start. A failed write is logged and costs the notifications
// alone, never the session: the plugin is help and no requirement.
func (r runtime) injectNotifyPlugin() {
	if r.notifyInbox == "" || r.ensurePlugin == nil {
		return
	}
	if err := r.ensurePlugin(); err != nil {
		log.Printf("opencode: the notification plugin could not be written: %v", err)
	}
}

// StartCommand builds the interactive session: the TUI on the session
// PrepareStart created, whose task startPlugin starts. Without such a session
// it is a plain start, whose task the TUI's home screen submits. The equals
// form keeps a task that starts with a dash text. Every session runs its own
// private server, the shared background one lacks the pane's environment.
func (r runtime) StartCommand(start coder.SessionStart) string {
	r.injectNotifyPlugin()
	task := strings.TrimSpace(start.Task)
	if start.NativeID == "" {
		command := tuiCommand(start.Workdir, "", start.AutomaticApproval)
		if task != "" {
			command += " --prompt=" + clirun.ShellQuote(task)
		}
		return command
	}
	env := ""
	if task != "" {
		env = "env " + startEnv + "=" + clirun.ShellQuote(start.NativeID) + " "
	}
	return tuiCommand(start.Workdir, env, start.AutomaticApproval) + " --session " + clirun.ShellQuote(start.NativeID)
}

// PrepareResume implements coder.ResumePreparer.
func (r runtime) PrepareResume(sessionID string) error {
	if r.sessions == nil {
		return nil
	}
	_, _, err := r.sessions.settled(sessionID)
	return err
}

func (r runtime) ResumeCommand(sessionID, workdir string, automaticApproval bool) string {
	r.injectNotifyPlugin()
	return tuiCommand(workdir, "", automaticApproval) + " --session " + clirun.ShellQuote(r.nativeID(sessionID))
}

func tuiCommand(workdir, env string, automaticApproval bool) string {
	command := "cd " + clirun.ShellQuote(workdir) + " && exec " + env + "opencode --standalone"
	if automaticApproval {
		// --auto approves every permission that is not explicitly denied,
		// opencode's own flag for exactly this choice.
		command += " --auto"
	}
	return command
}

// nativeID maps a session id the cockpit holds onto the id opencode knows.
// They differ only for a conversation handed over to a terminal: its store
// row is listed under the cockpit's id, while --session needs opencode's own.
func (r runtime) nativeID(sessionID string) string {
	if r.sessions == nil {
		return sessionID
	}
	return r.sessions.nativeID(sessionID)
}
