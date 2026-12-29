package coder

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/tmux"
)

type lateCoder struct {
	Coder
	sessions lateSessions
}

func (c lateCoder) ID() string                           { return "late" }
func (c lateCoder) SessionRepository() SessionRepository { return c.sessions }

type lateSessions struct {
	SessionRepository
	byPID map[int]string
}

func (s lateSessions) ProcessSession(pid int) (string, bool) {
	id, ok := s.byPID[pid]
	return id, ok
}

// A coder that writes its record with the first message runs under the key
// the cockpit minted until then. Once the record exists the pane is that
// session: listed under the record's id, on the pane it always had, and the
// record is not offered for a resume beside its own running coder.
func TestAPaneIsTiedToTheRecordItsProcessWrites(t *testing.T) {
	stored := []Session{{SessionID: "record-1", Name: "named by the cli", CWD: "/work/app"}, {SessionID: "other", CWD: "/work/app"}}
	pane := tmux.Pane{Name: "minted-key", PID: "4711", Coder: "late", CoderName: "launch name", CoderDir: "/work/app"}

	t.Run("no record yet", func(t *testing.T) {
		running, inactive := scanRunning([]tmux.Pane{pane}, stored, lateCoder{})
		if len(running) != 1 || running[0].Identifier != "minted-key" || running[0].Name != "launch name" {
			t.Fatalf("running = %+v, want the pane under its minted key", running)
		}
		if len(inactive) != 2 {
			t.Fatalf("inactive = %+v, want both stored sessions", inactive)
		}
	})

	t.Run("the process writes a record", func(t *testing.T) {
		c := lateCoder{sessions: lateSessions{byPID: map[int]string{4711: "record-1"}}}
		running, inactive := scanRunning([]tmux.Pane{pane}, stored, c)
		if len(running) != 1 || running[0].Identifier != "record-1" || running[0].TmuxSession != "minted-key" {
			t.Fatalf("running = %+v, want the record's id on the minted pane", running)
		}
		if len(inactive) != 1 || inactive[0].SessionID != "other" {
			t.Fatalf("inactive = %+v, want the running record left out", inactive)
		}
	})

	t.Run("a record without a name shows the name the pane was started with", func(t *testing.T) {
		unnamed := []Session{{SessionID: "record-2", Name: DisplayName("", "record-2"), CWD: "/work/app"}}
		c := lateCoder{sessions: lateSessions{byPID: map[int]string{4711: "record-2"}}}
		running, _ := scanRunning([]tmux.Pane{pane}, unnamed, c)
		if len(running) != 1 || running[0].Identifier != "record-2" || running[0].Name != "launch name" {
			t.Fatalf("running = %+v, want the launch name on the unnamed record", running)
		}
		named := lateCoder{sessions: lateSessions{byPID: map[int]string{4711: "record-1"}}}
		running, _ = scanRunning([]tmux.Pane{pane}, stored, named)
		if running[0].Name != "named by the cli" {
			t.Fatalf("running = %+v, want the CLI's name over the launch name", running)
		}
	})

	t.Run("a record the store does not list ties nothing", func(t *testing.T) {
		c := lateCoder{sessions: lateSessions{byPID: map[int]string{4711: "unlisted"}}}
		running, _ := scanRunning([]tmux.Pane{pane}, stored, c)
		if len(running) != 1 || running[0].Identifier != "minted-key" {
			t.Fatalf("running = %+v, want the pane under its minted key", running)
		}
	})

	t.Run("another coder's pane is never asked", func(t *testing.T) {
		c := lateCoder{sessions: lateSessions{byPID: map[int]string{4711: "record-1"}}}
		foreign := pane
		foreign.Coder = "claude"
		if running, _ := scanRunning([]tmux.Pane{foreign}, stored, c); len(running) != 0 {
			t.Fatalf("running = %+v, want nothing", running)
		}
	})
}

