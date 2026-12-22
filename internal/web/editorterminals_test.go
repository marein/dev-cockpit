package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/activity"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/notify"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/recent"
	"github.com/marein/dev-cockpit/internal/shell"
	"github.com/marein/dev-cockpit/internal/tmux"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// wandererCoder is a made up coder whose running process switches between
// sessions.
type wandererCoder struct {
	coder.Coder
	sessions *wandererSessions
}

func (wandererCoder) ID() string                                   { return "wanderer" }
func (c wandererCoder) SessionRepository() coder.SessionRepository { return c.sessions }

type wandererSessions struct {
	storedSessions
	holds string
}

func (*wandererSessions) SwitchesSessions() bool                      { return true }
func (r *wandererSessions) ProcessSession(int) (string, bool)         { return r.holds, r.holds != "" }
func (*wandererSessions) ListFiles(string) ([]filesystem.File, error) { return nil, nil }

// wandererServer runs one such coder in the project app, in a pane named after
// a key of the cockpit, and an older shell outside the project.
func wandererServer(t *testing.T) (*Server, *wandererSessions) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	root, state, bin := t.TempDir(), t.TempDir(), t.TempDir()
	dir := filepath.Join(root, "app")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\n[ \"$1\" = list-panes ] && printf 'older-shell\\t4712\\t1600000000\\t0\\t0\\tshell\\t" + root + "\\t\\t\\t\\t\\t\\t\\t\\t\\t\\t\\nminted-key\\t4711\\t1700000000\\t0\\t0\\t\\t\\twanderer\\t\\t" + dir + "\\t\\t\\t\\t\\t\\t1700000000123\\t\\n'\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	sessions := &wandererSessions{storedSessions: storedSessions{list: []coder.Session{{SessionID: "first", CWD: dir}, {SessionID: "second", CWD: dir}}}}
	projects := project.NewRepository(root, recent.New(filepath.Join(state, "recent.json")))
	return &Server{
		coders:         []*coder.Manager{coder.NewManager(config.Config{}, tmux.New(), wandererCoder{sessions: sessions}, projects)},
		shells:         shell.NewShells(config.Config{}, tmux.New(), projects, nil),
		projects:       projects,
		activity:       activity.NewTracker(),
		terminalRecent: recent.New(filepath.Join(state, "recent-terminals.json")),
		notifier:       notify.NewService(filepath.Join(state, "notifications.json"), nil),
	}, sessions
}

// The Terminals entry remembers a terminal by the id it was opened under. It
// still opens that coder after the coder moved to another session.
func TestTheTerminalsEntryOpensTheCoderThatMovedSince(t *testing.T) {
	s, sessions := wandererServer(t)
	s.terminalRecent.Touch("minted-key")
	for _, runs := range []string{"first", "second"} {
		sessions.holds = runs
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/terminals", nil)
		s.handleTerminalsEntry(c)
		if to := rec.Header().Get("Location"); to != "/coders/"+runs {
			t.Errorf("running %s: the entry opens %q", runs, to)
		}
	}
}

// The fragment gives a terminal the same launch through every session its coder
// runs, and the tab streams and types under it. The id and the address of the
// coder's page follow the session.
func TestTheEditorsTerminalKeepsItsLaunchWhileTheCodersIDMoves(t *testing.T) {
	s, sessions := wandererServer(t)
	const launch = "minted-key-1700000000123"
	for _, runs := range []string{"", "first", "second", "first"} {
		sessions.holds = runs
		want := runs
		if want == "" {
			want = "minted-key"
		}
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/projects/app/editor/terminals", nil)
		got := s.editorTerminals(c, render.Page{}, "app")
		if len(got) != 1 {
			t.Fatalf("running %q: the fragment lists %+v", runs, got)
		}
		one := got[0]
		if one.ID != want || one.URL != "/coders/"+want || one.Launch != launch {
			t.Errorf("running %q: listed as %s at %s with the launch %s", runs, one.ID, one.URL, one.Launch)
		}
		if one.StreamURL != "/coders/"+launch+"/stream" || one.InputURL != "/coders/"+launch+"/input" || one.FilesData == nil || one.FilesData.Identifier != launch {
			t.Errorf("running %q: the view goes by %s, %s and %+v", runs, one.StreamURL, one.InputURL, one.FilesData)
		}
		if held := " " + one.Held + " "; !strings.Contains(held, " "+launch+" ") || (runs != "" && !strings.Contains(held, " minted-key ")) || strings.Contains(held, " "+want+" ") {
			t.Errorf("running %q: the terminal answers to %q", runs, one.Held)
		}
		for _, address := range []gin.HandlerFunc{s.coderAddress, s.coderSessionAddress} {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Params = gin.Params{{Key: "id", Value: launch}}
			address(c)
			if id := c.Param("id"); id != want {
				t.Errorf("running %q: a route under the launch serves %s", runs, id)
			}
		}
	}
}

// A coder's page types into the launch of its terminal. Once that terminal
// ended, its input reaches no other coder, not even one that runs the same
// session, and the refusal says what became of the session.
func TestTypingIntoAnEndedLaunchReachesNoOtherCoder(t *testing.T) {
	s, sessions := wandererServer(t)
	sessions.holds = "second"
	for _, one := range []struct{ session, says string }{
		{"first", "Resume it from the projects page"},
		{"second", "Refresh the stream"},
		{"", "no session to resume"},
	} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Params = gin.Params{{Key: "id", Value: "ended-1600000000000"}}
		c.Request = httptest.NewRequest(http.MethodPost, "/coders/ended-1600000000000/input", strings.NewReader(`{"items":[{"text":"x"}],"session":"`+one.session+`"}`))
		s.handleCoderInput(c)
		if rec.Code != http.StatusGone || !strings.Contains(rec.Body.String(), one.says) {
			t.Errorf("opened on %q: the input answered %d %s", one.session, rec.Code, rec.Body.String())
		}
	}
}
