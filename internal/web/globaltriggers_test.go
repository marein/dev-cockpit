package web

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	ginsessions "github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/docker"
	"github.com/marein/dev-cockpit/internal/localapi"
	"github.com/marein/dev-cockpit/internal/notify"
	"github.com/marein/dev-cockpit/internal/pluginhost"
	"github.com/marein/dev-cockpit/internal/recent"
	"github.com/marein/dev-cockpit/internal/statefile"
	"github.com/marein/dev-cockpit/internal/trust"
)

type triggerServer struct {
	s *Server
	r *gin.Engine
}

func globalTriggerServer(t *testing.T) triggerServer {
	t.Helper()
	r, s, _ := assistantEntryServer(t, assistantA, assistantB)
	_, workspace, err := assistant.New(s.cfg.StateDir, oneCoder{}, assistant.Cockpit{StateDir: s.cfg.StateDir})
	if err != nil {
		t.Fatalf("assistant: %v", err)
	}
	s.workspace = workspace
	serves, err := pluginhost.ConfigureServe(nil, "", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("ConfigureServe() = %v", err)
	}
	withShell(t, r, s, serves)
	s.approvals = s.newApprovals(s.cfg.StateDir)
	s.docker = docker.NewService(s.cfg.StateDir, func() string { return "" })
	s.triggerRecent = recent.New(filepath.Join(s.cfg.StateDir, "recent-triggers.json"))
	s.searchDrafts = newSearchDrafts(s.cfg.StateDir)
	s.trust = trust.New(s.cfg.StateDir)
	r.Use(func(c *gin.Context) { ginsessions.Default(c).Set(sessionUserKey, "admin") })
	r.GET("/assistants/triggers", s.handleAssistantTriggers)
	r.POST("/assistants/triggers", s.handleAssistantTriggersAction)
	r.GET("/assistants/triggers/:id/condition", s.handleTriggerCondition)
	r.GET("/triggers", s.handleGlobalTriggers)
	r.POST("/triggers", s.handleAssistantTriggersAction)
	r.POST("/triggers/order", s.handleGlobalTriggerOrder)
	r.GET("/triggers/:id", s.handleGlobalTrigger)
	r.GET("/triggers/:id/media/*path", s.handleGlobalTriggerMedia)
	r.GET("/ctx/:area", s.handleCtx)
	return triggerServer{s, r}
}

// page is what a browser gets under a path.
func (ts triggerServer) page(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Accept", "text/html")
	rec := httptest.NewRecorder()
	ts.r.ServeHTTP(rec, req)
	return rec
}

// global makes a global trigger as the user and answers its id.
func (ts triggerServer) global(t *testing.T, name string, more url.Values) string {
	t.Helper()
	code, made := ts.call(t, "browser", globalForm(name, more), "/triggers")
	if code != http.StatusOK {
		t.Fatalf("the trigger answered %d %v", code, made)
	}
	return made["id"].(string)
}

// keep writes the history of a global trigger and answers its workspace.
func (ts triggerServer) keep(t *testing.T, id string, entries ...assistant.Message) string {
	t.Helper()
	workspace := ts.s.workspace.TriggerDir(id)
	statefile.Save(filepath.Join(filepath.Dir(workspace), "history.json"), 0o600, entries)
	return workspace
}

func keptAnswer(id, text string) assistant.Message {
	return assistant.Message{
		ID: id, Role: assistant.RoleAssistant, Auto: true, State: assistant.StateComplete, Content: text,
		CreatedAt: time.Now(), Origin: &assistant.Note{Source: assistant.NoteEvent, Headline: "shared", Event: "Job done: a"},
	}
}

