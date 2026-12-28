package web

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/settings"
	"github.com/marein/dev-cockpit/internal/tmux"
)

func gettingStartedServer(t *testing.T) *Server {
	t.Helper()
	stateDir := t.TempDir()
	conversations, _, err := assistant.New(stateDir, oneCoder{}, assistant.Cockpit{StateDir: stateDir})
	if err != nil {
		t.Fatalf("assistant: %v", err)
	}
	return &Server{assistants: conversations, settings: settings.New(filepath.Join(stateDir, "settings.json"))}
}

// startedCoders is one coder CLI that holds a stored session.
func startedCoders() []*coder.Manager {
	sessions := &storedSessions{list: []coder.Session{{SessionID: storedSession}}}
	return []*coder.Manager{coder.NewManager(config.Config{}, tmux.New(), storedCoder{sessions: sessions}, nil)}
}

// A fresh install shows the first steps, Hide ends them for good and lands
// back on the projects page.
func TestGettingStartedShowsUntilHidden(t *testing.T) {
	s := gettingStartedServer(t)
	if show, coder, assistant := s.gettingStarted(); !show || coder || assistant {
		t.Fatal("a fresh install shows no first steps")
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/projects/getting-started", s.handleGettingStartedHide)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/projects/getting-started", nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/projects" {
		t.Fatalf("hide answered %d to %q", rec.Code, rec.Header().Get("Location"))
	}
	if show, _, _ := s.gettingStarted(); show {
		t.Fatal("the first steps came back after Hide")
	}
}

// One of the two keeps the steps and is ticked off.
func TestGettingStartedStaysWithOnlyACoder(t *testing.T) {
	s := gettingStartedServer(t)
	s.coders = startedCoders()
	if show, coder, assistant := s.gettingStarted(); !show || !coder || assistant {
		t.Fatalf("with a coder alone got show=%v coder=%v assistant=%v", show, coder, assistant)
	}
	if got := s.settings.Get(gettingStartedKey); got != "" {
		t.Fatalf("the settings hold %q, want nothing", got)
	}
}

func TestGettingStartedStaysWithOnlyAnAssistant(t *testing.T) {
	s := gettingStartedServer(t)
	if _, err := s.assistants.Create("claude"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if show, coder, assistant := s.gettingStarted(); !show || coder || !assistant {
		t.Fatalf("with an assistant alone got show=%v coder=%v assistant=%v", show, coder, assistant)
	}
	if got := s.settings.Get(gettingStartedKey); got != "" {
		t.Fatalf("the settings hold %q, want nothing", got)
	}
}

// Once both were seen the steps are over, and the settings keep that beyond
// the two.
func TestGettingStartedEndsWithACoderAndAnAssistant(t *testing.T) {
	s := gettingStartedServer(t)
	s.coders = startedCoders()
	if _, err := s.assistants.Create("claude"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if show, _, _ := s.gettingStarted(); show {
		t.Fatal("the first steps stand beside a coder and an assistant")
	}
	if got := s.settings.Get(gettingStartedKey); got != "done" {
		t.Fatalf("the settings hold %q, want done", got)
	}
	s.coders = nil
	s.assistants = nil
	if show, _, _ := s.gettingStarted(); show {
		t.Fatal("the first steps came back after both were deleted")
	}
}
