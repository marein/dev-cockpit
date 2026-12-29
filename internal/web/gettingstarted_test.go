package web

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/settings"
	"github.com/marein/dev-cockpit/internal/web/render"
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

// A fresh install shows the first steps, Hide ends them for good and lands
// back on the projects page.
func TestGettingStartedShowsUntilHidden(t *testing.T) {
	s := gettingStartedServer(t)
	if got := s.gettingStarted(); got != (render.GettingStarted{FirstSteps: true}) {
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
	if s.gettingStarted().FirstSteps {
		t.Fatal("the first steps came back after Hide")
	}
}

// The first assistant ends the steps, and the settings keep that beyond it.
func TestGettingStartedEndsWithAnAssistant(t *testing.T) {
	s := gettingStartedServer(t)
	if _, err := s.assistants.Create("claude"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if s.gettingStarted().FirstSteps {
		t.Fatal("the first steps stand beside an assistant")
	}
	if got := s.settings.Get(gettingStartedKey); got != "done" {
		t.Fatalf("the settings hold %q, want done", got)
	}
	s.assistants = nil
	if s.gettingStarted().FirstSteps {
		t.Fatal("the first steps came back after the assistant was deleted")
	}
}
