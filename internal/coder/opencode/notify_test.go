package opencode

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/coder"
)

// The inbox travels into the session through the tmux environment, which is
// the only place the injected plugin reads it from. Without an inbox there
// is nothing to carry.
func TestEnvCarriesTheNotifyInbox(t *testing.T) {
	env := runtime{notifyInbox: "/state/notification-inbox/opencode"}.Env()
	if env[notifyEnv] != "/state/notification-inbox/opencode" {
		t.Errorf("session environment misses the inbox: %v", env)
	}
	if _, ok := (runtime{}).Env()[notifyEnv]; ok {
		t.Error("without an inbox no inbox travels")
	}
}

// Every session start puts the plugin in place, start and resume alike, the
// way claude injects its hooks per session. A start without an inbox
// injects nothing.
func TestStartAndResumeInjectTheNotifyPlugin(t *testing.T) {
	calls := 0
	r := runtime{
		notifyInbox:  "/inbox",
		ensurePlugin: func() error { calls++; return nil },
	}
	r.StartCommand(coder.SessionStart{SessionID: "sid", Name: "name", Workdir: "/work", Task: "go"})
	if calls != 1 {
		t.Fatalf("start has to inject the plugin once, got %d calls", calls)
	}
	r.ResumeCommand("ses_fc6480f13ffeS2hWoSoid3ir6k", "/work", false)
	if calls != 2 {
		t.Fatalf("resume has to inject the plugin too, got %d calls", calls)
	}
	silent := runtime{ensurePlugin: func() error { t.Fatal("no inbox, no injection"); return nil }}
	silent.StartCommand(coder.SessionStart{SessionID: "sid", Name: "name", Workdir: "/work", Task: "go"})
}

// A refused plugin write costs the notifications alone, never the session.
func TestAFailedInjectionStillStartsTheSession(t *testing.T) {
	r := runtime{notifyInbox: "/inbox", ensurePlugin: func() error { return os.ErrPermission }}
	command := r.StartCommand(coder.SessionStart{SessionID: "sid", Name: "name", Workdir: "/work", Task: "go"})
	if !strings.Contains(command, "exec opencode") {
		t.Fatalf("the start has to survive a refused plugin write: %s", command)
	}
}

func TestEnsureNotifyPluginWritesTheFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := ensureNotifyPlugin(); err != nil {
		t.Fatalf("fresh write failed: %v", err)
	}
	content, err := os.ReadFile(notifyPluginPath())
	if err != nil {
		t.Fatalf("plugin file missing: %v", err)
	}
	if string(content) != notifyPlugin {
		t.Fatal("plugin file differs from the source")
	}
}

// opencode 2 reports the plugin written for opencode 1 as failed in every TUI.
func TestEnsureNotifyPluginRemovesTheOneForOpencode1(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := filepath.Join(configDir(), "plugin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{notifyPluginFile, "mine.js"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("export const A = async () => ({})\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := ensureNotifyPlugin(); err != nil {
		t.Fatal(err)
	}
	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 || left[0].Name() != "mine.js" {
		t.Fatalf("only the cockpit's own old plugin goes, left: %v", left)
	}
	if _, err := os.Stat(notifyPluginPath()); err != nil {
		t.Fatal(err)
	}
}

// Whatever holds the path is rewritten: the file carries the cockpit's own
// name, so it is the cockpit's, and rewriting unconditionally is what keeps
// it current across releases, an older build's copy and a hand edit alike.
func TestEnsureNotifyPluginRewritesWhateverHoldsThePath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := notifyPluginPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("export const Mine = async () => ({})\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureNotifyPlugin(); err != nil {
		t.Fatalf("rewrite failed: %v", err)
	}
	content, _ := os.ReadFile(path)
	if string(content) != notifyPlugin {
		t.Fatal("the file has to be brought current")
	}
}

// An unchanged file writes nothing, so a session start does not churn the
// config directory.
func TestEnsureNotifyPluginLeavesAnUnchangedFileAlone(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := ensureNotifyPlugin(); err != nil {
		t.Fatalf("fresh write failed: %v", err)
	}
	marker := time.Now().Add(-time.Hour)
	if err := os.Chtimes(notifyPluginPath(), marker, marker); err != nil {
		t.Fatal(err)
	}
	if err := ensureNotifyPlugin(); err != nil {
		t.Fatalf("second ensure failed: %v", err)
	}
	info, err := os.Stat(notifyPluginPath())
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(marker) {
		t.Error("an unchanged file was written again")
	}
}