// The promote of such a coder takes the record the pane's own process
// writes, so two sessions started in one project at the same moment each
// land on their own, where the working directory alone would be a guess.
func TestALatePromoteTakesTheProcessRecordOnly(t *testing.T) {
	late := lateSessions{byPID: map[int]string{1: "new-1", 2: "old-1", 3: "unlisted"}}
	candidates := []Session{{SessionID: "new-1", CWD: "/work/app"}, {SessionID: "new-2", CWD: "/work/app"}, {SessionID: "old-1", CWD: "/work/app"}}
	seen := map[string]bool{"old-1": true}

	if got, found := lateTarget(candidates, seen, late, 1); !found || got.SessionID != "new-1" {
		t.Fatalf("got %q found=%v, want the process's own record", got.SessionID, found)
	}
	if _, found := lateTarget(candidates, seen, late, 2); found {
		t.Fatal("a record that stood before the start was taken")
	}
	if _, found := lateTarget(candidates, seen, late, 3); found {
		t.Fatal("a record the store does not list was taken")
	}
	if _, found := lateTarget(candidates, seen, late, 9); found {
		t.Fatal("a process without a record was promoted")
	}
}

// A pane whose session moved onto its record is announced once, a session
// that only started or stayed is not.
func TestAPaneWhoseSessionMovedIsAnnouncedOnce(t *testing.T) {
	first := map[string]Running{"minted-key": {Identifier: "minted-key", TmuxSession: "minted-key"}, "stays": {Identifier: "stays", TmuxSession: "stays"}}
	moved, panes := movedPanes(map[string]string{}, first)
	if len(moved) != 0 {
		t.Fatalf("moved = %+v, want nothing for sessions seen for the first time", moved)
	}
	second := map[string]Running{"record-1": {Identifier: "record-1", TmuxSession: "minted-key", Name: "named"}, "stays": first["stays"]}
	moved, panes = movedPanes(panes, second)
	if len(moved) != 1 || moved[0].Identifier != "record-1" {
		t.Fatalf("moved = %+v, want the session that landed on its record", moved)
	}
	if moved, _ = movedPanes(panes, second); len(moved) != 0 {
		t.Fatalf("moved = %+v, want it announced once", moved)
	}
}

// A first message can move a session before the watch saw its pane at all.
func TestAPaneFirstSeenAfterItsMoveIsAnnouncedOnce(t *testing.T) {
	running := map[string]Running{"record-1": {Identifier: "record-1", TmuxSession: "minted-key"}, "stays": {Identifier: "stays", TmuxSession: "stays"}}
	moved, panes := movedPanes(map[string]string{}, running)
	if len(moved) != 1 || moved[0].Identifier != "record-1" {
		t.Fatalf("moved = %+v, want the session that landed on its record", moved)
	}
	if moved, _ = movedPanes(panes, running); len(moved) != 0 {
		t.Fatalf("moved = %+v, want it announced once", moved)
	}
}

type plainCoder struct{ Coder }

func (plainCoder) SessionRepository() SessionRepository { return nil }

// A session that took its record's id is announced once per process, from
// the key its pane keeps to that id, so a job steered under the key follows
// it. A coder whose records never come late announces nothing, whatever its
// panes are called.
func TestAMoveOntoALateRecordIsAnnouncedOnce(t *testing.T) {
	var got []string
	m := NewManager(config.Config{}, tmux.New(), lateCoder{}, nil)
	m.OnMoved(func(from, to string) { got = append(got, from+">"+to) })
	early := []Running{{Identifier: "minted-key", TmuxSession: "minted-key"}, {Identifier: "stays", TmuxSession: "stays"}}
	m.announceMoves(early)
	if len(got) != 0 {
		t.Fatalf("announced %v before any record", got)
	}
	tied := []Running{{Identifier: "record-1", TmuxSession: "minted-key"}, early[1]}
	m.announceMoves(tied)
	m.announceMoves(tied)
	if strings.Join(got, ",") != "minted-key>record-1" {
		t.Fatalf("announced %v, want the key moving to the record once", got)
	}

	restarted := NewManager(config.Config{}, tmux.New(), lateCoder{}, nil)
	var again []string
	restarted.OnMoved(func(from, to string) { again = append(again, from+">"+to) })
	restarted.announceMoves(tied)
	if strings.Join(again, ",") != "minted-key>record-1" {
		t.Fatalf("a fresh process announced %v, want the tie it found", again)
	}

	plain := NewManager(config.Config{}, tmux.New(), plainCoder{}, nil)
	plain.OnMoved(func(from, to string) { t.Fatalf("a coder without late records announced %s>%s", from, to) })
	plain.announceMoves([]Running{{Identifier: "session", TmuxSession: "legacy-pane"}})
}