// call is one request, over the socket where as is set and from a browser
// with "browser". The path is the assistants' triggers unless target names one.
func (ts triggerServer) call(t *testing.T, as string, form url.Values, target string) (int, map[string]any) {
	t.Helper()
	if !strings.HasPrefix(target, "/") {
		target = "/assistants/triggers" + target
	}
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if form != nil {
		req = httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Accept", "application/json")
	if as != "browser" {
		req.Header.Set(localapi.AssistantHeader, as)
		req = req.WithContext(context.WithValue(req.Context(), localCallKey, true))
	}
	rec := httptest.NewRecorder()
	ts.r.ServeHTTP(rec, req)
	answer := map[string]any{}
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	return rec.Code, answer
}

func (ts triggerServer) ids(t *testing.T, as, query string) string {
	t.Helper()
	_, answer := ts.call(t, as, nil, query)
	var out []string
	for _, row := range answer["triggers"].([]any) {
		out = append(out, row.(map[string]any)["name"].(string))
	}
	return strings.Join(out, " ")
}

func newForm(name string, more url.Values) url.Values {
	form := url.Values{"form": {"new"}, "event": {"job-done"}, "task": {"x"}, "name": {name}}
	for key, value := range more {
		form[key] = value
	}
	return form
}

// globalForm is newForm with the two picks the form of a global trigger always
// posts.
func globalForm(name string, more url.Values) url.Values {
	form := newForm(name, url.Values{"coder": {"claude"}, "model": {assistant.ModelCLI}})
	for key, value := range more {
		form[key] = value
	}
	return form
}

func TestEveryAssistantHandlesTheGlobalTriggersAndItsOwnStayItsOwn(t *testing.T) {
	ts := globalTriggerServer(t)
	_, own := ts.call(t, assistantA, newForm("own", nil), "")
	code, made := ts.call(t, assistantA, newForm("shared", url.Values{"coder": {"claude"}}), "/triggers")
	if code != http.StatusOK || made["coder"] != "claude" || made["summary"] != "shared" {
		t.Fatalf("trigger-new --global answered %d %v", code, made)
	}
	for query, want := range map[string]string{"": "own", "/triggers": "shared", "?assistant=all": "own"} {
		if got := ts.ids(t, assistantA, query); got != want {
			t.Errorf("%q of its maker holds %q, want %q", query, got, want)
		}
	}
	if got := ts.ids(t, assistantB, "/triggers"); got != "shared" {
		t.Errorf("another assistant lists %q", got)
	}
	if got := ts.ids(t, assistantB, ""); got != "" {
		t.Errorf("another assistant's own list holds %q", got)
	}

	edit := func(as string, id any) int {
		code, _ := ts.call(t, as, url.Values{"form": {"edit"}, "id": {id.(string)}, "task": {"y"}}, "")
		return code
	}
	remove := func(as string, id any) int {
		code, _ := ts.call(t, as, url.Values{"form": {"remove"}, "id": {id.(string)}}, "")
		return code
	}
	pause := func(as string, id any) int {
		code, _ := ts.call(t, as, url.Values{"form": {"pause"}, "id": {id.(string)}}, "")
		return code
	}
	if pause(assistantB, own["id"]) != http.StatusBadRequest || pause("nobody-at-all", made["id"]) != http.StatusBadRequest || pause(assistantB, made["id"]) != http.StatusOK {
		t.Error("a pause does not follow the rights of an edit")
	}
	if edit(assistantB, own["id"]) != http.StatusBadRequest || remove(assistantB, own["id"]) != http.StatusBadRequest {
		t.Error("an assistant reached another one's trigger")
	}
	if edit("nobody-at-all", made["id"]) != http.StatusBadRequest || remove("nobody-at-all", made["id"]) != http.StatusBadRequest {
		t.Error("a caller that is no assistant reached a global trigger")
	}
	if code, _ := ts.call(t, "nobody-at-all", newForm("stray", nil), "/triggers"); code != http.StatusBadRequest {
		t.Error("a caller that is no assistant made a global trigger")
	}
	if edit(assistantB, made["id"]) != http.StatusOK || remove(assistantB, made["id"]) != http.StatusOK {
		t.Error("an assistant did not reach a global trigger")
	}
	if code, _ := ts.call(t, "browser", globalForm("mine", nil), "/triggers"); code != http.StatusOK || ts.ids(t, "browser", "/triggers") != "mine" {
		t.Error("the user could not make a global trigger")
	}
	if code, answer := ts.call(t, assistantA, newForm("x", url.Values{"coder": {"claude"}}), ""); code != http.StatusBadRequest {
		t.Errorf("a coder on an assistant's trigger answered %v", answer)
	}
}

func TestTheNewsOfAGlobalTriggerLeadsToItsAnswer(t *testing.T) {
	ts := globalTriggerServer(t)
	_, made := ts.call(t, assistantA, newForm("shared", nil), "/triggers")
	id := made["id"].(string)
	long := strings.Repeat(" and more of it", 20)
	broke := keptAnswer("newer", "half <script>alert(1)</script>"+long)
	broke.State, broke.Error = assistant.StateFailed, "It broke off."
	ts.keep(t, id, keptAnswer("older", "the **first** answer"+long), broke)
	ts.s.notifier.AddResolved(notify.TriggerTarget(id), notify.TargetInfo{Title: "Global trigger fired."})

	get := func(id string) (int, string) {
		rec := httptest.NewRecorder()
		ts.r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, GlobalTriggerURL(id, ""), nil))
		return rec.Code, rec.Body.String()
	}
	code, page := get(id)
	if code != http.StatusOK {
		t.Fatalf("the page answered %d", code)
	}
	newer, older := strings.Index(page, `id="message-newer"`), strings.Index(page, `id="message-older"`)
	if newer < 0 || older < newer || !strings.Contains(page, "Job done: a") || !strings.Contains(page, "<strong>first</strong>") || !strings.Contains(page, "It broke off.") {
		t.Errorf("the page shows the answers at %d and %d", newer, older)
	}
	if strings.Contains(page, "<script>alert(1)") || strings.Contains(page, "/audio") {
		t.Error("the page carries markup of an answer or a speaker that leads nowhere")
	}
	if strings.Contains(page, `id="note-newer"`) || !strings.Contains(page, `id="note-older"`) {
		t.Error("the newest answer does not stand open over folded ones")
	}
	if n := ts.s.notifier.UnreadCount(); n != 1 {
		t.Errorf("%d news are unread after the page was rendered, reading is the browser's", n)
	}

	_, own := ts.call(t, assistantA, newForm("own", nil), "")
	for _, other := range []string{own["id"].(string), "global", assistantA, "..%2f.."} {
		if code, _ := get(other); code != http.StatusNotFound {
			t.Errorf("the page of %q answered %d", other, code)
		}
	}
	if !neverForGuest(GlobalTriggersPath) || !neverForGuest(GlobalTriggersPath+"/:id") {
		t.Error("a guest may reach a global trigger")
	}
}

