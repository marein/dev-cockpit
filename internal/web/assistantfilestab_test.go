package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/web/render"
)

type filesAnswer struct {
	Sum   string
	Total int
	Files []listedFile
}

func filesOf(t *testing.T, rec *httptest.ResponseRecorder) (out filesAnswer, paths []string) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	for _, file := range out.Files {
		paths = append(paths, file.Path)
	}
	return out, paths
}

func (f *assistantFilesFixture) age(t *testing.T, rel string, hours int) {
	t.Helper()
	at := time.Now().Add(-time.Duration(hours) * time.Hour)
	if err := os.Chtimes(filepath.Join(f.workspace, rel), at, at); err != nil {
		t.Fatal(err)
	}
}

func (f *assistantFilesFixture) tab(route string) *httptest.ResponseRecorder {
	return f.get("/assistants/" + f.assistant + "/files" + route)
}

func TestTheFilesTabListsByAge(t *testing.T) {
	f := newAssistantFilesFixture(t)
	for i, rel := range []string{"user-upload/sent.png", "assistant-files/sub/report.md", "loose.txt", "assistant-files/note.txt"} {
		f.write(t, rel, "x")
		f.age(t, rel, i+1)
	}
	for _, name := range []string{"CLAUDE.md", "AGENTS.md", "cockpit"} {
		f.write(t, name, "the memory")
	}
	answer, got := filesOf(t, f.tab(""))
	if want := []string{"user-upload/sent.png", "assistant-files/sub/report.md", "loose.txt", "assistant-files/note.txt"}; !slices.Equal(got, want) || answer.Total != len(want) {
		t.Fatalf("%d files %v, want %v", answer.Total, got, want)
	}
	if at, err := time.Parse(time.RFC3339, answer.Files[0].Modified); err != nil || time.Since(at).Round(time.Hour) != time.Hour {
		t.Fatalf("the first is from %q", answer.Files[0].Modified)
	}
	if body := f.tab("?have=" + answer.Sum).Body.String(); strings.Contains(body, "files") {
		t.Fatalf("an unchanged list answers %s", body)
	}
}

func TestTheFilesTabIsBounded(t *testing.T) {
	f := newAssistantFilesFixture(t)
	for i := range render.FilesMost + 20 {
		f.write(t, "assistant-files/n/"+strconv.Itoa(i)+".txt", "")
	}
	f.age(t, "assistant-files/n/7.txt", 1)
	answer, got := filesOf(t, f.tab(""))
	if len(got) != render.FilesMost || answer.Total < render.FilesMost+20 || slices.Contains(got, "assistant-files/n/7.txt") {
		t.Fatalf("%d of %d files", len(got), answer.Total)
	}
}

func TestTheFilesTabMakesNothing(t *testing.T) {
	f := newAssistantFilesFixture(t)
	if err := os.RemoveAll(f.workspace); err != nil {
		t.Fatal(err)
	}
	if body := f.tab("").Body.String(); !strings.Contains(body, `"files":[]`) {
		t.Fatal(body)
	}
	if _, err := os.Stat(f.workspace); !os.IsNotExist(err) {
		t.Fatalf("the workspace is there: %v", err)
	}
	if rec := f.get("/assistants/00000000-0000-4000-8000-000000000000/files"); rec.Code != http.StatusNotFound {
		t.Fatalf("an unknown assistant answers %d", rec.Code)
	}
}