// A page opened before a coder moved holds an address it had, and the news it
// is looking at comes under the id it runs: a coder that has news names its
// other addresses, the launch of its terminal, the key it was started under and
// every session it was listed under before.
func TestTheAddressesOfAMovedCoderAreNamedForItsNews(t *testing.T) {
	running := []Running{
		{Identifier: "record-2", TmuxSession: "minted-key", Carried: []string{"record-1", "record-2"}},
		{Identifier: "record-3", TmuxSession: "other-key"},
		{Identifier: "stays", TmuxSession: "stays"},
	}
	got := startKeys(running, []string{"record-2", "stays", "gone"})
	if len(got) != 4 || got["minted-key"] != "record-2" || got["record-1"] != "record-2" || got[running[0].Launch()] != "record-2" || got[running[2].Launch()] != "stays" {
		t.Fatalf("addresses = %v, want minted-key, record-1 and the launch for record-2 and the launch alone for stays", got)
	}
	if got := startKeys(running, nil); len(got) != 0 {
		t.Fatalf("addresses without news = %v, want none", got)
	}
}

type switchingSessions struct{ lateSessions }

func (switchingSessions) SwitchesSessions() bool { return true }

type switchingCoder struct {
	Coder
	sessions switchingSessions
}

func (c switchingCoder) ID() string                           { return "late" }
func (c switchingCoder) SessionRepository() SessionRepository { return c.sessions }

// agy's /clear and /resume switch a running process to another conversation
// while its pane keeps the name of the one it began with, a task's or a
// resume's. The pane is the conversation its process holds now, and the one
// it left is offered for a resume. A coder whose CLI never switches keeps
// the pane's own record, and a process that holds nothing listed keeps it too.
func TestAPaneFollowsTheSessionItsProcessSwitchedTo(t *testing.T) {
	stored := []Session{{SessionID: "began", Name: "first", CWD: "/work/app"}, {SessionID: "cleared", Name: "second", CWD: "/work/app"}}
	pane := tmux.Pane{Name: "began", PID: "4711", Coder: "late", CoderName: "first", CoderDir: "/work/app"}
	holding := func(id string) switchingCoder {
		return switchingCoder{sessions: switchingSessions{lateSessions{byPID: map[int]string{4711: id}}}}
	}

	running, inactive := scanRunning([]tmux.Pane{pane}, stored, holding("cleared"))
	if len(running) != 1 || running[0].Identifier != "cleared" || running[0].TmuxSession != "began" || running[0].Name != "second" {
		t.Fatalf("running = %+v, want the pane under the session its process switched to", running)
	}
	if len(inactive) != 1 || inactive[0].SessionID != "began" {
		t.Fatalf("inactive = %+v, want the session it left and nothing else", inactive)
	}

	for _, held := range []string{"began", "unlisted", ""} {
		c := holding(held)
		if held == "" {
			c = switchingCoder{}
		}
		running, inactive = scanRunning([]tmux.Pane{pane}, stored, c)
		if len(running) != 1 || running[0].Identifier != "began" || len(inactive) != 1 || inactive[0].SessionID != "cleared" {
			t.Fatalf("holding %q: running = %+v, inactive = %+v, want the pane's own session", held, running, inactive)
		}
	}

	notSwitching := lateCoder{sessions: lateSessions{byPID: map[int]string{4711: "cleared"}}}
	if running, _ = scanRunning([]tmux.Pane{pane}, stored, notSwitching); running[0].Identifier != "began" {
		t.Fatalf("running = %+v, want a coder that never switches on its pane's record", running)
	}
}