func notifyPluginPath() string {
	return filepath.Join(configDir(), "plugins", notifyPluginFile)
}

// notifySignal is one file the plugin wrote.
type notifySignal struct {
	Session string `json:"session_id"`
	Name    string `json:"hook_event_name"`
}

// runNotifyHarness runs the real plugin under node in a container, the image
// the LSP build files already use, and skips where docker is missing, like
// the voice tests. The harness stands in for opencode's plugin host: root,
// other and child are its sessions, send publishes an event. It answers what
// the plugin wrote, in order, and fails on a file that is not complete.
func runNotifyHarness(t *testing.T, scenario string) []notifySignal {
	t.Helper()
	t.Parallel()
	dockerPath, err := exec.LookPath("docker")
	if err != nil {
		t.Skip("docker is not available on this host")
	}
	if err := exec.Command(dockerPath, "info").Run(); err != nil {
		t.Skip("the docker daemon does not answer")
	}
	work := t.TempDir()
	for name, content := range map[string]string{"plugin.mjs": notifyPlugin, "harness.mjs": notifyHarnessHead + scenario + "\nif (dispose) dispose()\n"} {
		if err := os.WriteFile(filepath.Join(work, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	inbox := filepath.Join(work, "inbox")
	if err := os.Mkdir(inbox, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(dockerPath, "run", "--rm", "--network", "none", "-v", work+":/work",
		"node:lts-alpine", "node", "/work/harness.mjs").CombinedOutput()
	if err != nil {
		t.Fatalf("harness failed: %v\n%s", err, out)
	}
	entries, err := os.ReadDir(inbox)
	if err != nil {
		t.Fatal(err)
	}
	// The name ends in the count of the write, which orders two files of one
	// millisecond.
	slices.SortFunc(entries, func(a, b os.DirEntry) int { return writeCount(t, a.Name()) - writeCount(t, b.Name()) })
	signals := make([]notifySignal, 0, len(entries))
	for _, entry := range entries {
		content, err := os.ReadFile(filepath.Join(inbox, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		var signal notifySignal
		if err := json.Unmarshal(content, &signal); err != nil {
			t.Fatalf("payload is no JSON: %v\n%s", err, content)
		}
		signals = append(signals, signal)
	}
	return signals
}

func writeCount(t *testing.T, name string) int {
	t.Helper()
	stem, complete := strings.CutSuffix(name, ".json")
	count, err := strconv.Atoi(stem[strings.LastIndex(stem, "-")+1:])
	if !complete || err != nil {
		t.Fatalf("the inbox holds an unfinished or misnamed file: %q", name)
	}
	return count
}

const notifyHarnessHead = `import plugin from "/work/plugin.mjs"
import { readdirSync } from "node:fs"
const sessions = {
  root: { id: "root", location: { directory: "/work" }, metadata: { devCockpitSessionID: "cockpit" } },
  fork: { id: "fork", location: { directory: "/work" }, metadata: { devCockpitSessionID: "cockpit" }, fork: { sessionID: "root" } },
  other: { id: "other", location: { directory: "/elsewhere" } },
  child: { id: "child", parentID: "root", location: { directory: "/work" }, metadata: { devCockpitSessionID: "cockpit" } },
}
const queue = []
let wake = () => {}
let subscribed = 0
const ctx = {
  location: { directory: "/work" },
  session: { get: async ({ sessionID }) => {
    if (!sessions[sessionID]) throw new Error("no such session")
    return sessions[sessionID]
  } },
  event: { subscribe: async function* ({ types, signal }) {
    subscribed++
    while (!signal.aborted) {
      while (queue.length) {
        const event = queue.shift()
        if (types.includes(event.type)) yield event
      }
      await new Promise((resolve) => { wake = resolve })
    }
  } },
}
const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms))
const send = async (type, data) => { queue.push({ type, data }); wake(); await wait(20) }
const start = (sessionID) => send("session.execution.started", { sessionID })
const end = (sessionID, how = "succeeded") => send("session.execution." + how, { sessionID })
const written = () => readdirSync("/work/inbox").length
const expect = (count, what) => { if (written() !== count) { console.error(what + ": " + written() + " files"); process.exit(1) } }
let dispose
const load = async (inbox = "/work/inbox") => {
  if (inbox) process.env["DEV_COCKPIT_NOTIFY_INBOX"] = inbox
  dispose = await plugin.setup(ctx)
}
`

func expectSignals(t *testing.T, got []notifySignal, session string, names ...string) {
	t.Helper()
	want := make([]notifySignal, 0, len(names))
	for _, name := range names {
		want = append(want, notifySignal{Session: session, Name: name})
	}
	if !slices.Equal(got, want) {
		t.Fatalf("the plugin signalled %v, want %v", got, want)
	}
}

func TestEveryEndOfATurnSignalsOnceUnderTheCockpitsID(t *testing.T) {
	expectSignals(t, runNotifyHarness(t, `await load()
for (const how of ["succeeded", "failed", "interrupted"]) {
  await start("root"); await end("root", how); await wait(700)
}
`), "cockpit", "TurnStart", "Stop", "TurnStart", "Stop", "TurnStart", "Stop")
}

// A fork carries a copy of the metadata, the list shows it under its own id.
func TestAForkSignalsUnderItsOwnID(t *testing.T) {
	expectSignals(t, runNotifyHarness(t, `await load()
await start("fork"); await end("fork"); await wait(700)
`), "fork", "TurnStart", "Stop")
}

// opencode loads the plugin once per directory and hands each copy every event.
func TestASessionOfAnotherDirectoryIsLeftToItsOwnCopy(t *testing.T) {
	expectSignals(t, runNotifyHarness(t, `await load()
await start("other"); await send("permission.asked", { id: "per_1", sessionID: "other" }); await end("other")
await start("gone"); await end("gone")
await wait(2300)
`), "")
}

func TestWithoutAnInboxNothingIsHeard(t *testing.T) {
	expectSignals(t, runNotifyHarness(t, `await load("")
if (subscribed) { console.error("it listens"); process.exit(1) }
`), "")
}

// The configuration can change in the middle of a turn, opencode then loads
// the plugin again.
func TestAPluginLoadedInTheMiddleOfATurnStillReportsItsEnd(t *testing.T) {
	expectSignals(t, runNotifyHarness(t, `await load()
await start("root"); dispose(); wake(); await wait(20); await load()
await end("root"); await wait(700)
`), "cockpit", "TurnStart", "Stop")
}

// A subagent's work holds back its parent's end, and nothing of its own is
// ever signalled.
func TestATurnIsOverOnceItsSubagentsAre(t *testing.T) {
	expectSignals(t, runNotifyHarness(t, `await load()
await start("root"); await start("child"); await end("root")
await send("permission.asked", { id: "per_1", sessionID: "child" })
await wait(2300)
expect(1, "while the subagent works")
await end("child"); await start("root"); await end("root"); await wait(700)
expect(3, "after the parent read the result")
await start("root"); await start("child"); await end("root"); await end("child", "interrupted"); await wait(700)
expect(5, "after a subagent that wakes nobody")
await start("child"); await end("child"); await wait(700)
`), "cockpit", "TurnStart", "TurnStart", "Stop", "TurnStart", "Stop")
}

// An interrupted turn whose session holds a waiting prompt goes on at once.
func TestAnEndThatRunsOnIsNoEnd(t *testing.T) {
	expectSignals(t, runNotifyHarness(t, `await load()
await start("root"); await end("root", "interrupted"); await start("root"); await wait(700)
`), "cockpit", "TurnStart", "TurnStart")
}

// An ask the TUI answers itself, the way every --auto session does, is
// nobody's news: the reply lands inside the grace and no file is written.
func TestAnAnsweredAskInsideTheGraceWritesNothing(t *testing.T) {
	expectSignals(t, runNotifyHarness(t, `await load()
await send("permission.asked", { id: "per_1", sessionID: "root" })
await send("permission.replied", { requestID: "per_1", sessionID: "root", reply: "once" })
await send("form.created", { form: { id: "frm_1", sessionID: "root" } })
await send("form.cancelled", { id: "frm_1", sessionID: "root" })
await wait(2300)
`), "")
}

// An ask nobody answers signals once, after the grace, and a late reply says
// the turn runs again.
func TestAnUnansweredAskSignalsOnceAfterTheGrace(t *testing.T) {
	expectSignals(t, runNotifyHarness(t, `await load()
await start("root")
await send("permission.asked", { id: "per_1", sessionID: "root" })
await wait(300)
expect(1, "inside the grace")
await wait(2000)
await send("permission.replied", { requestID: "per_1", sessionID: "root", reply: "once" })
await send("form.created", { form: { id: "frm_1", sessionID: "root" } })
await wait(2300)
await send("form.replied", { id: "frm_1", sessionID: "root", answer: {} })
`), "cockpit", "TurnStart", "Notification", "TurnStart", "Notification", "TurnStart")
}
