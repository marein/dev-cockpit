package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/activity"
	"github.com/marein/dev-cockpit/internal/coder"
	coderantigravity "github.com/marein/dev-cockpit/internal/coder/antigravity"
	"github.com/marein/dev-cockpit/internal/notify"
)

const (
	agyKey          = "9a8b7c6d-0000-4000-8000-000000000001"
	agyConversation = "8b3f5fc4-0511-41eb-9c25-387d3448c109"
)

// runAgyStatusLine runs the command the way agy does: its state on stdin,
// whatever it prints shown as a line below agy's own.
func runAgyStatusLine(t *testing.T, stateDir, life, stdin string) {
	t.Helper()
	cmd := newRootCommand()
	var out, errOut bytes.Buffer
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{"antigravity", "status-line", "--state-dir", stateDir, "--terminal", agyKey, "--life", life})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("the command failed: %v", err)
	}
	if out.Len() != 0 || errOut.Len() != 0 {
		t.Fatalf("the command printed %q, %q on stderr", out.String(), errOut.String())
	}
}

// The runs of one turn of agy, read the way serve reads them: the inbox
// hands each change to the working mark and to the event listener, under
// the key until agy has a conversation and under the conversation's id from
// then on. The session coming up and the turn opening are no news, the
// approval and the turn's end are.
func TestAgysStatusLineDrivesTheMarkAndTheNews(t *testing.T) {
	state := t.TempDir()
	inbox := notify.InboxDir(state, "antigravity")
	notifier := notify.NewService(filepath.Join(t.TempDir(), "notifications.json"), nil)
	tracker := activity.NewTracker()
	wireWorkingMark(notifier, tracker, map[string]coder.TurnSignaler{"antigravity": coderantigravity.New("", nil)})
	var events []string
	notifier.SetEvent(func(target, kind, entry string) { events = append(events, target+" "+kind) })
	step := func(stdin string) {
		t.Helper()
		runAgyStatusLine(t, state, "0a1b", stdin)
		notifier.DrainInbox(inbox, "antigravity")
	}
	working := func(id string) bool { _, ok := tracker.Working()[id]; return ok }

	step(`{"conversation_id":"","agent_state":"idle"}`)
	step(`{"conversation_id":"","agent_state":"idle","terminal_width":80}`)
	step(`{"conversation_id":"` + agyConversation + `","agent_state":"working"}`)
	if !working(agyConversation) || len(events) != 0 {
		t.Fatalf("a turn that opened: working %v, events %v", tracker.Working(), events)
	}
	step(`{"conversation_id":"` + agyConversation + `","agent_state":"tool_use","tool_confirmation_pending":true}`)
	if working(agyConversation) || strings.Join(events, ",") != agyConversation+" Notification" {
		t.Fatalf("an approval that waits: working %v, events %v", tracker.Working(), events)
	}
	step(`{"conversation_id":"` + agyConversation + `","agent_state":"working"}`)
	step(`{"conversation_id":"` + agyConversation + `","agent_state":"idle"}`)
	step(`{"conversation_id":"` + agyConversation + `","agent_state":"idle","context_window":{"used_percentage":3}}`)
	if working(agyConversation) || strings.Join(events, ",") != agyConversation+" Notification,"+agyConversation+" Stop" {
		t.Fatalf("the turn's end: working %v, events %v", tracker.Working(), events)
	}
	if got := tracker.Record(agyConversation); got != agyConversation {
		t.Fatalf("the record is kept under %s", got)
	}
	if entries, _ := os.ReadDir(inbox); len(entries) != 0 {
		t.Fatalf("the inbox kept %v", entries)
	}
}

// A run nobody can read prints nothing, writes nothing and still succeeds:
// agy turns the line off after 30 failed runs.
func TestAgysStatusLineNeverFails(t *testing.T) {
	state := t.TempDir()
	runAgyStatusLine(t, state, "0a1b", "not json")
	runAgyStatusLine(t, state, "../x", `{"agent_state":"idle"}`)
	runAgyStatusLine(t, "/no/such/state\x00", "0a1b", `{"agent_state":"idle"}`)
	if entries, _ := os.ReadDir(state); len(entries) != 0 {
		t.Fatalf("the state directory holds %v", entries)
	}
}

func TestTheAntigravityCompactionArgvReachesItsHelper(t *testing.T) {
	argv := append(append([]string{}, coderantigravity.CompactHelper...), "--model=gemini-4-hydrogen-low", "--", agyConversation)
	found, rest, err := newRootCommand().Find(argv)
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if found.Name() != coderantigravity.CompactHelper[1] || found.Parent().Name() != coderantigravity.CompactHelper[0] || !found.Parent().Hidden {
		t.Fatalf("the argv reaches %s", found.CommandPath())
	}
	if err := found.ParseFlags(rest); err != nil {
		t.Fatalf("flags: %v", err)
	}
	model, _ := found.Flags().GetString("model")
	if args := found.Flags().Args(); len(args) != 1 || args[0] != agyConversation || model != "gemini-4-hydrogen-low" || found.ValidateArgs(args) != nil {
		t.Fatalf("the helper reads %v on %q", args, model)
	}
}
