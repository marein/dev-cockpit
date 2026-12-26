package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
	codercopilot "github.com/marein/dev-cockpit/internal/coder/copilot"
	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/localapi"
	"github.com/marein/dev-cockpit/internal/tmux"
)

type threeCoders struct{}

func (threeCoders) Available() []assistant.CoderInfo {
	return []assistant.CoderInfo{{ID: "copilot"}, {ID: "claude"}, {ID: "codex"}}
}

// callerCreateServer serves copilot before claude, and codex not at all. The
// model a start answers is the start default of the coder that started.
func callerCreateServer(t *testing.T) (*Server, string) {
	t.Helper()
	s, _, work, stateDir := steerCreateServer(t)
	conversations, _, err := assistant.New(stateDir, threeCoders{}, assistant.Cockpit{StateDir: stateDir})
	if err != nil {
		t.Fatal(err)
	}
	s.assistants = conversations
	s.coders = append([]*coder.Manager{coder.NewManager(config.Config{}, tmux.New(), codercopilot.New(nil), s.projects)}, s.coders...)
	for _, co := range s.coders {
		co.SetModelDefaults(func() assistant.ModelDefaults { return assistant.ModelDefaults{Start: co.ID() + "-start"} })
	}
	return s, work
}

func TestACoderThatIsNotNamedIsTheCallersOwn(t *testing.T) {
	s, _ := callerCreateServer(t)
	assistantOn := func(coderID string) string {
		made, err := s.assistants.Create(coderID)
		if err != nil {
			t.Fatal(err)
		}
		return made.ID
	}
	triggerOn := func(coderID string) string {
		made, err := s.assistants.Events().Add(assistant.TriggerSpec{Owner: assistant.GlobalOwner, Event: "coder-news", Task: "x",
			CoderID: coderID, CoderSet: true, Model: assistant.ModelCLI, ModelSet: true})
		if err != nil {
			t.Fatal(err)
		}
		return made.ID
	}
	onClaude, triggerOnClaude := assistantOn("claude"), triggerOn("claude")
	for _, tc := range []struct {
		name, caller, coder, want string
		browser                   bool
	}{
		{name: "an assistant", caller: onClaude, want: "claude"},
		{name: "a global trigger", caller: triggerOnClaude, want: "claude"},
		{name: "an assistant that names one", caller: onClaude, coder: "copilot", want: "copilot"},
		{name: "a global trigger that names one", caller: triggerOnClaude, coder: "copilot", want: "copilot"},
		{name: "an assistant on a coder that is not served", caller: assistantOn("codex"), want: "copilot"},
		{name: "a global trigger on a coder that is not served", caller: triggerOn("codex"), want: "copilot"},
		{name: "a call without a caller", want: "copilot"},
		{name: "a caller that does not exist", caller: "nobody", want: "copilot"},
		{name: "a browser that claims to be one", caller: onClaude, browser: true, want: "copilot"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/coders/new", strings.NewReader(url.Values{"coder": {tc.coder}}.Encode()))
			c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			c.Request.Header.Set(localapi.AssistantHeader, tc.caller)
			c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), localCallKey, !tc.browser))
			got, err := s.coderFromRequest(c)
			if err != nil {
				t.Fatal(err)
			}
			if got.ID() != tc.want {
				t.Errorf("picked %s, want %s", got.ID(), tc.want)
			}
		})
	}
}

func TestAStartTakesTheDefaultsAndLevelsOfTheCallersCoder(t *testing.T) {
	s, work := callerCreateServer(t)
	made, err := s.assistants.Create("claude")
	if err != nil {
		t.Fatal(err)
	}
	if got := createCoderAs(t, s, url.Values{"project": {work}}, true, made.ID); got["model"] != "claude-start" {
		t.Errorf("started on %v, want claude's start default", got["model"])
	}
	form := url.Values{"project": {work}, "model": {"opus"}, "effort": {"high"}}
	if got := createCoderAs(t, s, form, true, made.ID); got["model"] != "opus" || got["effort"] != "high" {
		t.Errorf("started on %v at %v", got["model"], got["effort"])
	}
	if rec := createCoder(t, s, form); rec.Code != http.StatusBadRequest {
		t.Errorf("copilot took an effort: %d %s", rec.Code, rec.Body)
	}
}