func TestAFileOpensInTheTab(t *testing.T) {
	f := newAssistantFilesFixture(t)
	f.write(t, "assistant-files/doc.md", "# Head\n\n<script>bad()</script>")
	f.write(t, "assistant-files/data.bin", "a\x00b")
	f.write(t, "assistant-files/latin.txt", "caf\xe9")
	f.write(t, "assistant-files/large.log", strings.Repeat("line\n", render.MaxFileShown/5+1))
	f.write(t, "assistant-files/pic.svg", `<svg xmlns="http://www.w3.org/2000/svg"/>`)
	f.write(t, "assistant-files/doc.pdf", "%PDF-1.4")
	f.write(t, "assistant-files/page.HTM", "<h1>Head</h1>")
	f.write(t, "assistant-files/large.html", strings.Repeat("line\n", render.MaxFileShown/5+1))
	view := func(rel, more string) string {
		return f.tab("/view?path=" + url.QueryEscape("assistant-files/"+rel) + more).Body.String()
	}
	for _, tc := range []struct {
		rel, shows string
		edit       bool
	}{{"note.txt", "text", true}, {"doc.md", "markdown", true}, {"data.bin", "", false}, {"latin.txt", "text", false}, {"large.log", "", false}, {"pic.svg", "image", true}, {"doc.pdf", "pdf", false}, {"page.HTM", "html", true}, {"large.html", "", false}} {
		body := view(tc.rel, "")
		if !strings.Contains(body, `data-file-shows="`+tc.shows+`"`) || strings.Contains(body, "data-file-save") != tc.edit {
			t.Errorf("%s: %s", tc.rel, body)
		}
	}
	if body := view("doc.md", ""); !strings.Contains(body, "Head</h1>") || strings.Contains(body, "<script>bad") {
		t.Error(body)
	}
	stamp := regexp.MustCompile(`data-file-stamp="([^"]*)"`).FindStringSubmatch(view("note.txt", ""))[1]
	if rec := f.tab("/view?path=assistant-files/note.txt&have=" + stamp); rec.Code != http.StatusNoContent {
		t.Errorf("an unchanged file answers %d", rec.Code)
	}
	if body := view("nowhere.txt", "&have=x"); !strings.Contains(body, "data-file-gone") {
		t.Error(body)
	}
	if rec := f.tab("/view?path=assistant-files/nowhere.txt"); rec.Code != http.StatusNotFound {
		t.Errorf("a missing file answers %d", rec.Code)
	}
}