// Every switch moves what was arranged under the session before to the one
// after: a job steered under the conversation a task began, moved on by
// /clear, follows each further /clear and a /resume back to where it began.
func TestEverySwitchOfAPaneMovesFromTheSessionBefore(t *testing.T) {
	var got []string
	m := NewManager(config.Config{}, tmux.New(), switchingCoder{}, nil)
	m.OnMoved(func(from, to string) { got = append(got, from+">"+to) })
	for _, id := range []string{"began", "cleared", "cleared", "again", "began"} {
		m.announceMoves([]Running{{Identifier: id, TmuxSession: "began"}, {Identifier: "stays", TmuxSession: "stays"}})
	}
	if strings.Join(got, ",") != "began>cleared,cleared>again,again>began" {
		t.Fatalf("announced %v, want each switch once from the session before", got)
	}
}

// A pane remembers every session it moved to, so a restart of the cockpit
// moves what was arranged under the last one, not under the pane's name.
func TestARestartMovesFromTheLastSessionAPaneCarries(t *testing.T) {
	var got []string
	m := NewManager(config.Config{}, tmux.New(), switchingCoder{}, nil)
	m.OnMoved(func(from, to string) { got = append(got, from+">"+to) })
	moves := m.announceMoves([]Running{{Identifier: "again", TmuxSession: "began", Carried: []string{"cleared"}}})
	if strings.Join(got, ",") != "cleared>again" {
		t.Fatalf("announced %v, want the move from the session the pane carried last", got)
	}
	if len(moves) != 1 || moves[0].pane != "began" || !slices.Equal(carriedAfter(moves[0].carried, moves[0].to), []string{"cleared", "again"}) {
		t.Fatalf("moves = %+v, want the pane to carry both sessions", moves)
	}
	m.announceMoves([]Running{{Identifier: "again", TmuxSession: "began", Carried: []string{"cleared", "again"}}})
	if len(got) != 1 {
		t.Fatalf("announced %v, want a session the pane carries last announced once", got)
	}
}

// What a pane carries holds each session once, the latest last, and only so
// many of them. A value that is no identifier is not an address.
func TestAPaneCarriesEachSessionOnceAndOnlySoMany(t *testing.T) {
	if got := carriedAfter([]string{"a", "b", "c"}, "a"); !slices.Equal(got, []string{"b", "c", "a"}) {
		t.Fatalf("carried = %v, want a moved to the end", got)
	}
	var long []string
	for i := range maxCarried {
		long = append(long, "s"+strings.Repeat("x", i))
	}
	if got := carriedAfter(long, "new"); len(got) != maxCarried || got[0] != long[1] || got[maxCarried-1] != "new" {
		t.Fatalf("carried = %v, want the oldest dropped", got)
	}
	if got := carriedIDs(tmux.Pane{CoderIDs: " one  two;rm  three "}); !slices.Equal(got, []string{"one", "three"}) {
		t.Fatalf("carried ids = %v, want the identifiers alone", got)
	}
	pane := tmux.Pane{Name: "began", PID: "4711", Coder: "late", CoderIDs: "cleared"}
	running, _ := scanRunning([]tmux.Pane{pane}, nil, lateCoder{})
	if len(running) != 1 || !slices.Equal(running[0].Carried, []string{"cleared"}) {
		t.Fatalf("running = %+v, want the sessions the pane carries", running)
	}
}

