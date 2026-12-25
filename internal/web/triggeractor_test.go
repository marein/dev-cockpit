package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/approval"
	"github.com/marein/dev-cockpit/internal/askpass"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/localapi"
)

func addGlobalTrigger(t *testing.T, s *Server, name string) assistant.Trigger {
	t.Helper()
	trigger, err := s.assistants.Events().Add(assistant.TriggerSpec{Owner: assistant.GlobalOwner, Name: name, NameSet: true, Event: "coder-news", Task: "x",
		CoderID: "claude", CoderSet: true, Model: assistant.ModelCLI, ModelSet: true})
	if err != nil {
		t.Fatal(err)
	}
	return trigger
}

// Every route of the table is a real one, so a route that moves takes its
// refusal along.
func TestTheRefusedRoutesExist(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	(&Server{}).registerRoutes(r)
	routes := map[string]bool{}
	for _, route := range r.Routes() {
		routes[route.Method+" "+route.Path] = true
	}
	for route := range triggerRefusals {
		if !routes[route] {
			t.Errorf("no route answers %q", route)
		}
	}
}

func TestAGlobalTriggerIsRefusedWhatItMayNotDo(t *testing.T) {
	ts := globalTriggerServer(t)
	trigger := addGlobalTrigger(t, ts.s, "Nightly")
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(ts.s.refuseTrigger)
	passed := func(c *gin.Context) { c.JSON(http.StatusTeapot, gin.H{}) }
	for route := range triggerRefusals {
		method, path, _ := strings.Cut(route, " ")
		r.Handle(method, path, passed)
	}
	r.GET(GlobalTriggersPath, passed)
	r.GET(GlobalTriggersPath+"/:id", passed)
	r.POST(GlobalTriggersPath, passed)
	r.POST("/coders/:id/resume", passed)
	r.POST("/coders/:id/input", passed)
	call := func(method, as string, local bool, target string, form url.Values) (int, string) {
		req := httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set(localapi.AssistantHeader, as)
		req = req.WithContext(context.WithValue(req.Context(), localCallKey, local))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		var answer struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &answer)
		return rec.Code, answer.Error
	}
	for _, tc := range []struct {
		method, target string
		form           url.Values
		want           string
	}{
		{"POST", "/coders/new", url.Values{"prompt": {"x"}}, ""},
		{"POST", "/coders/new", url.Values{"prompt": {"x"}, "done_when": {"y"}}, assistant.TriggerSteersNoStart},
		{"POST", "/coders/new", url.Values{"prompt": {"x"}, "then": {"y"}}, assistant.TriggerSteersNoStart},
		{"POST", "/coders/x/resume", nil, ""},
		{"POST", "/coders/x/input", nil, ""},
		{"POST", "/assistants/jobs", url.Values{"form": {"steer"}}, assistant.TriggerSteersNoCoder},
		{"POST", "/assistants/jobs", url.Values{"form": {"release"}}, assistant.TriggerReleasesNoJob},
		{"GET", "/assistants/models/resolved", nil, assistant.TriggerHasOwnModel},
		{"POST", "/assistants/" + trigger.ID, url.Values{"form": {"model"}}, assistant.TriggerHasOwnModel},
		{"POST", "/assistants/" + assistantA, url.Values{"form": {"model"}}, assistant.TriggerHasOwnModel},
		{"POST", "/assistants/" + assistantA, url.Values{"form": {"message"}}, ""},
		{"POST", "/assistants/" + assistantA, url.Values{"form": {"rename"}}, ""},
		{"POST", "/assistants/" + assistantA, url.Values{"form": {"delete"}}, ""},
		{"GET", "/assistants/triggers", nil, assistant.TriggerListsGlobal},
		{"GET", "/assistants/triggers?assistant=all", nil, assistant.TriggerListsGlobal},
		{"GET", "/triggers", nil, ""},
		{"GET", "/triggers/" + trigger.ID, nil, ""},
		{"GET", "/assistants/triggers?timezone", nil, ""},
		{"POST", "/assistants/triggers", url.Values{"form": {"new"}}, assistant.TriggerMakesGlobal},
		{"POST", "/triggers", url.Values{"form": {"new"}}, ""},
		{"POST", "/assistants/triggers", url.Values{"form": {"timezone"}}, ""},
	} {
		code, got := call(tc.method, trigger.ID, true, tc.target, tc.form)
		if got != tc.want || (code == http.StatusForbidden) != (tc.want != "") {
			t.Errorf("%s %s %v answered %d %q, want %q", tc.method, tc.target, tc.form, code, got, tc.want)
		}
		for _, other := range []string{assistantA, "", "nobody"} {
			if code, _ := call(tc.method, other, true, tc.target, tc.form); code != http.StatusTeapot {
				t.Errorf("%s %s of %q was refused", tc.method, tc.target, other)
			}
		}
		if code, _ := call(tc.method, trigger.ID, false, tc.target, tc.form); code != http.StatusTeapot {
			t.Errorf("%s %s of a browser that names a trigger was refused", tc.method, tc.target)
		}
	}
}