func TestTheCommandAnswersWhatAGlobalTriggerWasStoredWith(t *testing.T) {
	ts := globalTriggerServer(t)
	if _, err := ts.s.assistants.SetModels(assistantA, assistant.ModelChoice{Trigger: "haiku", TriggerSet: true}); err != nil {
		t.Fatal(err)
	}
	for as, want := range map[string]string{assistantA: "haiku", assistantB: assistant.ModelCLI} {
		if _, made := ts.call(t, as, newForm("shared", nil), "/triggers"); made["coder"] != "claude" || made["model"] != want {
			t.Errorf("%s stored %v, want claude and %s", as, made, want)
		}
	}
	code, made := ts.call(t, "browser", newForm("shared", nil), "/triggers")
	if code != http.StatusBadRequest || !strings.Contains(made["error"].(string), "needs a coder") {
		t.Errorf("a form without a coder answered %d %v", code, made)
	}
	if got := ts.s.assistantLabel(ts.global(t, "asks", nil)); got != "asks" {
		t.Errorf("a question of its reaction names %q", got)
	}
}

func TestTheCommandsNameTheFolderOfAGlobalTrigger(t *testing.T) {
	ts := globalTriggerServer(t)
	_, made := ts.call(t, assistantA, newForm("shared", nil), "/triggers")
	id := made["id"].(string)
	folder := filepath.Join(ts.s.workspace.TriggerDir(id), "trigger-files")
	exists := func(when string, got any) {
		t.Helper()
		if info, err := os.Stat(folder); err != nil || !info.IsDir() || got != folder {
			t.Errorf("%s names %v, want %s, %v", when, got, folder, err)
		}
	}
	exists("trigger-new", made["files"])
	forget := func() {
		if err := os.RemoveAll(filepath.Dir(filepath.Dir(folder))); err != nil {
			t.Fatal(err)
		}
	}
	forget()
	_, shown := ts.call(t, assistantA, nil, "/triggers/"+id)
	exists("trigger-show", shown["files"])
	forget()
	_, list := ts.call(t, assistantA, nil, "/triggers")
	pattern, _ := list["files"].(string)
	exists("trigger-list", strings.Replace(pattern, "<id>", id, 1))

	if _, own := ts.call(t, assistantA, newForm("own", nil), ""); own["id"] == nil || own["files"] != "" {
		t.Errorf("a trigger of an assistant answers %v", own)
	}
	if _, own := ts.call(t, assistantA, nil, ""); own["files"] != "" {
		t.Errorf("the list of an assistant names %v", own["files"])
	}
}

func TestTheFormOfAGlobalTriggerStartsOnWhatIsStored(t *testing.T) {
	ts := globalTriggerServer(t)
	form := func(id string) string { return ts.page(t, triggerFormURL(GlobalTriggersPath, id)).Body.String() }
	for _, want := range []string{`<option value="claude" selected>Claude</option>`, `<option value="cli" selected>Default (CLI)</option>`, `aria-label="Model name" required hidden disabled`} {
		if !strings.Contains(form(""), want) {
			t.Errorf("the form of a new one lacks %s", want)
		}
	}
	id := ts.global(t, "picked", url.Values{"model": {"own-model"}})
	if page := form(id); !strings.Contains(page, `<option value="own-model" selected>`) || strings.Contains(page, `value="cli" selected`) {
		t.Error("the form of a change does not stand on the stored model")
	}
	if own := ts.page(t, assistantTriggersPath+"?form=new&assistant="+assistantA).Body.String(); strings.Contains(own, `value="cli"`) || !strings.Contains(own, "Assistant default (CLI)") || strings.Contains(own, "data-trigger-runs-on") {
		t.Error("the form of an assistant's trigger moved")
	}
}