// A coder started with a task runs on a pane named after its first
// conversation, one started without on a minted key. After /clear and
// /clear again every address it had reaches its terminal, so a page opened
// under any of them keeps typing and a reload finds it. A stop, a rename or a
// delete under an address that is a stored conversation acts on that
// conversation alone: it does not run, and the coder that left it is never
// stopped, renamed or deleted through it. The minted key names no
// conversation and stays the coder's own.
func TestEveryAddressReachesTheTerminalButASessionOfItsOwnIsNeverTheCoder(t *testing.T) {
	m := NewManager(config.Config{SnapshotCacheTTL: time.Hour}, tmux.New(), switchingCoder{}, nil)
	stored := []Session{{SessionID: "began"}, {SessionID: "cleared"}, {SessionID: "again"}, {SessionID: "listed"}, {SessionID: "now"}}
	m.snapshots.put(Snapshot{
		Running: []Running{
			{Identifier: "again", TmuxSession: "began", Carried: []string{"cleared", "again"}},
			{Identifier: "now", TmuxSession: "minted-key", Carried: []string{"listed", "now"}},
		},
		Resumable: stored,
	})
	for address, want := range map[string]string{"began": "again", "cleared": "again", "again": "again", "minted-key": "now", "listed": "now", "now": "now"} {
		r, err := m.ResolveRunning(address)
		if err != nil || r.Identifier != want {
			t.Errorf("the terminal under %s = %+v %v, want the coder running %s", address, r, err, want)
		}
	}
	for address, want := range map[string]string{"again": "again", "now": "now", "minted-key": "now"} {
		r, err := m.ResolveRunningSession(address)
		if err != nil || r.Identifier != want {
			t.Errorf("the session under %s = %+v %v, want the coder running %s", address, r, err, want)
		}
	}
	for _, left := range []string{"began", "cleared", "listed"} {
		if r, err := m.ResolveRunningSession(left); !errors.Is(err, ErrNotRunning) {
			t.Errorf("the session %s a coder left resolves to %+v %v, want it not running", left, r, err)
		}
		if _, err := m.Stop(left); !errors.Is(err, ErrNotRunning) {
			t.Errorf("a stop of the session %s a coder left answered %v, want it not running", left, err)
		}
		if r, ok := m.KeyedAs(left); ok {
			t.Errorf("an action on the session %s a coder left reaches %+v", left, r)
		}
		if r, ok := m.Addressed(left); !ok || r.TmuxSession == "" {
			t.Errorf("a page under the session %s a coder left reaches nothing", left)
		}
	}
	if r, ok := m.KeyedAs("minted-key"); !ok || r.Identifier != "now" {
		t.Errorf("an action under the minted key reaches %+v, want the coder it started", r)
	}
	if _, ok := m.Addressed("now"); ok {
		t.Error("the session a coder runs counts as an address it had before")
	}
}

// A conversation a coder left and resumed beside it runs in a pane of its
// own, for a coder started without a task and for one whose pane is named
// after the conversation it was started or resumed with. Its id reaches that
// pane alone: its page, its input and a job steered on it, and the news of
// the coder that left it never names it. Once it moves on too, a page on it
// follows the pane named after it.
func TestALeftSessionResumedBesideItsCoderIsACoderOfItsOwn(t *testing.T) {
	for _, leaving := range []Running{
		{Identifier: "cleared", TmuxSession: "minted-key", Carried: []string{"left", "cleared"}},
		{Identifier: "cleared", TmuxSession: "began", Carried: []string{"began", "left", "cleared"}},
	} {
		resumed := Running{Identifier: "left", TmuxSession: "left"}
		m := NewManager(config.Config{SnapshotCacheTTL: time.Hour}, tmux.New(), switchingCoder{}, nil)
		stored := []Session{{SessionID: "began"}, {SessionID: "left"}, {SessionID: "cleared"}, {SessionID: "after"}}
		for _, running := range [][]Running{{leaving, resumed}, {resumed, leaving}} {
			m.snapshots.put(Snapshot{Running: running, Resumable: stored})
			for _, resolve := range []func(string) (Running, error){m.ResolveRunning, m.ResolveRunningSession} {
				if r, err := resolve("left"); err != nil || r.TmuxSession != "left" {
					t.Errorf("%s: the resumed session resolves to %+v %v, want its own pane", leaving.TmuxSession, r, err)
				}
			}
			if r, ok := m.Addressed("left"); ok {
				t.Errorf("%s: the resumed session is an address of %+v", leaving.TmuxSession, r)
			}
			if r, ok := m.KeyedAs("left"); ok {
				t.Errorf("%s: an action on the resumed session reaches %+v", leaving.TmuxSession, r)
			}
			if r, ok := m.Addressed(leaving.TmuxSession); !ok || r.Identifier != "cleared" {
				t.Errorf("%s: the pane of the coder that left it answers %+v", leaving.TmuxSession, r)
			}
			keys := startKeys(running, []string{"cleared", "left"})
			if _, ok := keys["left"]; ok || keys[leaving.TmuxSession] != "cleared" {
				t.Errorf("%s: the news names %v, want the resumed session for nobody", leaving.TmuxSession, keys)
			}
		}
		moved := Running{Identifier: "after", TmuxSession: "left", Carried: []string{"left", "after"}}
		for _, running := range [][]Running{{leaving, moved}, {moved, leaving}} {
			m.snapshots.put(Snapshot{Running: running, Resumable: stored})
			if r, ok := m.Addressed("left"); !ok || r.Identifier != "after" {
				t.Errorf("%s: a page on the session both left reaches %+v, want the pane named after it", leaving.TmuxSession, r)
			}
			if keys := startKeys(running, []string{"cleared", "after"}); keys["left"] != "after" {
				t.Errorf("%s: the news names %v, want the session both left for the pane named after it", leaving.TmuxSession, keys)
			}
		}
	}
}