// ask is one call over the socket as a caller of the fixture's own choice.
func (f *composeFixture) ask(t *testing.T, as, target string, form url.Values) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set(localapi.AssistantHeader, as)
	req = req.WithContext(context.WithValue(req.Context(), localCallKey, true))
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec.Code, decodeJSON(t, rec)
}

func (f *composeFixture) waitHistory(t *testing.T, id string, n int) []assistant.Message {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		kept := f.s.assistants.Events().History(id)
		if len(kept) >= n {
			return kept
		}
		if time.Now().After(deadline) {
			t.Fatalf("the history holds %d entries, want %d", len(kept), n)
		}
	}
}

func TestAnApprovalOfAGlobalTriggerNamesItAndEndsInItsHistory(t *testing.T) {
	f := newComposeFixture(t)
	approvalsLetGo(t, f.stateDir)
	trigger := addGlobalTrigger(t, f.s, "Nightly")
	other := addGlobalTrigger(t, f.s, "Other")
	compose := "/projects/shop/docker/compose"

	code, answer := f.ask(t, trigger.ID, compose, url.Values{"action": {"down-volumes"}})
	if code != http.StatusOK || answer["pending"] != true || answer["history"] != true {
		t.Fatalf("the action answered %d %v", code, answer)
	}
	q := f.waitQuestion(t)
	if q.Assistant != "Nightly" || q.AskedBy != askpass.AskedByTrigger {
		t.Fatalf("the question names %q, asked by %q", q.Assistant, q.AskedBy)
	}
	if views := f.s.gitPromptViews(); len(views) != 1 || views[0].Page != GlobalTriggerURL(trigger.ID, "") {
		t.Fatalf("the question stands on %+v", views)
	}
	if cards := f.s.triggerApprovals(trigger.ID); len(cards) != 1 || !strings.Contains(cards[0], q.Key) || len(f.s.triggerApprovals(other.ID)) != 0 {
		t.Fatalf("the trigger's page shows %v", cards)
	}
	f.decide(t, q, true, false)
	kept := f.waitHistory(t, trigger.ID, 2)
	if kept[0].Note.Source != assistant.NoteApproval && kept[1].Note.Source != assistant.NoteApproval {
		t.Fatalf("no note of the approval in %+v", kept)
	}
	const inHistory = "a note lands in this trigger's history when it ends."
	if told := kept[0].Content + kept[1].Content; !strings.Contains(told, inHistory) || strings.Contains(told, "this thread") {
		t.Fatalf("the notes read %q", told)
	}
	id, _ := askpass.ApprovalID(q.Key)
	for owner, want := range map[string]string{trigger.ID: inHistory, f.owner: "a note lands in this thread when it ends."} {
		outcome, ok := f.s.composeApprovalStarted(approval.Approval{ID: id, Owner: owner, Kind: approvalComposeActions, Key: "shop\n\ndown-volumes"})
		if !ok || !strings.HasSuffix(outcome.Text, want) {
			t.Fatalf("after a restart the approval of %s reads %q, want %q", owner, outcome.Text, want)
		}
	}

	code, answer = f.ask(t, trigger.ID, compose, url.Values{"action": {"up"}})
	if code != http.StatusOK || answer["run"] == nil || answer["history"] != true {
		t.Fatalf("the start answered %d %v", code, answer)
	}
	kept = f.waitHistory(t, trigger.ID, 3)
	if last := kept[2]; last.Note.Source != assistant.NoteCompose || !strings.Contains(last.Content, url.QueryEscape(GlobalTriggerURL(trigger.ID, ""))) {
		t.Fatalf("the end of the run is kept as %+v", last)
	}
	if c, _ := f.s.assistants.Get(f.owner); len(c.Messages) != 0 {
		t.Fatal("the assistant's thread took a note of the trigger")
	}

	f.waitNoQuestion(t)
	if code, _ = f.ask(t, trigger.ID, compose, url.Values{"action": {"down-volumes"}}); code != http.StatusOK {
		t.Fatalf("the action answered %d", code)
	}
	f.waitQuestion(t)
	f.router.POST(assistantTriggersPath, f.s.handleAssistantTriggersAction)
	if code, answer = f.ask(t, other.ID, assistantTriggersPath, url.Values{"form": {"remove"}, "id": {trigger.ID}}); code != http.StatusOK {
		t.Fatalf("the removal answered %d %v", code, answer)
	}
	f.waitNoQuestion(t)
	if waiting := f.s.approvals.Waiting(); len(waiting) != 0 {
		t.Fatalf("%d approvals wait for a deleted trigger", len(waiting))
	}
}

func TestARunStopsForItsOwnTriggerAlone(t *testing.T) {
	f := newComposeFixture(t)
	trigger := addGlobalTrigger(t, f.s, "Nightly")
	if got := f.s.composeStopRefusal(trigger.ID); !strings.Contains(got, "the global trigger Nightly") {
		t.Errorf("the refusal reads %q", got)
	}
}