func TestTheFilesTabServesNothingThatRunsOrStandsOutside(t *testing.T) {
	f := newAssistantFilesFixture(t)
	f.write(t, "CLAUDE.md", "the memory")
	f.write(t, "assistant-files/index.html", "<script>bad()</script>")
	for link, target := range map[string]string{"out": "/etc/hostname", "memory.png": "../CLAUDE.md", "up": ".."} {
		if err := os.Symlink(target, filepath.Join(f.workspace, "assistant-files", link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{"", "?download=1"} {
		rec := f.tab("/raw/assistant-files/index.html" + query)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Security-Policy") != "sandbox" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%d %v", rec.Code, rec.Header())
		}
		if got := rec.Header().Get("Content-Disposition"); (query != "") != strings.HasPrefix(got, "attachment") {
			t.Fatalf("%q is %q", query, got)
		}
	}
	for _, rel := range []string{"CLAUDE.md", "claude.md", "assistant-files/../CLAUDE.md", "assistant-files/up/CLAUDE.md", "assistant-files/memory.png", "assistant-files/out", "../../index.json", "/etc/hostname", ""} {
		for _, route := range []string{"/view?path=" + url.QueryEscape(rel), "/raw/" + url.PathEscape(rel)} {
			if rec := f.tab(route); rec.Code != http.StatusNotFound {
				t.Errorf("%s answers %d", route, rec.Code)
			}
		}
		if body := f.tab("/view?have=x&path=" + url.QueryEscape(rel)).Body.String(); !strings.Contains(body, "data-file-gone") || strings.Contains(body, "memory\n") {
			t.Errorf("%s: %s", rel, body)
		}
	}
}

func TestTheFilesTabFollowsTheWorkspace(t *testing.T) {
	f := newAssistantFilesFixture(t)
	events, stop := f.s.bus.Subscribe()
	defer stop()
	next := func() map[string]string {
		for {
			select {
			case ev := <-events:
				if data, ok := ev.Data.(map[string]string); ok && ev.Type == "assistantfiles" {
					return data
				}
			case <-time.After(5 * time.Second):
				t.Fatal("no signal")
			}
		}
	}
	watch := func() (out struct {
		Watching bool
		Sum      string
	}) {
		req := httptest.NewRequest(http.MethodPost, "/assistants/"+f.assistant+"/files/watch", nil)
		req.Header.Set("X-CSRF-Token", f.token)
		if err := json.Unmarshal(f.send(req).Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	first := watch()
	if !first.Watching || !strings.Contains(f.tab("").Body.String(), `"sum":"`+first.Sum+`"`) {
		t.Fatalf("%+v", first)
	}
	f.write(t, "assistant-files/made.md", "x")
	if data := next(); data["assistant"] != f.assistant || data["from"] != "" {
		t.Fatalf("%v", data)
	}
	if watch().Sum == first.Sum || !strings.Contains(f.tab("").Body.String(), "made.md") {
		t.Fatal("the list stands still")
	}
	if rec := f.post("/rename", url.Values{"path": {"assistant-files/made.md"}, "newName": {"named.md"}}); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	if data := next(); data["from"] != "assistant-files/made.md" || data["to"] != "assistant-files/named.md" {
		t.Fatalf("%v", data)
	}
	if body := f.tab("").Body.String(); !strings.Contains(body, "named.md") || strings.Contains(body, "made.md") {
		t.Fatal(body)
	}
}

func TestOnlyTheSessionReachesTheFilesTab(t *testing.T) {
	f := newAssistantFilesFixture(t)
	token := f.makeToken(t, "Work browser")
	anonymous := f.s.browserExtensionRouter()
	r := gin.New()
	f.s.registerRoutes(r)
	seen := 0
	for _, route := range r.Routes() {
		if !strings.HasPrefix(route.Path, "/assistants/:id/files") {
			continue
		}
		seen++
		path := strings.NewReplacer(":id", f.assistant, "*path", "assistant-files/note.txt").Replace(route.Path)
		if rec := f.local(route.Method, path, nil); rec.Code != http.StatusForbidden {
			t.Errorf("the local socket got %d from %s %s", rec.Code, route.Method, path)
		}
		req := httptest.NewRequest(route.Method, path, nil)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		if anonymous.ServeHTTP(rec, req); rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
			t.Errorf("a token got %d from %s %s", rec.Code, route.Method, path)
		}
	}
	if seen != 4 {
		t.Fatalf("%d routes", seen)
	}
}

func TestAGuestReadsTheFilesOfItsAssistantAlone(t *testing.T) {
	sa := newSharedAssistant(t)
	link := sa.link(t, nil, sa.id)
	base := link + "/assistants/" + sa.id
	workspace := sa.s.workspace.Dir(sa.id)
	for _, name := range []string{"CLAUDE.md", "CLAUDE.md.4242.tmp", "claude.md.4242.TMP"} {
		if err := os.WriteFile(filepath.Join(workspace, name), []byte("the memory"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	list := sa.guest(base + "/files").Body.String()
	if !strings.Contains(list, `"assistant-files/secret.txt"`) || strings.Contains(strings.ToLower(list), "claude.md") {
		t.Fatal(list)
	}
	view := sa.guest(base + "/files/view?path=assistant-files/secret.txt").Body.String()
	if !strings.Contains(view, "data-file-download") || strings.Contains(view, `aria-label="Edit"`) || strings.Contains(view, "data-file-save") || strings.Contains(view, "/editor") || strings.Contains(view, "data-file-menu") {
		t.Fatal(view)
	}
	if rec := sa.guest(base + "/files/raw/assistant-files/secret.txt"); rec.Body.String() != "secret" || rec.Header().Get("Content-Security-Policy") != "sandbox" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%q %v", rec.Body.String(), rec.Header())
	}
	page := sa.guest(base).Body.String()
	if !strings.Contains(page, `list-url="`+base+`/files"`) || strings.Contains(page, "editor-url") || strings.Contains(page, "data-files-editor") {
		t.Fatal("the guest's page offers a write or misses the tab")
	}
	for _, rel := range []string{"CLAUDE.md", "AGENTS.md", "cockpit", "CLAUDE.md.4242.tmp", "claude.md.4242.TMP"} {
		for _, route := range []string{"/files/view?path=", "/files/raw/", "/media/"} {
			if rec := sa.guest(base + route + rel); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "the memory") {
				t.Errorf("%s%s answers %d", route, rel, rec.Code)
			}
		}
	}
	for _, route := range []string{"/files", "/files/view?path=assistant-files/x", "/files/raw/assistant-files/x"} {
		sa.notFound(t, "another assistant's "+route, link+"/assistants/"+sa.other+route)
	}
	for _, route := range []string{"/editor", "/editor/list", "/editor/file"} {
		sa.notFound(t, route, base+route)
	}
}

func TestAGuestHearsTheFilesOfItsAssistantAlone(t *testing.T) {
	none := func() []string { return nil }
	for id, want := range map[string]bool{"mine": true, "": true, "other": false} {
		ev := eventbus.Event{Type: "assistantfiles", Data: map[string]string{"assistant": id}}
		if _, got := guestEvent(nil, []string{"mine"}, func(string) bool { return false }, none, ev); got != want {
			t.Errorf("%q: %v", id, got)
		}
		if _, got := guestEvent([]string{"shop"}, nil, func(string) bool { return true }, none, ev); got {
			t.Errorf("a link without an assistant hears %q", id)
		}
	}
}
