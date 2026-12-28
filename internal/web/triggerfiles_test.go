package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/docker"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/recent"
)

// eachWorkspace runs a check in the workspace of an assistant and in that of a
// global trigger.
func eachWorkspace(t *testing.T, check func(t *testing.T, f *assistantFilesFixture)) {
	t.Run("assistant", func(t *testing.T) { check(t, newAssistantFilesFixture(t)) })
	t.Run("trigger", func(t *testing.T) {
		f, _ := newTriggerFilesFixture(t)
		check(t, f)
	})
}

// newTriggerFilesFixture is newAssistantFilesFixture for a global trigger that
// never ran.
func newTriggerFilesFixture(t *testing.T) (*assistantFilesFixture, string) {
	t.Helper()
	f := newAssistantFilesFixture(t)
	f.s.triggerRecent = recent.New(filepath.Join(t.TempDir(), "recent-triggers.json"))
	trigger := addTrigger(t, f, assistant.GlobalOwner)
	f.workspace = f.s.workspace.TriggerDir(trigger.ID)
	f.base = "/triggers/" + trigger.ID + "/editor"
	f.write(t, "assistant-files/note.txt", "hello needle")
	return f, trigger.ID
}

func addTrigger(t *testing.T, f *assistantFilesFixture, owner string) assistant.Trigger {
	t.Helper()
	spec := assistant.TriggerSpec{Owner: owner, Event: "compose-ended", Name: "Nightly", NameSet: true, Task: "say so"}
	if owner == assistant.GlobalOwner {
		spec.CoderID, spec.CoderSet, spec.Model, spec.ModelSet = "claude", true, assistant.ModelCLI, true
	}
	trigger, err := f.s.assistants.Events().Add(spec)
	if err != nil {
		t.Fatal(err)
	}
	return trigger
}

func TestTheFilesOfAGlobalTriggerOpenInTheEditor(t *testing.T) {
	f, id := newTriggerFilesFixture(t)
	if rec := f.upload(t, "trigger-files", "input.txt", nil); rec.Code != http.StatusOK || f.read("trigger-files/input.txt") != "uploaded" {
		t.Fatalf("an upload before the first run answered %d %s", rec.Code, rec.Body.String())
	}
	page := f.send(httptest.NewRequest(http.MethodGet, f.base, nil))
	body := page.Body.String()
	if page.Code != http.StatusOK {
		t.Fatalf("the page answered %d", page.Code)
	}
	for _, want := range []string{
		`data-editor-workspace="trigger/` + id + `"`, `data-editor-unfold="trigger-files"`, `data-editor-grants="files"`, `data-area="triggers"`,
		`href="/triggers/` + id + `" title="Back to Nightly"`, "This global trigger and its files were deleted.", `href="/triggers">Global triggers</a>`,
		"Files the global trigger writes and files you upload show here.", generatedFileNote,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page misses %q", want)
		}
	}
	if len(f.s.editorRecent.Names()) != 0 || len(f.s.assistantRecent.Names()) != 0 {
		t.Error("the files of a trigger moved what the editor or the assistants opened last")
	}
	if got := f.s.triggerRecent.Names(); len(got) != 1 || got[0] != id {
		t.Errorf("the trigger looked at last is %v", got)
	}
	for _, route := range []string{"/git/changes", "/comments", "/terminals", "/docker", "/lsp/status", "/projects"} {
		if got := f.get(f.base + route).Code; got != http.StatusNotFound {
			t.Errorf("GET %s answered %d", route, got)
		}
	}
	if head := f.send(httptest.NewRequest(http.MethodGet, "/assistants/"+f.assistant+"/editor", nil)).Body.String(); !strings.Contains(head, "This assistant and its files were deleted.") {
		t.Error("the editor of an assistant calls it something else")
	}
}

func TestAPausedTriggerTakesAFileAndOpensIt(t *testing.T) {
	f, id := newTriggerFilesFixture(t)
	if _, _, err := f.s.assistants.Events().SetPaused(id, "", true); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(t.TempDir(), "input.txt")
	if err := os.WriteFile(input, []byte("for later"), 0o600); err != nil {
		t.Fatal(err)
	}
	trigger, changed, err := f.s.assistants.Events().Edit(id, "", assistant.TriggerSpec{Files: []string{input}})
	if err != nil || changed != "trigger-files/input.txt" || !trigger.Paused() {
		t.Fatalf("the edit answered %q, %v, %+v", changed, err, trigger)
	}
	if page, file := f.get(f.base), f.get(f.base+"/file?path=trigger-files/input.txt"); page.Code != http.StatusOK || !strings.Contains(file.Body.String(), "for later") {
		t.Errorf("the page answered %d, the file %d %s", page.Code, file.Code, file.Body.String())
	}
}