func TestAPullOfATriggersPageBringsWhatCameSince(t *testing.T) {
	ts := globalTriggerServer(t)
	id := ts.global(t, "shared", nil)
	ts.keep(t, id, keptAnswer("one", "first"), keptAnswer("two", "second"), keptAnswer("three", "third"))
	ts.s.notifier.AddResolved(notify.TriggerTarget(id), notify.TargetInfo{Title: "Global trigger fired."})
	for after, want := range map[string]string{"two": "three", "three": "", "": "three two one", "gone": "three two one"} {
		rec := ts.page(t, GlobalTriggerURL(id, "")+"?after="+after)
		var got []string
		for _, entry := range regexp.MustCompile(`id="message-(\w+)"`).FindAllStringSubmatch(rec.Body.String(), -1) {
			got = append(got, entry[1])
		}
		if strings.Join(got, " ") != want || !strings.Contains(rec.Body.String(), `data-trigger-log="three two one"`) || strings.Contains(rec.Body.String(), "<body") {
			t.Errorf("a pull after %q brought %v", after, got)
		}
	}
	if n := ts.s.notifier.UnreadCount(); n != 1 {
		t.Errorf("a pull left %d news unread", n)
	}
	if got := ts.s.triggerTargets([]string{assistantA, notify.TriggerTarget(id), notify.TriggerTarget("gone")}); len(got) != 1 || !ts.s.anyTriggerNews() {
		t.Errorf("the news of the global triggers are %v", got)
	}
}

func TestTheListOfTheGlobalTriggersSaysWhereEachStands(t *testing.T) {
	ts := globalTriggerServer(t)
	if empty := ts.page(t, "/triggers").Body.String(); !strings.Contains(empty, "data-global-triggers-empty") || !strings.Contains(empty, `href="/triggers?form=new"`) {
		t.Error("the empty page does not offer the first one")
	}
	id := ts.global(t, "Nightly <b>", url.Values{"event": {"cron"}, "spec": {"0 9 * * *"}, "timezone": {"Europe/Berlin"}})
	_, own := ts.call(t, assistantA, newForm("own", nil), "")
	broke := keptAnswer("two", "half")
	broke.State, broke.Error = assistant.StateFailed, "It broke off."
	note := assistant.Message{ID: "note", Role: assistant.RoleCockpit, Content: "a note", Note: &assistant.Note{Source: assistant.NoteCompose, Headline: "x"}}
	ts.keep(t, id, keptAnswer("one", "first"), broke, note)
	ts.s.notifier.AddResolved(notify.TriggerTarget(id), notify.TargetInfo{Title: "Global trigger fired."})
	for _, path := range []string{GlobalTriggerURL(id, ""), "/ctx/triggers?path=/projects"} {
		page := ts.page(t, path).Body.String()
		for _, want := range []string{"Nightly &lt;b&gt;", "Next 20", "It broke off.", "dc-term-icon steered news", GlobalTriggerURL(id, "")} {
			if !strings.Contains(page, want) {
				t.Errorf("%s does not say %q", path, want)
			}
		}
		if strings.Contains(page, own["id"].(string)) || strings.Contains(page, "data-trigger-state") {
			t.Errorf("%s shows an assistant's trigger or one that is over", path)
		}
		if strings.Contains(page, "0 9 * * *") != (path == GlobalTriggerURL(id, "")) {
			t.Errorf("%s names the schedule in the wrong place", path)
		}
	}
	ts.global(t, "Jobs", nil)
	if column := ts.page(t, "/ctx/triggers").Body.String(); !strings.Contains(column, "Job done · any job") {
		t.Error("the row of another event lost its line")
	}
	if own := ts.page(t, "/assistants/triggers?assistant="+assistantA).Body.String(); strings.Contains(own, id) || !strings.Contains(own, "data-assistant-trigger-edit") {
		t.Error("an assistant's own list changed")
	}
}

func TestATriggerThatIsOverAnnouncesNoNextRun(t *testing.T) {
	ts := globalTriggerServer(t)
	cron := url.Values{"event": {"cron"}, "spec": {"0 9 * * *"}, "timezone": {"Europe/Berlin"}, "until": {"1s"}}
	id := ts.global(t, "shared", cron)
	_, own := ts.call(t, assistantA, newForm("own", cron), "")
	pages := []string{"/ctx/triggers", GlobalTriggerURL(id, ""), "/assistants/triggers?assistant=" + assistantA}
	next := regexp.MustCompile(`(?i)next (<span[^>]*>)?20\d\d-`)
	for _, path := range pages {
		if !next.MatchString(ts.page(t, path).Body.String()) {
			t.Errorf("%s names no next run of a standing schedule", path)
		}
	}
	time.Sleep(1100 * time.Millisecond)
	ts.s.assistants.Events().Tick()
	for _, one := range []string{id, own["id"].(string)} {
		if trigger, _ := ts.s.assistants.Events().Get(one); trigger.Open() || trigger.NextAt.IsZero() {
			t.Fatalf("the trigger stands as %q with the tick %v", trigger.State, trigger.NextAt)
		}
	}
	for _, path := range pages {
		if got := next.FindString(ts.page(t, path).Body.String()); got != "" {
			t.Errorf("%s says %q of an expired one", path, got)
		}
	}
	_, listed := ts.call(t, assistantA, nil, "/triggers?all=1")
	if row := listed["triggers"].([]any)[0].(map[string]any); row["nextAt"] != "" {
		t.Errorf("trigger-list gets the next run %v of an expired one", row["nextAt"])
	}

	tick := time.Date(2026, 9, 21, 9, 0, 0, 0, time.UTC)
	once := assistant.Trigger{State: assistant.TriggerStanding, Source: assistant.EventCron, Once: true, Timezone: "Etc/UTC", NextAt: tick}
	if got := triggerNextText(once); got != "2026-09-21 09:00 Etc/UTC" {
		t.Errorf("a one shot that waits reads %q", got)
	}
	once.Pending = []assistant.CockpitEvent{{ID: "cron"}}
	if got := triggerNextText(once); got != "" {
		t.Errorf("a one shot that holds its event reads %q", got)
	}
}

