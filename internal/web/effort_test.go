package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	ginsessions "github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
	coderclaude "github.com/marein/dev-cockpit/internal/coder/claude"
	codercopilot "github.com/marein/dev-cockpit/internal/coder/copilot"
	coderopencode "github.com/marein/dev-cockpit/internal/coder/opencode"
	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/ollama"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/recent"
	"github.com/marein/dev-cockpit/internal/settings"
	"github.com/marein/dev-cockpit/internal/tmux"
	"github.com/marein/dev-cockpit/internal/web/render"
)

type leveledCoder struct{}

func (leveledCoder) Available() []assistant.CoderInfo {
	return []assistant.CoderInfo{{ID: "claude", Label: "Claude", CheckEffort: leveledCheck}}
}

// leveledCheck takes low, high and max, and no level at all on a model named
// lean, the way opencode's big-pickle takes no variant.
func leveledCheck(model, level string) error {
	if model == "lean" {
		return fmt.Errorf("%s takes no effort level.", model)
	}
	_, err := assistant.CleanEffortIn(level, []string{"low", "high", "max"})
	return err
}

// The ring's menu posts the effort beside every model: stored when the coder
// takes the level, refused with the levels named otherwise, and the sentence
// names an effort behind its model.
func TestTheRingStoresTheEffortsBesideTheModels(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stateDir := t.TempDir()
	conversations, workspace, err := assistant.New(stateDir, leveledCoder{}, assistant.Cockpit{StateDir: stateDir})
	if err != nil {
		t.Fatalf("assistant: %v", err)
	}
	created, err := conversations.Create("claude")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	s := &Server{assistants: conversations, workspace: workspace}
	r := gin.New()
	r.POST("/assistants/:id", s.handleAssistantAction)
	post := func(form url.Values) (int, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/assistants/"+created.ID, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		r.ServeHTTP(rec, req)
		var answer map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &answer)
		return rec.Code, answer
	}
	code, answer := post(url.Values{"form": {"model"}, "model": {"opus"}, "effort": {"high"}, "check_effort": {"low"}})
	if code != http.StatusOK || answer["effort"] != "high" || answer["checkEffort"] != "low" || answer["message"] != "Chat and triggers on opus at high effort, checks on opus at low effort." {
		t.Fatalf("want the efforts stored and named, got %d %v", code, answer)
	}
	picks, _ := answer["models"].(map[string]any)
	if picks["chatEffort"] != "high" || picks["checkEffort"] != "low" {
		t.Fatalf("want the frame's reading to carry the efforts, got %v", picks)
	}
	code, answer = post(url.Values{"form": {"model"}, "trigger_effort": {"xhigh"}})
	if code != http.StatusBadRequest || answer["error"] != "Triggers: The effort is one of low, high, max." {
		t.Fatalf("want a level the coder does not take refused with its levels, got %d %v", code, answer)
	}
	stored, _ := conversations.Get(created.ID)
	if stored.TriggerEffort != "" || stored.Effort != "high" {
		t.Fatalf("a refused save moved a pick: %+v", stored.Summary)
	}
	code, answer = post(url.Values{"form": {"model"}, "check_model": {"lean"}})
	if code != http.StatusBadRequest || answer["error"] != "Checks: lean takes no effort level." {
		t.Fatalf("want a checks model that does not take the checks' own effort refused, got %d %v", code, answer)
	}
	code, answer = post(url.Values{"form": {"model"}, "check_model": {"lean"}, "check_effort": {""}})
	if code != http.StatusOK || answer["message"] != "Chat and triggers on opus at high effort, checks on lean." {
		t.Fatalf("want checks on a model of their own to run at its own level, got %d %v", code, answer)
	}
	code, answer = post(url.Values{"form": {"model"}, "check_effort": {"high"}})
	if code != http.StatusBadRequest || answer["error"] != "Checks: lean takes no effort level." {
		t.Fatalf("want the checks' pair refused by name, got %d %v", code, answer)
	}
	code, answer = post(url.Values{"form": {"model"}, "model": {"lean"}})
	if code != http.StatusBadRequest || answer["error"] != "Chat: lean takes no effort level." {
		t.Fatalf("want a chat model that does not take the chat's effort refused, got %d %v", code, answer)
	}
}

// The empty entry of an effort select follows the model select above it:
// while that is empty it names what the model's level gives, beside a model
// of its own it is the CLI's level, and the element gets both words.
func TestAnEffortSelectsEmptyEntryFollowsItsModel(t *testing.T) {
	follow := effortPick("check_effort", "", modelSameChatLabel, "", []string{"low", "high"}, true)
	own := effortPick("check_effort", "", modelSameChatLabel, "lean", []string{"low", "high"}, true)
	if follow.Options[0].Label != "Same as chat" || own.Options[0].Label != "Default (CLI)" {
		t.Fatalf("want Same as chat and Default (CLI), got %q and %q", follow.Options[0].Label, own.Options[0].Label)
	}
	if own.FollowLabel != "Same as chat" || own.OwnLabel != "Default (CLI)" {
		t.Fatalf("the element does not get both words: %+v", own)
	}
}