func TestTheListMarksTheTriggerWhoseFilesAreOpen(t *testing.T) {
	f, id := newTriggerFilesFixture(t)
	f.s.approvals = f.s.newApprovals(f.s.cfg.StateDir)
	addTrigger(t, f, assistant.GlobalOwner)
	marked := regexp.MustCompile(`<a class="[^"]* active"[^>]* data-global-trigger-row="([^"]+)"`)
	for path, want := range map[string]string{"/triggers/" + id: id, f.base: id, f.base + "?file=a.txt": id, "/triggers/" + id + "0/editor": "", "/triggers": ""} {
		got := ""
		for _, row := range marked.FindAllStringSubmatch(f.get("/ctx/triggers?path="+url.QueryEscape(path)).Body.String(), -1) {
			got += row[1]
		}
		if got != want {
			t.Errorf("at %s the list marks %q, want %q", path, got, want)
		}
	}
}

func TestAnIDOpensOnlyWhatItBelongsTo(t *testing.T) {
	f, id := newTriggerFilesFixture(t)
	own := addTrigger(t, f, f.assistant).ID
	for _, at := range []string{"/assistants/" + id, "/projects/" + id, "/triggers/" + f.assistant, "/triggers/" + own, "/assistants/" + own, "/triggers/global", "/triggers/.."} {
		for _, route := range []string{"", "/list", "/name", "/file?path=assistant-files/note.txt"} {
			if got := f.get(at + "/editor" + route).Code; got == http.StatusOK {
				t.Errorf("GET %s/editor%s answered %d", at, route, got)
			}
		}
	}
}

func TestAGuestHearsNothingOfTheFilesOfATrigger(t *testing.T) {
	root := editorRoot{Kind: triggerKind, ID: "nightly", Key: triggerKind.workspaceKey("nightly")}
	all := func(string) bool { return true }
	for _, kind := range []string{"files", "searchdraft"} {
		ev := root.event(kind, map[string]any{"files": []string{"a.txt"}})
		if ev.Data.(map[string]any)["trigger"] != "nightly" {
			t.Errorf("the signal is %+v", ev)
		}
		if _, ok := guestEvent([]string{"nightly"}, []string{"nightly"}, all, func() []string { return nil }, ev); ok {
			t.Errorf("a guest hears %s of a trigger", kind)
		}
	}
	if _, ok := guestEvent([]string{"shop"}, nil, all, func() []string { return nil }, eventbus.Event{Type: "files", Data: map[string]any{"project": ""}}); !ok {
		t.Error("a guest misses the snapshot of the files")
	}
}

func TestADeletedTriggerBringsNoFilesBack(t *testing.T) {
	f, id := newTriggerFilesFixture(t)
	f.s.approvals = f.s.newApprovals(f.s.cfg.StateDir)
	f.s.docker = docker.NewService(f.s.cfg.StateDir, func() string { return "" })
	f.s.searchDrafts.Save(triggerKind.workspaceKey(id), searchDraft{Query: "needle"})
	f.s.searchDrafts.Save(assistantKind.workspaceKey(id), searchDraft{Query: "kept"})
	trustOwner(t, f.s, triggerKind.workspaceKey(id))
	trustOwner(t, f.s, assistantKind.workspaceKey(id))
	if rec := f.owner(GlobalTriggersPath, url.Values{"form": {"remove"}, "id": {id}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("the delete answered %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.post("/file", url.Values{"path": {"trigger-files/a.txt"}, "content": {"late"}}); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), noGlobalTrigger) {
		t.Errorf("a late save answered %d %s", rec.Code, rec.Body.String())
	}
	for _, at := range []string{"", "/name", "/list"} {
		if got := f.get(f.base + at).Code; got != http.StatusNotFound {
			t.Errorf("GET %s answered %d", at, got)
		}
	}
	if _, err := os.Stat(filepath.Dir(f.workspace)); !os.IsNotExist(err) {
		t.Errorf("the directory is back: %v", err)
	}
	if f.s.searchDrafts.Get(triggerKind.workspaceKey(id)).Query != "" || f.s.searchDrafts.Get(assistantKind.workspaceKey(id)).Query != "kept" {
		t.Error("the delete took the wrong search")
	}
	if f.s.trust.Has("", triggerKind.workspaceKey(id)) || !f.s.trust.Has("", assistantKind.workspaceKey(id)) {
		t.Error("the delete took the wrong trust")
	}
}