func TestTheFilesOfATriggerStayItsOwnAndRunNoScript(t *testing.T) {
	ts := globalTriggerServer(t)
	id, other := ts.global(t, "shared", nil), ts.global(t, "other", nil)
	home := ts.keep(t, id, keptAnswer("one", "[page](trigger-files/a.html) ![](trigger-files/a.svg) [out](trigger-files/out) [up](../history.json) [plan](trigger-files/plan.md) trigger-files/plan.md [was](trigger-files/was.md) [before](assistant-files/was.md) [old](assistant-files/old.md) assistant-files/old.md"))
	ts.keep(t, other)
	writeFiles(t, home, "assistant-files/old.md")
	for name, text := range map[string]string{"trigger-files/a.html": "<script>1</script>", "trigger-files/a.svg": "<svg/>", "trigger-files/plan.md": "plan", "trigger-files/index.html": "home", "CLAUDE.md": "x", "cockpit": "x"} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(filepath.Dir(home), "history.json"), filepath.Join(home, "trigger-files", "out")); err != nil {
		t.Fatal(err)
	}
	media := GlobalTriggerURL(id, "") + "/media/"
	page := ts.page(t, GlobalTriggerURL(id, "")).Body.String()
	if !strings.Contains(page, media+"trigger-files/a.html") || !strings.Contains(page, media+"trigger-files/a.svg") || strings.Contains(page, media+"trigger-files/out") || strings.Contains(page, media+"..") {
		t.Error("the answer links other files than its trigger's")
	}
	if strings.Count(page, media+"trigger-files/plan.md") != 2 || strings.Contains(page, "data-chat-file-open") {
		t.Error("the answer leads into a Files tab, a trigger has none")
	}
	for _, name := range []string{"trigger-files/was.md", "assistant-files/was.md"} {
		if want := `<a href="` + media + name + `" data-chat-file-gone="` + name + `">`; !strings.Contains(page, want) {
			t.Errorf("a missing file is not known, want %s", want)
		}
	}
	if strings.Count(page, media+"assistant-files/old.md") != 2 || ts.page(t, media+"assistant-files/old.md").Code != http.StatusOK {
		t.Error("a file in the folder of before is not linked any more")
	}
	for _, name := range []string{"trigger-files/a.html", "trigger-files/a.svg", "trigger-files/index.html"} {
		rec := ts.page(t, media+name)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Security-Policy") != "sandbox" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s answered %d %v", name, rec.Code, rec.Header())
		}
	}
	for _, path := range []string{
		media + "trigger-files/out", media + "../history.json", media + "..%2fhistory.json", media + "%2e%2e/history.json", media + "CLAUDE.md", media + "cockpit", media, media + "trigger-files",
		GlobalTriggerURL(other, "") + "/media/trigger-files/a.html", GlobalTriggerURL(assistantA, "") + "/media/trigger-files/a.html", GlobalTriggerURL("global", "") + "/media/trigger-files/a.html",
	} {
		if rec := ts.page(t, path); rec.Code == http.StatusOK {
			t.Errorf("%s answered %q", path, rec.Body.String())
		}
	}
	if !neverForGuest(GlobalTriggersPath + "/:id/media/*path") {
		t.Error("a guest may read a file of a global trigger")
	}
}