type otherCoder struct{ plainCoder }

func (otherCoder) ID() string { return "other" }

// A stop of the conversation a pane left reads that it does not run, from
// every coder: the pane named after it is a coder's, and only a pane no
// coder tagged is refused as one that is none.
func TestALeftSessionDoesNotRunWhileItsPaneDoes(t *testing.T) {
	bin := t.TempDir()
	line := func(name, coder string) string {
		return name + `\t4711\t1700000000\t0\t0\t\t\t` + coder + `\tname\t/work\t\t\t\t\t\t\t\n`
	}
	script := "#!/bin/sh\n[ \"$1\" = list-panes ] && printf '" + line("began", "late") + line("plain", "") + "'\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	for _, c := range []Coder{switchingCoder{}, otherCoder{}} {
		m := NewManager(config.Config{SnapshotCacheTTL: time.Hour}, tmux.New(), c, nil)
		snap := Snapshot{Resumable: []Session{{SessionID: "began"}, {SessionID: "cleared"}}}
		if c.ID() == "late" {
			snap.Running = []Running{{Identifier: "cleared", TmuxSession: "began", Carried: []string{"cleared"}}}
		}
		m.snapshots.put(snap)
		if _, err := m.Stop("began"); !errors.Is(err, ErrNotRunning) {
			t.Errorf("%s: a stop of the session the pane left answered %v, want it not running", c.ID(), err)
		}
		if _, err := m.ResolveRunningSession("plain"); err == nil || errors.Is(err, ErrNotRunning) {
			t.Errorf("%s: a pane no coder tagged answered %v, want it refused", c.ID(), err)
		}
	}
}

// The name a pane was started with belongs to the first session a pane
// started without one took. A session its process switched to later keeps
// its own name, also once the session the pane is named after was deleted.
func TestTheLaunchNameStaysWithTheFirstSessionOfAPane(t *testing.T) {
	untitled := func(ids ...string) []Session {
		var out []Session
		for _, id := range ids {
			out = append(out, Session{SessionID: id, Name: DisplayName("", id)})
		}
		return out
	}
	holding := func(id string) switchingCoder {
		return switchingCoder{sessions: switchingSessions{lateSessions{byPID: map[int]string{4711: id}}}}
	}
	keyed := tmux.Pane{Name: "minted-key", PID: "4711", Coder: "late", CoderName: "launch name"}
	cases := []struct {
		what    string
		pane    tmux.Pane
		carried string
		held    string
		want    string
	}{
		{"the first record of a pane started without one", keyed, "", "first", "launch name"},
		{"the first record once it is carried", keyed, "first", "first", "launch name"},
		{"a record after /clear", keyed, "first cleared", "cleared", DisplayName("", "cleared")},
		{"a record after /clear once the session the pane is named after went", tmux.Pane{Name: "began", PID: "4711", Coder: "late", CoderName: "launch name"}, "began cleared", "cleared", DisplayName("", "cleared")},
	}
	for _, c := range cases {
		pane := c.pane
		pane.CoderIDs = c.carried
		running, _ := scanRunning([]tmux.Pane{pane}, untitled("first", "cleared"), holding(c.held))
		if len(running) != 1 || running[0].Identifier != c.held || running[0].Name != c.want {
			t.Errorf("%s: running = %+v, want %q", c.what, running, c.want)
		}
	}
}

