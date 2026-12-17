package antigravity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/clirun"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/terminal"
)

// The cockpit hears an agy coder's turns through agy's status line. agy runs
// the status line command of the session's --settings whenever its state
// changes, at most every 300 ms, with the session's state as JSON on stdin:
// agent_state is idle, working or tool_use, tool_confirmation_pending is set
// while an approval waits, and conversation_id names the conversation once
// there is one. A turn ends in idle, also after Escape or Ctrl+C, where no
// hook of agy fires. A question agy puts to its person runs as the tool
// ask_question and shows nothing beyond tool_use, its call stands last in the
// transcript by then. agy also runs the command when anything else of the
// state moves, the quota or the context, so the same state comes several
// times, and it starts a run before the one before ended, so a run must not
// wait on anything. All verified on 1.5.30. The command lives only in the
// session's --settings, so an agy started elsewhere never runs it.
//
// The command keeps the word of the last run per life of the session, so
// only a change is handed on: a turn opened, ended, or waiting on its person.
// A word is a derived reading in a folder of its own, never state.

const (
	wordIdle     = "idle"
	wordWorking  = "working"
	wordAsks     = "asks"
	wordQuestion = "question"
)

// The hook names a status line signal reaches the inbox under. Stop and
// Notification are the names notify reads as news, see TurnSignal for what
// each means to the working mark.
const (
	hookTurnStart    = "TurnStart"
	hookStop         = "Stop"
	hookSessionStart = "SessionStart"
	hookAsks         = "Notification"
	askPermission    = "permission"
	askQuestion      = "question"
)

// wordKeep is how long a word of a life that moved no more is kept: a session
// whose state stood still that long left long ago or comes back as a new
// turn.
const wordKeep = 7 * 24 * time.Hour

var lifePattern = regexp.MustCompile(`^[0-9a-f]{1,64}$`)

type statusPayload struct {
	ConversationID          string `json:"conversation_id"`
	AgentState              string `json:"agent_state"`
	ToolConfirmationPending bool   `json:"tool_confirmation_pending"`
}

// StatusSignal is what one run of the status line hands the inbox: the
// terminal it belongs to and the event.
type StatusSignal struct {
	Terminal string
	Event    StatusEvent
}

// StatusEvent is the event in the shape the inbox reads a hook in.
type StatusEvent struct {
	Name    string `json:"hook_event_name"`
	Session string `json:"session_id,omitempty"`
	Type    string `json:"notification_type,omitempty"`
}

// StatusLine reads agy's status line runs of the coders of one state
// directory.
type StatusLine struct {
	root  string
	words string
	now   func() time.Time
}

// NewStatusLine reads the runs of the sessions the cockpit of stateDir starts.
func NewStatusLine(stateDir string) StatusLine {
	return StatusLine{
		root:  filepath.Join(geminiRoot(), appDir),
		words: statusLineDir(stateDir),
		now:   time.Now,
	}
}

func statusLineDir(stateDir string) string {
	return filepath.Join(stateDir, "antigravity", "status-line")
}

// StatusLineCommand is the status line command of one life of a session: this
// binary's own reader, pointed at the cockpit's state directory, with the
// terminal key the session was started under and the life its words are kept
// for. agy hands the command to a shell, so every value is quoted.
func StatusLineCommand(binary, stateDir, key, life string) string {
	return clirun.ShellQuote(binary) + " antigravity status-line --state-dir " + clirun.ShellQuote(stateDir) +
		" --terminal " + clirun.ShellQuote(key) + " --life " + clirun.ShellQuote(life)
}

