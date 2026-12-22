package opencode

import (
	"os"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/clirun"
	"github.com/marein/dev-cockpit/internal/coder"
)

// The explicit width switch is unconditional: it stands even when there is no
// inbox and the config write fails, because it is what keeps umlauts on the
// screen and nothing else in the environment has a say in it.
func TestEnvAlwaysSwitchesExplicitWidthOff(t *testing.T) {
	for name, r := range map[string]runtime{
		"a bare runtime": {},
		"no inbox and a refused config write": {
			ensureTheme: func() error { return os.ErrPermission },
		},
	} {
		if env := r.Env(); env[explicitWidthEnv] != "0" {
			t.Errorf("%s: explicit width is not switched off: %v", name, env)
		}
	}
}

// The task waits in the created session, the command only names the session
// the plugin starts. Without a task there is nothing to start.
func TestStartCommandOpensThePreparedSession(t *testing.T) {
	start := coder.SessionStart{SessionID: "sid", Name: "name", Workdir: "/my work", NativeID: "ses_fresh", AutomaticApproval: true, Task: "go"}
	if got, want := (runtime{}).StartCommand(start), "cd '/my work' && exec env DEV_COCKPIT_START_SESSION='ses_fresh' opencode --standalone --auto --session 'ses_fresh'"; got != want {
		t.Errorf("with a task: got %s, want %s", got, want)
	}
	start.Task, start.AutomaticApproval = " ", false
	if got, want := (runtime{}).StartCommand(start), "cd '/my work' && exec opencode --standalone --session 'ses_fresh'"; got != want {
		t.Errorf("without a task: got %s, want %s", got, want)
	}
}

// A plain start hands the task to the TUI as text, whatever it starts with.
func TestAPlainStartCarriesTheTaskAsText(t *testing.T) {
	for _, task := range []string{"-dxdebug.idekey=PHPSTORM", "--help", "-", "Fix the user's login"} {
		command := runtime{}.StartCommand(coder.SessionStart{SessionID: "sid", Workdir: "/work", Task: task})
		if want := "exec opencode --standalone --prompt=" + clirun.ShellQuote(task); !strings.HasSuffix(command, want) {
			t.Errorf("want %q at the end, got %s", want, command)
		}
	}
	if command := (runtime{}).StartCommand(coder.SessionStart{SessionID: "sid", Workdir: "/work"}); !strings.HasSuffix(command, "exec opencode --standalone") {
		t.Errorf("a start without anything: %s", command)
	}
}

func TestResumeCommandResumesTheStoredSession(t *testing.T) {
	r := runtime{sessions: fixtureRepository(t, sessionFixtures)}
	command := r.ResumeCommand("ses_fc6480f13ffeS2hWoSoid3ir6k", "/work", true)
	for _, want := range []string{"cd '/work'", "exec opencode --standalone", " --auto", "--session 'ses_fc6480f13ffeS2hWoSoid3ir6k'"} {
		if !strings.Contains(command, want) {
			t.Errorf("resume command misses %q: %s", want, command)
		}
	}
}

// A conversation handed over to a terminal is stored under the cockpit's id;
// the resume has to reach opencode under opencode's own.
func TestResumeCommandResolvesTheCockpitId(t *testing.T) {
	r := runtime{sessions: fixtureRepository(t, sessionFixtures)}
	command := r.ResumeCommand("11111111-2222-4333-8444-555555555555", "/work", true)
	if !strings.Contains(command, "--session 'ses_fc6374637ffeU6S5j7RziNAGjI'") {
		t.Fatalf("the resume has to carry opencode's own id: %s", command)
	}
}

// The CLI mints its own session ids and takes no name, so the runtime says
// both: the manager then matches the fresh session on the working directory
// instead of waiting for a name match that can never happen.
func TestTheRuntimeSaysItsSessionsAreUnnamed(t *testing.T) {
	var r any = runtime{}
	naming, ok := r.(coder.SessionNaming)
	if !ok {
		t.Fatal("the opencode runtime has to answer coder.SessionNaming")
	}
	if naming.NamesSessions() {
		t.Fatal("opencode has no name flag, the runtime must not claim one")
	}
	if (runtime{}).UsesProvidedSessionID() {
		t.Fatal("opencode takes only ids of its own form")
	}
}

// opencode records every session in its database, so it answers activity from
// that record: the capability is what keeps the manager off the screen, whose
// input line carries the TUI's own draft. The reading itself is tested in
// activity_test.go.
func TestOpenCodeReportsSessionActivity(t *testing.T) {
	var c any = New("", nil)
	if _, ok := c.(coder.ActivityReporter); !ok {
		t.Fatal("opencode keeps a record, it has to answer from it")
	}
}
