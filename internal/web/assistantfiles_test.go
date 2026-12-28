package web

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/recent"
	"github.com/marein/dev-cockpit/internal/trust"
)

type assistantFilesFixture struct {
	*browserExtensionFixture
	workspace string
	base      string
	projects  string
}

func newAssistantFilesFixture(t *testing.T) *assistantFilesFixture {
	t.Helper()
	f := &assistantFilesFixture{browserExtensionFixture: newBrowserExtensionFixture(t), projects: t.TempDir()}
	f.s.projects = project.NewRepository(f.projects, nil)
	f.s.quickOpen = filesystem.NewQuickOpenCache()
	f.s.fileWatchers = newFileWatchers()
	f.s.workspaceFiles = newWorkspaceFiles()
	f.s.searchDrafts = newSearchDrafts(t.TempDir())
	f.s.trust = trust.New(t.TempDir())
	f.s.bus = eventbus.New()
	f.s.editorRecent = recent.NewCapped(filepath.Join(t.TempDir(), "editors.json"), recentEntries)
	f.workspace = f.s.workspace.Dir(f.assistant)
	f.base = "/assistants/" + f.assistant + "/editor"
	f.write(t, "assistant-files/note.txt", "hello needle")
	return f
}

func (f *assistantFilesFixture) write(t *testing.T, rel, content string) {
	t.Helper()
	path := filepath.Join(f.workspace, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (f *assistantFilesFixture) read(rel string) string {
	data, err := os.ReadFile(filepath.Join(f.workspace, rel))
	if err != nil {
		return "gone"
	}
	return string(data)
}

func (f *assistantFilesFixture) get(path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Accept", "application/json")
	return f.send(req)
}

func (f *assistantFilesFixture) post(route string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, f.base+route, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-CSRF-Token", f.token)
	return f.send(req)
}

func (f *assistantFilesFixture) upload(t *testing.T, dir, name string, fields map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("dir", dir)
	for key, value := range fields {
		_ = form.WriteField(key, value)
	}
	part, err := form.CreateFormFile("files", name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("uploaded"))
	_ = form.Close()
	req := httptest.NewRequest(http.MethodPost, f.base+"/upload", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-CSRF-Token", f.token)
	return f.send(req)
}

func TestAnAssistantsFilesOpenInTheEditor(t *testing.T) {
	f := newAssistantFilesFixture(t)
	page := f.send(httptest.NewRequest(http.MethodGet, f.base+"?file=assistant-files/note.txt&line=3", nil))
	body := page.Body.String()
	if page.Code != http.StatusOK {
		t.Fatalf("the page answered %d", page.Code)
	}
	for _, want := range []string{
		`data-editor-workspace="assistant/` + f.assistant + `"`, `data-editor-grants="files"`, `data-editor-file="assistant-files/note.txt"`, `data-editor-line="3"`,
		`data-area="assistants"`, `href="/assistants/` + f.assistant + `"`, `data-editor-generated="CLAUDE.md AGENTS.md cockpit"`, generatedFileNote,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page misses %q", want)
		}
	}
	for _, never := range []string{"Switch project", "Go to type", "Line comments", "Open terminal", "Open assistant", "Reindex", `data-editor-term-status`, `data-editor-lsp="go`, "switch project</span>", "terminals</span>", "docker</span>"} {
		if strings.Contains(body, never) {
			t.Errorf("the page holds %q, which belongs to a project", never)
		}
	}
	if len(f.s.editorRecent.Names()) != 0 {
		t.Fatal("an assistant's files moved what the editor opened last")
	}
	if got := f.s.assistantRecent.Names(); len(got) == 0 || got[0] != f.assistant {
		t.Fatalf("the assistant looked at last is %v", got)
	}
}

func TestAnAssistantsEditorAnswersOnlyFileRoutes(t *testing.T) {
	f := newAssistantFilesFixture(t)
	for _, route := range []string{"/git/changes", "/git/log", "/comments", "/terminals", "/docker", "/lsp/status", "/projects"} {
		if got := f.get(f.base + route).Code; got != http.StatusNotFound {
			t.Errorf("GET %s answered %d", route, got)
		}
	}
}

func TestAnUnknownAssistantHasNoEditor(t *testing.T) {
	f := newAssistantFilesFixture(t)
	if err := os.Mkdir(filepath.Join(f.projects, "shop"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"99999999-9999-4999-8999-999999999999", "shop", "..", "%2e%2e%2f" + f.assistant} {
		for _, route := range []string{"", "/list", "/file?path=assistant-files/note.txt", "/name"} {
			if got := f.get("/assistants/" + id + "/editor" + route).Code; got == http.StatusOK {
				t.Errorf("GET %s%s answered %d", id, route, got)
			}
		}
	}
	if got := f.get("/projects/" + f.assistant + "/editor/list").Code; got != http.StatusNotFound {
		t.Fatalf("an assistant's id opened as a project: %d", got)
	}
}

// A project may be named like an assistant's id.
func TestAProjectNamedLikeAnAssistantStaysApart(t *testing.T) {
	f := newAssistantFilesFixture(t)
	if err := os.MkdirAll(filepath.Join(f.projects, f.assistant, "only-in-the-project"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := f.get("/projects/" + f.assistant + "/editor/list").Body.String(); !strings.Contains(got, "only-in-the-project") || strings.Contains(got, "assistant-files") {
		t.Fatalf("the project lists %s", got)
	}
	events, cancel := f.s.bus.Subscribe()
	defer cancel()
	req := httptest.NewRequest(http.MethodPost, f.base+"/search-draft", strings.NewReader(`{"query":"needle"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", f.token)
	if rec := f.send(req); rec.Code != http.StatusOK {
		t.Fatalf("the draft answered %d", rec.Code)
	}
	if got := f.get("/projects/" + f.assistant + "/editor/search-draft").Body.String(); strings.Contains(got, "needle") {
		t.Fatal("the project reads the assistant's search")
	}
	select {
	case ev := <-events:
		data, _ := ev.Data.(map[string]any)
		if ev.Type != "searchdraft" || data["project"] != nil || data["assistant"] != f.assistant {
			t.Fatalf("the signal is %+v", ev)
		}
		if _, ok := guestEvent([]string{f.assistant}, []string{f.assistant}, func(string) bool { return true }, func() []string { return nil }, eventbus.Event{Type: "files", Data: data}); ok {
			t.Fatal("a guest hears of an assistant's files")
		}
	case <-time.After(time.Second):
		t.Fatal("the saved draft sent no signal")
	}
}

func TestTheFilesTheCockpitWritesStayAsTheyAre(t *testing.T) {
	eachWorkspace(t, checkTheFilesTheCockpitWritesStayAsTheyAre)
}

func checkTheFilesTheCockpitWritesStayAsTheyAre(t *testing.T, f *assistantFilesFixture) {
	if err := os.Symlink(".", filepath.Join(f.workspace, "here")); err != nil {
		t.Fatal(err)
	}
	for _, name := range assistant.GeneratedFiles() {
		f.write(t, name, "generated needle")
		f.write(t, "assistant-files/"+name, "own needle")
		var archive bytes.Buffer
		z := zip.NewWriter(&archive)
		_, _ = z.Create("a.txt")
		_ = z.Close()
		f.write(t, name+".zip", archive.String())
	}
	version := func(name string) string {
		var answer struct{ Version string }
		_ = json.Unmarshal(f.get(f.base+"/file?path="+url.QueryEscape(name)).Body.Bytes(), &answer)
		return answer.Version
	}
	for _, name := range assistant.GeneratedFiles() {
		for _, at := range []string{name, "/" + name, " " + name, "./" + name, "assistant-files/../" + name, "here/" + name, "here/here/" + name, strings.ToUpper(name)} {
			for route, form := range map[string]url.Values{
				"/file":   {"path": {at}, "content": {"mine"}, "version": {version(name)}},
				"/create": {"path": {at}},
				"/mkdir":  {"path": {at + "/below"}},
				"/delete": {"path": {at}},
				"/rename": {"path": {at}, "newName": {"mine.md"}},
				"/move":   {"path": {at}, "dir": {"assistant-files"}, "overwrite": {"1"}},
			} {
				if rec := f.post(route, form); rec.Code < 400 {
					t.Errorf("%s of %q answered %d", route, at, rec.Code)
				}
			}
		}
		for _, dir := range []string{"", " ", "/", "here", "here ", "assistant-files/.."} {
			for _, route := range []string{"/move", "/copy"} {
				if rec := f.post(route, url.Values{"path": {"assistant-files/" + name}, "dir": {dir}, "overwrite": {"1"}}); rec.Code < 400 {
					t.Errorf("%s of %s into %q answered %d", route, name, dir, rec.Code)
				}
			}
			for _, fields := range []map[string]string{{"overwrite": "1"}, {"overwrite": "1", "dirs": "1"}} {
				if rec := f.upload(t, dir, name, fields); dir != "here " && rec.Code < 400 {
					t.Errorf("an upload of %s into %q answered %d", name, dir, rec.Code)
				}
			}
		}
		for _, spelled := range []string{" " + name, name + " ", `deep\` + name} {
			if rec := f.upload(t, "", spelled, map[string]string{"overwrite": "1"}); rec.Code != http.StatusForbidden {
				t.Errorf("an upload called %q answered %d", spelled, rec.Code)
			}
		}
		if rec := f.upload(t, name+"/deep", "x.txt", map[string]string{"dirs": "1"}); rec.Code < 400 {
			t.Errorf("an upload below %s answered %d", name, rec.Code)
		}
		if rec := f.post("/rename", url.Values{"path": {"assistant-files"}, "newName": {name}}); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), generatedFileNote) {
			t.Errorf("a rename onto %s answered %d %s", name, rec.Code, rec.Body.String())
		}
		if rec := f.post("/extract", url.Values{"path": {name + ".zip"}}); rec.Code != http.StatusForbidden {
			t.Errorf("extracting onto %s answered %d", name, rec.Code)
		}
	}
	for _, form := range []url.Values{
		{"q": {"needle"}, "to": {"nail"}, "apply": {"1"}},
		{"q": {"needle"}, "to": {"nail"}, "apply": {"1"}, "path": {"here"}},
		{"q": {"needle"}, "to": {"nail"}, "apply": {"1"}, "only": {"CLAUDE.md"}, "line": {"1"}},
	} {
		if rec := f.post("/replace", form); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"CLAUDE.md"`) {
			t.Errorf("the replacement answered %d %s", rec.Code, rec.Body.String())
		}
	}
	if preview := f.post("/replace", url.Values{"q": {"generated"}, "to": {"x"}}).Body.String(); !strings.Contains(preview, `"total":0`) {
		t.Errorf("the preview counts a generated file: %s", preview)
	}
	for _, name := range assistant.GeneratedFiles() {
		if got := f.read(name); got != "generated needle" {
			t.Errorf("%s holds %q", name, got)
		}
		if got := f.read("assistant-files/" + name); got != "own nail" {
			t.Errorf("a file called %s in a folder holds %q", name, got)
		}
	}
	if rec := f.post("/copy", url.Values{"path": {"CLAUDE.md"}, "dir": {""}}); rec.Code != http.StatusOK || f.read("CLAUDE copy.md") != "generated needle" {
		t.Errorf("a copy beside it answered %d", rec.Code)
	}
}

func TestNoPathLeavesTheWorkspace(t *testing.T) {
	eachWorkspace(t, checkNoPathLeavesTheWorkspace)
}

func checkNoPathLeavesTheWorkspace(t *testing.T, f *assistantFilesFixture) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"out": outside, "secret": filepath.Join(outside, "secret.txt")} {
		if err := os.Symlink(target, filepath.Join(f.workspace, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"out/secret.txt", "secret", "../transcript.json", "../../../assistant.json"} {
		for _, route := range []string{"/file", "/raw", "/list", "/archive"} {
			rec := f.get(f.base + route + "?path=" + url.QueryEscape(path))
			if rec.Code < 400 || strings.Contains(rec.Body.String(), "secret") && !strings.Contains(rec.Body.String(), "error") {
				t.Errorf("GET %s of %s answered %d", route, path, rec.Code)
			}
		}
		for route, form := range map[string]url.Values{
			"/file": {"path": {path}, "content": {"x"}}, "/delete": {"path": {path}}, "/mkdir": {"path": {path + "/x"}},
			"/move": {"path": {"assistant-files/note.txt"}, "dir": {path}}, "/copy": {"path": {path}, "dir": {""}},
		} {
			if rec := f.post(route, form); rec.Code < 400 {
				t.Errorf("POST %s of %s answered %d", route, path, rec.Code)
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(outside, "secret.txt")); err != nil || string(data) != "secret" {
		t.Fatalf("the file outside holds %q, %v", data, err)
	}
	if got := f.read("assistant-files/note.txt"); got != "hello needle" {
		t.Fatalf("the note holds %q", got)
	}
}

func TestAScriptInAFileOfAnAssistantNeverRunsRaw(t *testing.T) {
	f := newAssistantFilesFixture(t)
	for _, name := range []string{"a.html", "a.svg", "a.xhtml", "a.xml", "a.htm", "a.js", "a.md", "a", "a.PNG.html"} {
		f.write(t, "assistant-files/"+name, "<script>alert(1)</script>")
		rec := f.get(f.base + "/raw?path=" + url.QueryEscape("assistant-files/"+name))
		if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s answered %d with %v", name, rec.Code, rec.Header())
		}
	}
	f.write(t, "assistant-files/fake.png", "<script>alert(1)</script>")
	rec := f.get(f.base + "/raw?path=assistant-files/fake.png")
	if rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("a script called a picture answered %v", rec.Header())
	}
	preview := f.post("/preview", url.Values{"content": {"<script>alert(1)</script><img src=x onerror=alert(1)>\n\n[a](javascript:alert(1))"}}).Body.String()
	for _, never := range []string{"script", "onerror", "javascript:"} {
		if strings.Contains(strings.ToLower(preview), never) {
			t.Errorf("the preview keeps %s: %s", never, preview)
		}
	}
}

func TestOnlyTheSessionReachesTheFilesOfAWorkspace(t *testing.T) {
	eachWorkspace(t, checkOnlyTheSessionReachesTheFilesOfAWorkspace)
}

func checkOnlyTheSessionReachesTheFilesOfAWorkspace(t *testing.T, f *assistantFilesFixture) {
	token := f.makeToken(t, "Work browser")
	anonymous := f.s.browserExtensionRouter()
	area, id, _ := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(f.base, "/"), "/editor"), "/")
	routes := workspaceEditorRoutes(f.s, "/"+area+"/:id/editor")
	if len(routes) < 20 {
		t.Fatalf("%s has %d editor routes", area, len(routes))
	}
	for _, route := range routes {
		path := strings.Replace(route.Path, ":id", id, 1)
		if guestMayRead(route.Method, route.Path) && !slices.Contains([]string{"/assistants/:id/editor/html-preview", assistantTrustPath}, route.Path) {
			t.Errorf("a guest may mirror %s %s", route.Method, route.Path)
		}
		if rec := f.local(route.Method, path, url.Values{"path": {"assistant-files/note.txt"}}); rec.Code != http.StatusForbidden {
			t.Errorf("the local socket got %d from %s %s", rec.Code, route.Method, path)
		}
		req := httptest.NewRequest(route.Method, path, nil)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		if anonymous.ServeHTTP(rec, req); rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
			t.Errorf("a token got %d from %s %s", rec.Code, route.Method, path)
		}
		if route.Method != http.MethodPost {
			continue
		}
		forged := httptest.NewRequest(route.Method, path, strings.NewReader("path=assistant-files/note.txt"))
		forged.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if rec := f.send(forged); rec.Code != http.StatusForbidden {
			t.Errorf("without its CSRF token %s %s answered %d", route.Method, path, rec.Code)
		}
	}
	if got := f.read("assistant-files/note.txt"); got != "hello needle" {
		t.Fatalf("the note holds %q", got)
	}
}

func workspaceEditorRoutes(s *Server, base string) []gin.RouteInfo {
	r := gin.New()
	s.registerRoutes(r)
	return slices.DeleteFunc(r.Routes(), func(route gin.RouteInfo) bool {
		return route.Path != base && !strings.HasPrefix(route.Path, base+"/")
	})
}

func TestADeletedAssistantBringsNothingBack(t *testing.T) {
	f := newAssistantFilesFixture(t)
	f.s.searchDrafts.Save(assistantKind.workspaceKey(f.assistant), searchDraft{Query: "needle"})
	trustOwner(t, f.s, assistantKind.workspaceKey(f.assistant))
	if err := f.s.assistants.Delete(f.assistant); err != nil {
		t.Fatal(err)
	}
	f.s.forgetAssistantEditor(f.assistant)
	for route, form := range map[string]url.Values{
		"/file": {"path": {"assistant-files/note.txt"}, "content": {"late"}}, "/create": {"path": {"assistant-files/late.txt"}}, "/mkdir": {"path": {"late"}},
	} {
		if rec := f.post(route, form); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), noAssistant) {
			t.Errorf("a late %s answered %d %s", route, rec.Code, rec.Body.String())
		}
	}
	if rec := f.upload(t, "deep/er", "late.txt", map[string]string{"dirs": "1"}); rec.Code != http.StatusNotFound {
		t.Errorf("a late upload answered %d", rec.Code)
	}
	if got := f.get(f.base).Code; got != http.StatusNotFound {
		t.Errorf("the page answered %d", got)
	}
	if _, err := os.Stat(filepath.Dir(f.workspace)); !os.IsNotExist(err) {
		t.Fatalf("the directory is back: %v", err)
	}
	if _, err := f.s.workspace.Root(f.assistant); err == nil {
		t.Fatal("the workspace opens")
	}
	if got := f.s.searchDrafts.Get(assistantKind.workspaceKey(f.assistant)); got.Query != "" {
		t.Fatal("the search of a deleted assistant is kept")
	}
	if f.s.trust.Has("", assistantKind.workspaceKey(f.assistant)) {
		t.Fatal("a deleted assistant is still trusted")
	}
}