// Signal reads one run: the state agy handed over on stdin, the word of the
// run before in this life, and whether the change is worth a signal. The
// signal names the conversation's id as its terminal once agy has one, the
// id the coder is listed under from then on, also after /clear or /resume
// moved it to another (sessionRepository.SwitchesSessions), and the key the
// session was started under before.
func (s StatusLine) Signal(status []byte, key, life string) (StatusSignal, bool) {
	var payload statusPayload
	if json.Unmarshal(status, &payload) != nil || !lifePattern.MatchString(life) {
		return StatusSignal{}, false
	}
	key, err := terminal.ValidateIdentifier(key)
	if err != nil {
		return StatusSignal{}, false
	}
	conversation := strings.TrimSpace(payload.ConversationID)
	if !conversationIDPattern.MatchString(conversation) {
		conversation = ""
	}
	word := s.word(payload, conversation)
	if word == "" {
		return StatusSignal{}, false
	}
	before := s.remember(life, word)
	event, ok := change(before, word)
	if !ok {
		return StatusSignal{}, false
	}
	event.Session = conversation
	target := conversation
	if target == "" {
		target = key
	}
	return StatusSignal{Terminal: target, Event: event}, true
}

// word reads what a run says about the turn. A state agy is in before any
// turn can run, its login or its start, says nothing. A failed turn ends
// like any other.
func (s StatusLine) word(payload statusPayload, conversation string) string {
	if payload.ToolConfirmationPending {
		return wordAsks
	}
	switch payload.AgentState {
	case "idle", "error":
		return wordIdle
	case "tool_use":
		if conversation != "" && questionPending(s.root, conversation) {
			return wordQuestion
		}
		return wordWorking
	case "working", "thinking", "reviewing":
		return wordWorking
	}
	return ""
}

// change is the signal a new word stands for. The first word of a life that
// is idle is the session coming up, no turn ended there.
func change(before, word string) (StatusEvent, bool) {
	if word == before {
		return StatusEvent{}, false
	}
	switch word {
	case wordWorking:
		return StatusEvent{Name: hookTurnStart}, true
	case wordIdle:
		if before == "" {
			return StatusEvent{Name: hookSessionStart}, true
		}
		return StatusEvent{Name: hookStop}, true
	case wordAsks:
		return StatusEvent{Name: hookAsks, Type: askPermission}, true
	case wordQuestion:
		return StatusEvent{Name: hookAsks, Type: askQuestion}, true
	}
	return StatusEvent{}, false
}

// remember keeps the word of this run for the life and answers the one kept
// before it, empty for the first run of a life. The first run also drops the
// words of lives that stood still past wordKeep. A word that cannot be kept
// makes the next run of the life look like its first, which costs at most
// one signal said twice.
func (s StatusLine) remember(life, word string) string {
	path := filepath.Join(s.words, life)
	data, err := os.ReadFile(path)
	before := strings.TrimSpace(string(data))
	if err != nil {
		before = ""
		s.prune()
	}
	if before == word {
		return before
	}
	if os.MkdirAll(s.words, 0o700) != nil {
		return before
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, []byte(word+"\n"), 0o600) != nil || os.Rename(tmp, path) != nil {
		_ = os.Remove(tmp)
	}
	return before
}

func (s StatusLine) prune() {
	entries, err := os.ReadDir(s.words)
	if err != nil {
		return
	}
	cutoff := s.now().Add(-wordKeep)
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.ModTime().After(cutoff) {
			continue
		}
		_ = os.Remove(filepath.Join(s.words, entry.Name()))
	}
}

// TurnSignal reads the status line's signals for the working mark: a turn
// opened, ended, or stands at an ask. An approval waits on one key, a
// question on a dialog the person fills in. The session coming up idle
// closes whatever a previous life left open.
func (p *Coder) TurnSignal(ev coder.HookEvent) coder.TurnSignal {
	switch ev.Name {
	case hookTurnStart:
		return coder.TurnSignalOpen
	case hookStop, hookSessionStart:
		return coder.TurnSignalOver
	case hookAsks:
		if ev.NotificationType == askQuestion {
			return coder.TurnSignalQuestion
		}
		return coder.TurnSignalWaiting
	}
	return coder.TurnSignalNone
}