func TestAnAnswerOfATriggerLinksItsFilesWithSpaces(t *testing.T) {
	ts := globalTriggerServer(t)
	id, other := ts.global(t, "spaced", nil), ts.global(t, "other", nil)
	home, foreign := ts.keep(t, id, keptAnswer("one", "[it](trigger-files/my plan.md) ![pic](trigger-files/a b.svg) [coded](trigger-files/my%20plan.md) [gone](trigger-files/not there.md) [theirs](trigger-files/their plan.md)")), ts.keep(t, other)
	writeFiles(t, home, "trigger-files/my plan.md", "trigger-files/a b.svg")
	writeFiles(t, foreign, "trigger-files/their plan.md")
	media := GlobalTriggerURL(id, "") + "/media/trigger-files/"
	page := ts.page(t, GlobalTriggerURL(id, "")).Body.String()
	for _, want := range []string{`<a href="` + media + `my%20plan.md" download>it</a>`, `<a href="` + media + `my%20plan.md" download>coded</a>`, `<img src="` + media + `a%20b.svg"`, "[gone](trigger-files/not there.md)", "[theirs](trigger-files/their plan.md)"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	if rec := ts.page(t, media+"my%20plan.md"); rec.Code != http.StatusOK {
		t.Errorf("the file answered %d", rec.Code)
	}
	trigger, _ := ts.s.assistants.Events().Global(id)
	if got := ts.s.globalTriggerRow(trigger).Answer; !strings.HasPrefix(got, "it pic coded [gone]") {
		t.Errorf("the row of the list reads %q", got)
	}
}

func TestTheFormOfAGlobalTriggerKeepsWhatARefusedPagePosted(t *testing.T) {
	ts := globalTriggerServer(t)
	send := func(path string, form url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		ts.r.ServeHTTP(rec, req)
		return rec
	}
	form := globalForm("Kept", url.Values{"event": {"cron"}, "spec": {"not a schedule"}, "timezone": {"Europe/Berlin"}, "task": {"the <task>"}, "once": {"", "on"}, "model": {"haiku"}, "until": {"3"}, "untilUnit": {"h"}})
	rec := send(GlobalTriggersPath, form)
	page := rec.Body.String()
	for _, want := range []string{"alert-danger", `value="Kept"`, `value="not a schedule"`, "the &lt;task&gt;</textarea>", `value="cron" selected`, `name="once" checked`, `value="haiku" selected`, `value="3"`, `value="h" selected`, `action="/triggers"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the refused form lost %q", want)
		}
	}
	if rec.Code != http.StatusBadRequest {
		t.Errorf("the refusal answered %d", rec.Code)
	}
	form.Set("spec", "0 9 * * *")
	if rec = send(GlobalTriggersPath, form); rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), GlobalTriggersPath+"/") {
		t.Errorf("the form answered %d %q", rec.Code, rec.Header().Get("Location"))
	}
	id := strings.TrimPrefix(rec.Header().Get("Location"), GlobalTriggersPath+"/")
	if rec = send(GlobalTriggersPath, url.Values{"form": {"edit"}, "id": {id}, "name": {strings.Repeat("n", 60)}, "task": {"moved"}, "untilUnit": {"never"}}); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "moved</textarea>") || !strings.Contains(rec.Body.String(), `name="id" value="`+id+`"`) {
		t.Errorf("the refused change answered %d", rec.Code)
	}
	if edit := ts.page(t, triggerFormURL(GlobalTriggersPath, id)+"&modal=1").Body.String(); !strings.Contains(edit, `action="/triggers?modal=1"`) || strings.Contains(edit, `name="assistant"`) || !strings.Contains(edit, "any job.") {
		t.Error("the form of a global trigger names an assistant")
	}
	if own := send(assistantTriggersPath, newForm("own", url.Values{"assistant": {assistantA}, "event": {"cron"}, "spec": {"nothing"}})); own.Code != http.StatusBadRequest || !strings.Contains(own.Body.String(), `value="nothing"`) || !strings.Contains(own.Body.String(), `name="assistant" value="`+assistantA+`"`) {
		t.Errorf("a refused form of an assistant answered %d", own.Code)
	}
}

func TestTheEventsOfTheTriggerFormSayWhoseEndsFireIt(t *testing.T) {
	ts := globalTriggerServer(t)
	const run = "a compose command of an assistant or a global trigger "
	global := map[string]string{
		"job-done":         "a job closed done",
		"job-blocked":      "a job closed blocked",
		"job-expired":      "a job ran out of checks or time",
		"job-closed":       "a job ended, done, blocked or expired",
		"compose-done":     run + "went through",
		"compose-failed":   run + "ran and failed, timed out or was cancelled, or could not start once the user approved it",
		"compose-declined": run + "never ran: the user denied it, left it unanswered, or a restart took the question",
		"compose-ended":    run + "ended, done, failed or declined",
	}
	form := ts.page(t, triggerFormURL(GlobalTriggersPath, "")).Body.String()
	own := ts.page(t, assistantTriggersPath+"?form=new&assistant="+assistantA).Body.String()
	for _, k := range assistant.EventOptions {
		option := `<option value="` + k.Name() + `"`
		help := html.EscapeString(k.Help)
		if !regexp.MustCompile(option + `[^>]* title="` + regexp.QuoteMeta(help) + `">`).MatchString(own) {
			t.Errorf("the form of an assistant's trigger does not say %q for %s", k.Help, k.Name())
		}
		if want, ok := global[k.Name()]; ok {
			help = want
		}
		if !regexp.MustCompile(option + `[^>]* title="` + regexp.QuoteMeta(help) + `">`).MatchString(form) {
			t.Errorf("the form of a global trigger does not say %q for %s", help, k.Name())
		}
	}
	for _, yours := range []string{"job of yours", "command you started"} {
		if strings.Contains(form, yours) || !strings.Contains(own, yours) {
			t.Errorf("%q stands in the wrong form", yours)
		}
	}
}

func TestTheTriggersAreAnAreaOfTheirOwn(t *testing.T) {
	ts := globalTriggerServer(t)
	first, second := ts.global(t, "first", nil), ts.global(t, "second", nil)
	entry := func() string {
		rec := ts.page(t, "/triggers")
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("the entry answered %d %v", rec.Code, rec.Header())
		}
		return rec.Header().Get("Location")
	}
	if got := entry(); got != GlobalTriggerURL(second, "") {
		t.Errorf("with none looked at yet the entry leads to %s", got)
	}
	page := ts.page(t, GlobalTriggerURL(first, "")).Body.String()
	if got := entry(); got != GlobalTriggerURL(first, "") {
		t.Errorf("the entry leads to %s, not to the one looked at last", got)
	}
	ts.page(t, GlobalTriggerURL(second, "")+"?after=")
	if got := entry(); got != GlobalTriggerURL(first, "") {
		t.Errorf("a pull moved the entry to %s", got)
	}

	rail := between(t, page, `<nav class="dc-rail `, "</nav>")
	at := strings.Index(rail, `<a class="dc-rail-btn active" href="/triggers" title="Global triggers">`)
	if at < strings.Index(rail, `href="/assistants"`) || at > strings.Index(rail, "<dc-plugin-region") || strings.Count(rail, " active\"") != 1 {
		t.Errorf("the rail holds Triggers at %d", at)
	}
	bar := between(t, page, `<nav class="dc-tabbar `, "</nav>")
	if strings.Contains(bar, "Triggers") || !strings.Contains(bar, `dc-tabbar-btn active" data-ctx-area="cockpit"`) {
		t.Error("the tab bar names the triggers or does not mark Cockpit")
	}
	if strings.Contains(page, "data-assistant-instance") || strings.Count(page, `align-items-start active"`) != 1 {
		t.Error("the page stands beside another list than the triggers with its own row marked")
	}
	sheet := ts.page(t, "/ctx/cockpit?path="+GlobalTriggerURL(first, "")).Body.String()
	at = strings.Index(sheet, `data-cockpit-section="triggers"`)
	if at < strings.Index(sheet, `data-cockpit-section="actions"`) || at > strings.Index(sheet, "<dc-plugin-region") || !strings.Contains(sheet, `list-group-item-action active" data-ctx-area="triggers"`) {
		t.Errorf("the Cockpit sheet holds Triggers at %d", at)
	}
	if list := ts.page(t, "/ctx/assistants?path=/projects").Body.String(); strings.Contains(list, "ti-bolt") {
		t.Error("the assistants' list still carries the bolt")
	}

	ts.s.notifier.AddResolved(notify.TriggerTarget(first), notify.TargetInfo{Title: "Global trigger fired."})
	page = ts.page(t, "/ctx/cockpit?path=/projects").Body.String() + ts.page(t, GlobalTriggerURL(second, "")).Body.String()
	for area, hidden := range map[string]bool{"trigger": false, "assistant": true} {
		dots := regexp.MustCompile(`<span class="([^"]*)" data-notify-any="`+area+`"`).FindAllStringSubmatch(page, -1)
		if len(dots) != 2 {
			t.Fatalf("%d dots of the %ss", len(dots), area)
		}
		for _, dot := range dots {
			if strings.Contains(dot[1], "d-none") != hidden {
				t.Errorf("a dot of the %ss reads %q", area, dot[1])
			}
		}
	}

	_, own := ts.call(t, assistantA, newForm("own", nil), "")
	for _, wrong := range []string{triggerFormURL(assistantTriggersPath, first), triggerFormURL(GlobalTriggersPath, own["id"].(string))} {
		if rec := ts.page(t, wrong); rec.Code != http.StatusNotFound {
			t.Errorf("%s answered %d", wrong, rec.Code)
		}
	}
}

func TestTheEmptyAreaOffersExamplesThatFillInTheForm(t *testing.T) {
	ts := globalTriggerServer(t)
	link := regexp.MustCompile(`href="(/triggers\?form=new&amp;example=[a-z]+)"`)
	page := ts.page(t, GlobalTriggersPath).Body.String()
	work := page[strings.Index(page, "data-triggers-none"):]
	links := link.FindAllStringSubmatch(work, -1)
	if len(links) != 3 || strings.Contains(work, "belongs to no assistant") {
		t.Fatalf("the empty area offers %v", links)
	}
	if sheet := ts.page(t, "/ctx/triggers?path=/projects").Body.String(); len(link.FindAllString(sheet, -1)) != 3 {
		t.Error("the phone's sheet does not offer them")
	}
	for i, want := range []struct{ name, spec, task, more string }{
		{"Morning summary", "0 8 * * *", `git log --all --since="24 hours ago"`, ""},
		{"Evening shutdown", "0 20 * * *", "never one that removes volumes", ""},
		{"Weekly review", "0 16 * * 5", "since Monday 00:00, `git log --all --since=\"<that date> 00:00\"`",
			"If `cost-show --range week` has costs, end with the total of this week, then the five projects and the five assistants that cost most this week, each with its amount. If it has none, leave costs out."},
	} {
		at := html.UnescapeString(links[i][1])
		for _, modal := range []string{"", "&modal=1"} {
			form := html.UnescapeString(ts.page(t, at+modal).Body.String())
			for _, part := range []string{`name="name" id="assistant-trigger-name" value="` + want.name + `"`, `<option value="cron" selected`, `value="` + want.spec + `"`, want.task, want.more, "Add global trigger"} {
				if !strings.Contains(form, part) {
					t.Errorf("the form of %s%s misses %s", at, modal, part)
				}
			}
		}
	}
	if len(ts.s.assistants.Events().ListGlobal()) != 0 {
		t.Error("a look at a form made a trigger")
	}
	for _, blank := range []string{triggerFormURL(GlobalTriggersPath, ""), triggerFormURL(GlobalTriggersPath, "") + "&example=../x", assistantTriggersPath + "?form=new&assistant=" + assistantA + "&example=morning"} {
		if form := ts.page(t, blank).Body.String(); !strings.Contains(form, `id="assistant-trigger-name" value=""`) || !strings.Contains(form, `data-trigger-task></textarea>`) {
			t.Errorf("%s does not open an empty form", blank)
		}
	}
	ts.global(t, "first", nil)
	if list := ts.page(t, "/ctx/triggers?path=/projects").Body.String(); link.MatchString(list) {
		t.Error("the examples stay beside a trigger")
	}
}

func TestOnlyTheRailCallsThemTriggersAlone(t *testing.T) {
	ts := globalTriggerServer(t)
	id := ts.global(t, "", nil)
	for path, wants := range map[string][]string{
		GlobalTriggerURL(id, ""): {`<h1 class="dc-ctx-title">Global triggers</h1>`, `aria-label="New global trigger"`,
			`aria-hidden="true">Triggers</span><span class="visually-hidden">Global triggers</span>`},
		"/ctx/cockpit?path=/projects":                               {">Global triggers</span>"},
		triggerFormURL(GlobalTriggersPath, ""):                      {`<h1 class="dc-work-title">New global trigger</h1>`, "Add global trigger</button>"},
		triggerFormURL(GlobalTriggersPath, id):                      {`<h1 class="dc-work-title">Change global trigger</h1>`, "Save global trigger</button>"},
		assistantTriggersPath + "?form=new&assistant=" + assistantA: {`<h1 class="dc-work-title">New trigger</h1>`, "Add trigger</button>"},
	} {
		body := ts.page(t, path).Body.String()
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Errorf("%s misses %s", path, want)
			}
		}
	}
	gone := url.Values{"form": {"remove"}, "id": {"gone"}}
	for path, want := range map[string]string{GlobalTriggersPath: noGlobalTrigger, "": "No trigger has that id."} {
		if _, answer := ts.call(t, "browser", gone, path); answer["error"] != want {
			t.Errorf("a delete of none on %q answered %v", path, answer)
		}
	}
}