func TestAWorkspaceSaysWhetherItHoldsAFile(t *testing.T) {
	f := newAssistantFilesFixture(t)
	bare := func(id string) bool {
		var answer struct{ Bare bool }
		_ = json.Unmarshal(f.get(fmt.Sprintf("/assistants/%s/editor/list?path=", id)).Body.Bytes(), &answer)
		return answer.Bare
	}
	if bare(f.assistant) {
		t.Fatal("a workspace with a note reads as empty")
	}
	if err := os.Remove(filepath.Join(f.workspace, "assistant-files/note.txt")); err != nil {
		t.Fatal(err)
	}
	f.write(t, "CLAUDE.md", "generated")
	if !bare(f.assistant) {
		t.Fatal("a workspace of generated files alone reads as filled")
	}
	f.write(t, "user-upload/deep/a.txt", "sent")
	if bare(f.assistant) {
		t.Fatal("a file sent by the user is not seen")
	}
}

func TestListingAssistantsLeavesTheirWorkspacesAlone(t *testing.T) {
	f := newAssistantFilesFixture(t)
	other, err := f.s.assistants.Create("claude")
	if err != nil {
		t.Fatal(err)
	}
	dir := f.s.workspace.Dir(other.ID)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{f.base, "/assistants/" + other.ID, "/ctx/assistants", "/assistants/" + other.ID + "/editor/name"} {
		f.get(path)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("an assistant whose files nobody opened got a workspace")
	}
	if rec := f.get("/assistants/" + other.ID + "/editor/list"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"bare":true`) {
		t.Fatalf("a workspace that is not there yet lists %d %s", rec.Code, rec.Body.String())
	}
}
