package antigravity

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/marein/dev-cockpit/internal/clirun"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/statefile"
)

type runtime struct {
	// binary and stateDir make the status line command, see
	// StatusLineCommand. Without the cockpit's own binary a session runs
	// without it.
	binary   string
	stateDir string
	// life names one life of a session, the start or the resume its status
	// line keeps its words for.
	life func() string
	// sessions maps an assistant's id onto agy's conversation and reads the
	// model a conversation last ran on.
	sessions *sessionRepository
}

// sessionSettings are settings.json keys for this session alone: agy's
// --settings never saves them (verified on 1.5.30, settings.json stays byte
// identical), so the user's own file keeps what the user chose. altScreenMode
// always runs agy full screen, where it takes the mouse wheel, PageUp and
// PageDown and scrolls its own conversation, so the cockpit scrolls it the
// way it scrolls claude. Inline agy takes no mouse, the cockpit's wheel and
// swipe reach nothing, and every resize writes the conversation into the
// terminal's history once more (verified on 1.5.30). colorScheme terminal
// paints with the terminal's palette, so a theme switch in the cockpit
// reaches a running agy. trustedWorkspaces names the project, as given and
// with its links resolved, since agy compares exact paths: agy then asks no
// trust question there, and an agy started there elsewhere still does
// (verified on 1.5.30). The status line runs the cockpit's reader of agy's
// turns, see StatusLineCommand. It prints nothing and stands below agy's own
// line, which stays as it is.
func (r runtime) sessionSettings(workdir, key string) string {
	values := map[string]any{
		"altScreenMode":     "always",
		"colorScheme":       "terminal",
		"trustedWorkspaces": trustedPaths(workdir),
	}
	if r.binary != "" && r.stateDir != "" && r.life != nil {
		values["statusLine"] = map[string]any{
			"type":               "command",
			"command":            StatusLineCommand(r.binary, r.stateDir, key, r.life()),
			"stack_with_default": true,
		}
	}
	settings, err := json.Marshal(values)
	if err != nil {
		return "{}"
	}
	return string(settings)
}

func trustedPaths(workdir string) []string {
	abs, err := filepath.Abs(workdir)
	if err != nil {
		return []string{workdir}
	}
	paths := []string{abs}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil && resolved != abs {
		paths = append(paths, resolved)
	}
	return paths
}

func newLife() string { return statefile.NewID() }

// launch starts agy without the SSH variables a tmux server may have taken
// over from the shell it was started in: a stale one makes agy look for its
// login outside the keyring (agy issue #1336).
const launch = "env -u SSH_CONNECTION -u SSH_CLIENT -u SSH_TTY agy"

// optionAsAltEnv switches off agy's reading of Option key characters as
// shortcuts. Without it agy swallows ß, µ, ∫ and more on every host
// (verified on 1.5.30), so German text typed into the cockpit would lose
// every ß.
const optionAsAltEnv = "AGY_CLI_MAC_OPTION_AS_ALT"

// UsesProvidedSessionID is false: agy mints a conversation's id itself, a
// UUID, and no flag carries one in.
func (runtime) UsesProvidedSessionID() bool { return false }

// NamesSessions is false: agy has no name flag. A conversation carries the
// title agy gives it, /rename changes it.
func (runtime) NamesSessions() bool { return false }

func (runtime) Env() map[string]string {
	return map[string]string{optionAsAltEnv: "0"}
}

// StartCommand builds the interactive session. Every value rides in the
// equals form, which agy's parser reads as one thing whatever the value
// starts with (verified on 1.5.30 for a value starting with a dash); the
// shell quoting protects the shell. A task is the initial prompt of
// --prompt-interactive, which agy submits at once.
func (r runtime) StartCommand(start coder.SessionStart) string {
	command := fmt.Sprintf("cd %s && exec %s%s", clirun.ShellQuote(start.Workdir), launch, r.flags(start.Workdir, start.SessionID, start.AutomaticApproval))
	if start.AgentID != "" {
		command += " --agent=" + clirun.ShellQuote(start.AgentID)
	}
	if model := strings.TrimSpace(start.Model); model != "" {
		command += " --model=" + clirun.ShellQuote(model)
	}
	if task := strings.TrimSpace(start.Task); task != "" {
		command += " --prompt-interactive=" + clirun.ShellQuote(task)
	}
	return command
}

// ResumeCommand resumes by agy's own id and keeps the model the conversation
// last ran on, because agy otherwise falls back to its settings default on
// resume. A conversation agy no longer has would come up as a fresh one, agy
// only warns (verified on 1.5.30), which is why only a conversation the
// repository lists can be resumed.
func (r runtime) ResumeCommand(sessionID, workdir string, automaticApproval bool) string {
	native := sessionID
	model := ""
	if r.sessions != nil {
		native = r.sessions.nativeID(sessionID)
		model = r.sessions.lastModel(native)
	}
	command := fmt.Sprintf("cd %s && exec %s%s --conversation=%s",
		clirun.ShellQuote(workdir), launch, r.flags(workdir, sessionID, automaticApproval), clirun.ShellQuote(native))
	if model != "" {
		command += " --model=" + clirun.ShellQuote(model)
	}
	return command
}

func (r runtime) flags(workdir, key string, automaticApproval bool) string {
	out := " --settings=" + clirun.ShellQuote(r.sessionSettings(workdir, key))
	if automaticApproval {
		out += " --dangerously-skip-permissions"
	}
	return out
}