// A coder that takes no level shows no effort select, not one that offers
// only its empty entry.
func TestACoderThatTakesNoLevelShowsNoEffortSelect(t *testing.T) {
	pick := effortPick("effort", "", modelSameChatLabel, "", nil, false)
	if pick.Field != "" || len(pick.Options) != 0 {
		t.Fatalf("want no select, got %+v", pick)
	}
	var out strings.Builder
	if err := render.HTMLTemplate(func(p string) string { return p }, "test", "test", nil, nil).ExecuteTemplate(&out, "assistant_effort_pick.gohtml", map[string]any{"Pick": pick, "ID": "effort"}); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != "" {
		t.Fatalf("want nothing rendered, got %s", out.String())
	}
}

// The settings pages carry an effort beside every default model: the tab's
// three and the coder's start effort, a refused level storing nothing.
func TestTheSettingsPagesRoundTripTheEfforts(t *testing.T) {
	r, s := modelSettingsServer(t)
	page := getPage(t, r, "/settings/assistant/models")
	for _, field := range []string{`name="effort-chat-claude"`, `name="effort-check-claude"`, `name="effort-trigger-claude"`} {
		if !strings.Contains(page, field) {
			t.Fatalf("the Models tab has no %s", field)
		}
	}
	if rec := postForm(t, r, "/settings/assistant/models", url.Values{"effort-chat-claude": {"high"}, "effort-check-claude": {"low"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("save: %d", rec.Code)
	}
	if got := s.modelDefaults("claude"); got.ChatEffort != "high" || got.CheckEffort != "low" {
		t.Fatalf("want the tab's efforts stored, got %+v", got)
	}
	postForm(t, r, "/settings/assistant/models", url.Values{"effort-chat-claude": {"turbo"}, "chat-claude": {"opus"}})
	if got := s.modelDefaults("claude"); got.ChatEffort != "high" || got.Chat != "" {
		t.Fatalf("a refused level must store nothing, got %+v", got)
	}
	if page := getPage(t, r, "/settings/assistant/models"); !strings.Contains(page, `<option value="high" selected>high</option>`) {
		t.Fatal("the stored effort does not come back selected")
	}

	base := s.coderBase(s.coders[0])
	postForm(t, r, base+"/models", url.Values{"start": {"opus"}, "start_effort": {"max"}})
	if got := s.modelDefaults("claude"); got.Start != "opus" || got.StartEffort != "max" {
		t.Fatalf("want the start model and effort stored, got %+v", got)
	}
	postForm(t, r, base+"/models", url.Values{"start": {"haiku"}, "start_effort": {"turbo"}})
	if got := s.modelDefaults("claude"); got.Start != "opus" || got.StartEffort != "max" {
		t.Fatalf("a refused start effort must leave both as they were, got %+v", got)
	}
	if page := getPage(t, r, base+"/models"); !strings.Contains(page, `name="start_effort"`) || !strings.Contains(page, `<option value="max" selected>max</option>`) {
		t.Fatal("the coder's Models section does not show the stored start effort")
	}
}

// A level is refused before the session exists: one the coder does not take
// with its levels named, and any level on a terminal that takes none with the
// turns named. A level the coder takes, and no level, reach the start.
func TestCoderCreateChecksTheEffortBeforeTheSessionExists(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	gin.SetMode(gin.TestMode)
	root := t.TempDir()
	projects := project.NewRepository(root, recent.New(filepath.Join(t.TempDir(), "recent.json")))
	store := settings.New(filepath.Join(t.TempDir(), "settings.json"))
	claude := coderclaude.New(t.TempDir(), "", store, ollama.New(store, "http://127.0.0.1:1/catalog", ""))
	s := &Server{
		coders: []*coder.Manager{
			coder.NewManager(config.Config{}, tmux.New(), claude, projects),
			coder.NewManager(config.Config{}, tmux.New(), codercopilot.New(nil), projects),
		},
		projects: projects,
		settings: store,
	}
	form := url.Values{"name": {"probe"}, "project": {filepath.Join(root, "missing")}, "coder": {"claude"}, "effort": {"none"}}
	rec := createCoder(t, s, form)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "low, medium, high, xhigh, max") {
		t.Fatalf("want claude's levels named before anything starts, got %d: %s", rec.Code, rec.Body.String())
	}
	form.Set("effort", "high")
	if rec = createCoder(t, s, form); rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "effort") {
		t.Fatalf("a level claude takes must reach the session start, got %d: %s", rec.Code, rec.Body.String())
	}
	form.Set("coder", "copilot")
	for _, level := range []string{"high", "none"} {
		form.Set("effort", level)
		rec = createCoder(t, s, form)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "assistant turns only") {
			t.Fatalf("want copilot's terminal to refuse %s with the turns named, got %d: %s", level, rec.Code, rec.Body.String())
		}
	}
	form.Del("effort")
	if rec = createCoder(t, s, form); rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "effort") {
		t.Fatalf("a copilot start without a level must reach the session start, got %d: %s", rec.Code, rec.Body.String())
	}
}