// A pane named after a stored session carries that session first when its
// process moves on, a pane started under a minted key carries only the
// sessions it took.
func TestAPaneNamedAfterASessionCarriesItFirst(t *testing.T) {
	bin := t.TempDir()
	calls := filepath.Join(bin, "calls")
	script := "#!/bin/sh\necho \"$@\" >> '" + calls + "'\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	m := NewManager(config.Config{}, tmux.New(), switchingCoder{}, nil)
	m.carry([]lateMove{
		{pane: "began", from: "began", to: "cleared"},
		{pane: "minted-key", from: "minted-key", to: "first"},
		{pane: "other", from: "cleared-before", to: "again", carried: []string{"cleared-before"}},
	}, []Session{{SessionID: "began"}, {SessionID: "cleared"}, {SessionID: "first"}})
	got, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	want := "set-option -t began @dc_coder_ids began cleared\n" +
		"set-option -t minted-key @dc_coder_ids first\n" +
		"set-option -t other @dc_coder_ids cleared-before again\n"
	if string(got) != want {
		t.Fatalf("tmux was told\n%s\nwant\n%s", got, want)
	}
}

func TestFreshSnapshotBypassesTheCacheAndDropsStaleComputes(t *testing.T) {
	cache := &snapshotCache{ttl: time.Hour}
	_, staleGen, ok := cache.get()
	if ok {
		t.Fatal("an empty cache returned a hit")
	}
	freshGen := cache.advance()
	cache.putIf(Snapshot{Running: []Running{{Identifier: "stale"}}}, staleGen)
	if _, _, ok := cache.get(); ok {
		t.Fatal("a stale compute populated the cache after advance")
	}
	cache.putIf(Snapshot{Running: []Running{{Identifier: "fresh"}}}, freshGen)
	got, _, ok := cache.get()
	if !ok || len(got.Running) != 1 || got.Running[0].Identifier != "fresh" {
		t.Fatalf("cache = %+v ok=%v, want fresh", got.Running, ok)
	}
	cache.invalidate()
	cache.putIf(Snapshot{Running: []Running{{Identifier: "older"}}}, freshGen)
	if _, _, ok := cache.get(); ok {
		t.Fatal("a compute populated the cache after invalidate")
	}

	bin := t.TempDir()
	paneLine := "minted-key\t4711\t1700000000\t0\t0\t\t\tlate\tlaunch\t/work/app\t\t\t\t\t\t\t"
	script := "#!/bin/sh\nif [ \"$1\" = list-panes ]; then printf '%s\\n' '" + paneLine + "'; fi\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	repo := &mutableLateRepo{byPID: map[int]string{}}
	m := NewManager(config.Config{SnapshotCacheTTL: time.Hour}, tmux.New(), mutableLateCoder{repo: repo}, nil)
	if snap := m.Snapshot(); len(snap.Running) != 1 || snap.Running[0].Identifier != "minted-key" {
		t.Fatalf("initial snapshot = %+v, want minted key", snap.Running)
	}
	repo.byPID[4711] = "conv-1"
	repo.list = []Session{{SessionID: "conv-1", Name: "first", CWD: "/work/app"}}
	if snap := m.Snapshot(); len(snap.Running) != 1 || snap.Running[0].Identifier != "minted-key" {
		t.Fatalf("cached snapshot = %+v, want stale minted key", snap.Running)
	}
	if snap := m.FreshSnapshot(); len(snap.Running) != 1 || snap.Running[0].Identifier != "conv-1" {
		t.Fatalf("fresh snapshot = %+v, want conv-1", snap.Running)
	}
	if snap := m.Snapshot(); len(snap.Running) != 1 || snap.Running[0].Identifier != "conv-1" {
		t.Fatalf("snapshot after fresh = %+v, want conv-1 cached", snap.Running)
	}
}

type mutableLateCoder struct {
	Coder
	repo *mutableLateRepo
}

func (c mutableLateCoder) ID() string                           { return "late" }
func (c mutableLateCoder) SessionRepository() SessionRepository { return c.repo }

type mutableLateRepo struct {
	SessionRepository
	byPID map[int]string
	list  []Session
}

func (r *mutableLateRepo) List() []Session { return r.list }
func (r *mutableLateRepo) ProcessSession(pid int) (string, bool) {
	id, ok := r.byPID[pid]
	return id, ok
}