func TestOnlyALocalCallHandsFilesToAGlobalTrigger(t *testing.T) {
	ts := globalTriggerServer(t)
	path := filepath.Join(t.TempDir(), "list.txt")
	if err := os.WriteFile(path, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	more := url.Values{"file": {path}}
	if code, answer := ts.call(t, "browser", globalForm("Page", more), "/triggers"); code != http.StatusBadRequest || answer["error"] != "Only the command line hands files to a trigger." || len(ts.s.assistants.Events().ListGlobal()) != 0 {
		t.Errorf("a page that names a path got %d %v", code, answer)
	}
	code, made := ts.call(t, assistantA, globalForm("Nightly", more), "/triggers")
	if code != http.StatusOK || made["copied"] != "trigger-files/list.txt" {
		t.Fatalf("the assistant got %d %v", code, made)
	}
	id := made["id"].(string)
	folder := ts.s.workspace.TriggerFiles(id).FolderPath()
	if text, err := os.ReadFile(filepath.Join(folder, "list.txt")); err != nil || string(text) != "one" {
		t.Errorf("the copy reads %q, %v", text, err)
	}

	if err := os.WriteFile(path, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	edit := url.Values{"form": {"edit"}, "id": {id}, "file": {path}}
	if code, answer := ts.call(t, "browser", edit, ""); code != http.StatusBadRequest {
		t.Errorf("an edit of a page that names a path got %d %v", code, answer)
	}
	if text, _ := os.ReadFile(filepath.Join(folder, "list.txt")); string(text) != "one" {
		t.Errorf("the page changed the copy to %q", text)
	}
	if code, answer := ts.call(t, id, edit, ""); code != http.StatusOK || answer["changed"] != "trigger-files/list.txt" {
		t.Errorf("a global trigger got %d %v", code, answer)
	}
	if text, _ := os.ReadFile(filepath.Join(folder, "list.txt")); string(text) != "two" {
		t.Errorf("after the edit the copy reads %q", text)
	}
	if code, answer := ts.call(t, id, globalForm("Next", more), "/triggers"); code != http.StatusOK || answer["copied"] != "trigger-files/list.txt" {
		t.Errorf("a new one of a global trigger got %d %v", code, answer)
	}
}