type leveledStoreCoders struct{ store *settings.Store }

func (c leveledStoreCoders) Available() []assistant.CoderInfo {
	return []assistant.CoderInfo{{ID: "claude", Label: "Claude", Defaults: func() assistant.ModelDefaults {
		return assistant.ModelDefaultsFor(c.store, "claude")
	}, CheckEffort: leveledCheck}}
}

// The tab's efforts are copied onto a new assistant like its models, a
// trigger posted with an effort keeps its own, one the owner's coder does not
// take is refused, and the answer names what the reaction would run at
// without the flag.
func TestTheEffortsReachANewAssistantAndATriggerKeepsItsOwn(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stateDir := t.TempDir()
	store := settings.New(filepath.Join(stateDir, "settings.json"))
	conversations, _, err := assistant.New(stateDir, leveledStoreCoders{store: store}, assistant.Cockpit{StateDir: stateDir})
	if err != nil {
		t.Fatalf("assistant: %v", err)
	}
	s := &Server{assistants: conversations, settings: store, watcher: assistant.NewWatcher(conversations, assistant.NewJobs(assistant.NewStore(stateDir)), nil, nil)}
	store.Set(assistant.EffortDefaultKey("claude", assistant.ModelPurposeChat), "high")
	store.Set(assistant.EffortDefaultKey("claude", assistant.ModelPurposeTrigger), "low")
	made, err := conversations.Create("claude")
	if err != nil || made.Effort != "high" || made.TriggerEffort != "low" || made.CheckEffort != "" {
		t.Fatalf("want the tab's efforts copied onto the new assistant, got %+v %v", made.Summary, err)
	}
	post := func(form url.Values) (int, map[string]any) {
		t.Helper()
		form.Set("form", "new")
		form.Set("assistant", made.ID)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		req := httptest.NewRequest(http.MethodPost, "/assistants/triggers", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		c.Request = req
		s.handleAssistantTriggersAction(c)
		var answer map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &answer)
		return rec.Code, answer
	}
	code, own := post(url.Values{"event": {"job-done"}, "task": {"summarize"}, "effort": {"max"}})
	if code != http.StatusOK || own["effort"] != "max" || own["effortDefault"] != "low" {
		t.Fatalf("want the trigger's own effort with the default it replaced, got %d %v", code, own)
	}
	if trigger, ok := conversations.Events().Get(own["id"].(string)); !ok || trigger.Effort != "max" {
		t.Fatalf("want the trigger's own effort stored, got %+v", trigger)
	}
	if code, refused := post(url.Values{"event": {"job-done"}, "task": {"summarize"}, "effort": {"xhigh"}}); code == http.StatusOK || !strings.Contains(refused["error"].(string), "low, high, max") {
		t.Fatalf("want a level the owner's coder does not take refused, got %d %v", code, refused)
	}
}

// OpenCode's terminal takes no level: a start effort stored before reads as
// none, a posted one is refused with the turns named and stores nothing, and
// a save without one clears the stored level.
func TestATerminalWithoutLevelsHasNoStartEffort(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	gin.SetMode(gin.TestMode)
	stateDir := t.TempDir()
	store := settings.New(filepath.Join(stateDir, "settings.json"))
	projects := project.NewRepository(t.TempDir(), nil)
	s := &Server{settings: store, coders: []*coder.Manager{coder.NewManager(config.Config{}, tmux.New(), coderopencode.New("", store), projects)}}
	co := s.coders[0]
	r := gin.New()
	r.Use(ginsessions.Sessions("session", cookie.NewStore([]byte("test-key"))))
	r.POST(s.coderBase(co)+"/models", s.handleCoderModelsSave(co))
	key := assistant.EffortDefaultKey("opencode", assistant.ModelPurposeStart)
	store.Set(key, "high")
	if got := s.modelDefaults("opencode"); got.StartEffort != "" {
		t.Fatalf("a stored start effort must read as none, got %+v", got)
	}
	if rec := postForm(t, r, s.coderBase(co)+"/models", url.Values{"start": {"opencode/beam-free"}, "start_effort": {"high"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("save: %d", rec.Code)
	}
	if got := s.modelDefaults("opencode"); got.Start != "" {
		t.Fatalf("a refused start effort stored the start model: %+v", got)
	}
	if err := coder.CheckStartEffortFor(co.Coder(), "opencode/beam-free", "high"); err == nil || !strings.Contains(err.Error(), "assistant turns only") {
		t.Fatalf("want the refusal to name the turns, got %v", err)
	}
	postForm(t, r, s.coderBase(co)+"/models", url.Values{"start": {"opencode/beam-free"}})
	if got := s.modelDefaults("opencode"); got.Start != "opencode/beam-free" || store.Get(key) != "" {
		t.Fatalf("want the start model stored and the old level cleared, got %+v and %q", got, store.Get(key))
	}
}
