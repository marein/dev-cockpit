package coder

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/tmux"
)

// A launch leads to the coder in its terminal through every session the coder
// runs, for the stream, for an action and for input. It never leads to another
// coder, not even to one that runs the session the terminal is named after.
func TestALaunchStaysWithItsTerminalWhateverSessionRuns(t *testing.T) {
	started := time.UnixMilli(1700000000123)
	launch := Running{TmuxSession: "began", StartedAt: started}.Launch()
	m := NewManager(config.Config{SnapshotCacheTTL: time.Hour}, tmux.New(), switchingCoder{}, nil)
	beside := Running{Identifier: "began", TmuxSession: "minted-key", StartedAt: started, Carried: []string{"began"}}
	stored := []Session{{SessionID: "began"}, {SessionID: "cleared"}, {SessionID: "again"}}
	for _, step := range []struct {
		runs    string
		carried []string
		beside  bool
	}{
		{"began", nil, false},
		{"cleared", []string{"began", "cleared"}, false},
		{"again", []string{"began", "cleared", "again"}, true},
		{"cleared", []string{"began", "again", "cleared"}, true},
	} {
		running := []Running{{Identifier: step.runs, TmuxSession: "began", StartedAt: started, Carried: step.carried}}
		if step.beside {
			running = append(running, beside)
		}
		m.snapshots.put(Snapshot{Running: running, Resumable: stored})
		for name, resolve := range map[string]func(string) (Running, error){"terminal": m.ResolveRunning, "action": m.ResolveRunningSession} {
			if r, err := resolve(launch); err != nil || r.TmuxSession != "began" || r.Identifier != step.runs {
				t.Errorf("running %s: the %s of the launch is %+v %v", step.runs, name, r, err)
			}
		}
		if got := m.ListedID(launch); got != step.runs {
			t.Errorf("running %s: what is typed under the launch counts for %s", step.runs, got)
		}
		if got := m.paneOf(launch); got != "began" {
			t.Errorf("running %s: the launch types into %s", step.runs, got)
		}
		if step.beside {
			if got := m.paneOf("began"); got != "minted-key" {
				t.Errorf("running %s: the resumed session types into %s, want its own pane", step.runs, got)
			}
		}
	}
	if next := (Running{TmuxSession: "began", StartedAt: started.Add(time.Second)}).Launch(); next == launch {
		t.Error("a later life of the pane has the launch of the one before")
	}
	m.snapshots.put(Snapshot{Running: []Running{beside}, Resumable: stored})
	if r, err := m.ResolveRunning(launch); !errors.Is(err, ErrNotRunning) {
		t.Errorf("the launch of a coder that ended leads to %+v %v", r, err)
	}
}

// Between two sessions a coder's process holds none. The pane then stays listed
// under the last one, not under its own name.
func TestAPaneBetweenTwoSessionsStaysWithTheLast(t *testing.T) {
	stored := []Session{{SessionID: "began", CWD: "/work/app"}, {SessionID: "cleared", CWD: "/work/app"}}
	for _, name := range []string{"began", "minted-key"} {
		pane := tmux.Pane{Name: name, PID: "4711", Coder: "late", CoderDir: "/work/app", CoderIDs: "began cleared"}
		running, inactive := scanRunning([]tmux.Pane{pane}, stored, switchingCoder{})
		if len(running) != 1 || running[0].Identifier != "cleared" {
			t.Errorf("the pane %s runs %+v, want the session it ran last", name, running)
		}
		if len(inactive) != 1 || inactive[0].SessionID != "began" {
			t.Errorf("the pane %s leaves %+v to resume", name, inactive)
		}
	}
	pane := tmux.Pane{Name: "minted-key", PID: "4711", Coder: "late", CoderDir: "/work/app", CoderIDs: "began cleared"}
	if running, _ := scanRunning([]tmux.Pane{pane}, stored, lateCoder{}); running[0].Identifier != "minted-key" {
		t.Errorf("a coder that never switches runs %+v, want its key", running)
	}
}

// A session is resumed in a pane named after it. If a coder that left the
// session holds that pane, the session gets a pane named after a fresh key. Any
// other pane of that name refuses the resume.
func TestALeftSessionComesBackInAPaneOfItsOwn(t *testing.T) {
	bin := t.TempDir()
	line := func(name, coder string) string {
		return name + `\t4711\t1700000000\t0\t0\t\t\t` + coder + `\t\t/work\t\t\t\t\t\t\t\n`
	}
	script := "#!/bin/sh\n[ \"$1\" = list-panes ] && printf '" + line("began", "late") + line("plain", "") + "'\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	switching := NewManager(config.Config{}, tmux.New(), switchingCoder{}, nil)
	if pane, err := switching.resumePane("free"); err != nil || pane != "free" {
		t.Errorf("a free name gives %q %v", pane, err)
	}
	if pane, err := switching.resumePane("began"); err != nil || pane == "began" || pane == "" {
		t.Errorf("the left session comes back in %q %v, want a pane of its own", pane, err)
	}
	if pane, err := switching.resumePane("plain"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("a pane of nobody's gives %q %v, want a refusal", pane, err)
	}
	if pane, err := NewManager(config.Config{}, tmux.New(), lateCoder{}, nil).resumePane("began"); err == nil {
		t.Errorf("a coder that never switches gets %q, want a refusal", pane)
	}
}
