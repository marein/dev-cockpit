package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/share"
	"github.com/marein/dev-cockpit/internal/web/render"
)

func htmlAddress(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var answer struct{ Address string }
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil || !strings.HasPrefix(answer.Address, htmlPreviewPath+"/") {
		t.Fatalf("the address is %d %s", rec.Code, rec.Body.String())
	}
	return answer.Address
}

// anybody asks for an address of a preview without a session.
func anybody(s *Server) func(target string) *httptest.ResponseRecorder {
	r := gin.New()
	r.SetHTMLTemplate(render.HTMLTemplate(func(p string) string { return p }, "test", "test", nil, nil))
	r.GET(htmlPreviewPath+"/:key/*path", s.handleHTMLPreview)
	return func(target string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		return rec
	}
}

// TestAnHTMLPreviewHasNoPartInTheCockpit pins what keeps the scripts of a page
// off the cockpit: every address of a preview, asked without a session, is
// sandboxed without the cockpit's origin, sends no form and is framed by the
// cockpit alone.
func TestAnHTMLPreviewHasNoPartInTheCockpit(t *testing.T) {
	f := newAssistantFilesFixture(t)
	trustOwner(t, f.s, assistantKind.workspaceKey(f.assistant))
	f.write(t, "assistant-files/report.html", "<p>secret words</p>")
	get := anybody(f.s)
	for _, key := range []string{"-", strings.Repeat("A", 43), strings.TrimSuffix(strings.TrimPrefix(htmlAddress(t, f.get(f.base+"/html-preview")), htmlPreviewPath+"/"), "/")} {
		for _, file := range []string{"assistant-files/report.html", "gone.HTM", "assistant-files/note.txt", "../../etc/passwd"} {
			rec := get(htmlPreviewPath + "/" + key + "/" + url.PathEscape(file))
			policy := rec.Header().Get("Content-Security-Policy")
			for _, want := range []string{"sandbox allow-scripts", "form-action 'none'", "frame-ancestors 'self'"} {
				if !strings.Contains(policy, want) {
					t.Errorf("%s below %s answers without %s: %q", file, key, want, policy)
				}
			}
			if strings.Contains(policy, "allow-same-origin") || strings.Contains(policy, "allow-top-navigation") {
				t.Errorf("the page reaches the cockpit: %q", policy)
			}
			if body := rec.Body.String(); strings.Contains(body, "secret words") || strings.Contains(body, "hello needle") {
				t.Errorf("%s below %s tells the file: %s", file, key, body)
			}
			if rec.Header().Get("Set-Cookie") != "" || rec.Header().Get("Location") != "" {
				t.Errorf("%s below %s answers with %v", file, key, rec.Header())
			}
		}
	}
}

func TestAPageLoadsWhatItIsMadeOfAndNothingElse(t *testing.T) {
	f := newAssistantFilesFixture(t)
	trustOwner(t, f.s, assistantKind.workspaceKey(f.assistant))
	for file, content := range map[string]string{
		"site/style.css": "p{}", "site/app.js": "1", "site/a b.png": "png", "site/.env": "KEY=1", "site/.git/x.js": "1",
		"site/data.json": "{}", "site/notes.md": "x", "site/server.go": "x", "CLAUDE.md": "memory",
	} {
		f.write(t, file, content)
	}
	outside := filepath.Join(t.TempDir(), "outside.js")
	if err := os.WriteFile(outside, []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"site/out.js": outside, "site/env.js": filepath.Join(f.workspace, "site/.env"), "site/ok.css": filepath.Join(f.workspace, "site/style.css")} {
		if err := os.Symlink(target, filepath.Join(f.workspace, link)); err != nil {
			t.Fatal(err)
		}
	}
	address := htmlAddress(t, f.get(f.base+"/html-preview"))
	if again := htmlAddress(t, f.get(f.base+"/html-preview")); again != address {
		t.Errorf("a second ask answers another key")
	}
	get := anybody(f.s)
	for file, cors := range map[string]string{"site/style.css": "", "site/app.js": "null", "site/a%20b.png": "", "site/ok.css": ""} {
		rec := get(address + file)
		if rec.Code != http.StatusOK || rec.Header().Get("Access-Control-Allow-Origin") != cors || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s answered %d %v", file, rec.Code, rec.Header())
		}
		if rec := get(htmlPreviewPath + "/-/" + file); rec.Code != http.StatusNotFound {
			t.Errorf("%s opened without a key: %d", file, rec.Code)
		}
	}
	for _, file := range []string{"site/.env", "site/.git/x.js", "site/data.json", "site/notes.md", "site/server.go", "CLAUDE.md", "site/out.js", "site/env.js", "site", "", "..%2f..%2findex.js", "assistant-files/note.txt"} {
		if rec := get(address + file); rec.Code != http.StatusNotFound || rec.Body.String() != "File not found." {
			t.Errorf("%q answered %d %q", file, rec.Code, rec.Body.String())
		}
	}
	if err := f.s.assistants.Delete(f.assistant); err != nil {
		t.Fatal(err)
	}
	if rec := get(address + "site/app.js"); rec.Code != http.StatusNotFound {
		t.Errorf("the files of a deleted assistant answered %d", rec.Code)
	}
}

func TestAnHTMLKeyEnds(t *testing.T) {
	var keys htmlKeys
	now := time.Now()
	key := htmlKey{root: editorRoot{Kind: projectKind, ID: "shop", Key: "shop"}}
	token := keys.give(key, now)
	if _, ok := keys.find(token, now.Add(htmlKeyLife-time.Second)); !ok {
		t.Fatal("the key ended early")
	}
	if _, ok := keys.find(token, now.Add(htmlKeyLife)); ok {
		t.Fatal("the key goes on")
	}
	link := key
	link.link = &share.Share{ID: "guest"}
	if keys.give(link, now) == token {
		t.Fatal("a guest got the owner's key")
	}
	if later := keys.give(key, now.Add(htmlKeyLife*3/4)); later == token {
		t.Fatal("a key near its end was given again")
	}
	keys.give(key, now.Add(3*htmlKeyLife))
	if len(keys.open) != 1 {
		t.Fatalf("%d keys are kept", len(keys.open))
	}
}

func TestAGuestsHTMLKeyEndsWithTheLink(t *testing.T) {
	f := newGuestFixture(t)
	g := guestRoutes{group: f.r.Group(sharePathPrefix+":token", f.s.openShare)}
	g.read(http.MethodGet, "/projects/:name/editor/html-preview", f.s.handleEditorHTMLPreview)
	get := anybody(f.s)
	if err := os.WriteFile(filepath.Join(f.root, "shop", "app.js"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.trust.Give(f.created.ID, "shop"); err != nil {
		t.Fatal(err)
	}
	address := htmlAddress(t, f.do(http.MethodGet, sharePathPrefix+f.token+"/projects/shop/editor/html-preview", "", nil))
	if strings.Contains(address, f.token) {
		t.Fatal("the page's address names the link's token")
	}
	if rec := f.do(http.MethodGet, sharePathPrefix+f.token+"/projects/blog/editor/html-preview", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("a project beside the link answered %d", rec.Code)
	}
	if rec := get(address + "app.js"); rec.Code != http.StatusOK {
		t.Fatalf("the script answered %d", rec.Code)
	}
	if err := f.s.shares.Revoke(f.created.ID); err != nil {
		t.Fatal(err)
	}
	if rec := get(address + "app.js"); rec.Code != http.StatusNotFound {
		t.Fatalf("after the revoke the script answered %d", rec.Code)
	}
}

func TestAGuestRunsThePagesOfItsAssistantAlone(t *testing.T) {
	sa := newSharedAssistant(t)
	link := sa.link(t, nil, sa.id)
	token := strings.TrimPrefix(link, sharePathPrefix)
	workspace := sa.s.workspace.Dir(sa.id)
	for name, target := range map[string]string{"ok.js": "", "claude.js": filepath.Join(workspace, "CLAUDE.md"), ".hidden.js": ""} {
		var err error
		if name = filepath.Join(workspace, assistant.FilesDirName, name); target == "" {
			err = os.WriteFile(name, []byte("1"), 0o600)
		} else if err = os.WriteFile(target, []byte("the memory"), 0o600); err == nil {
			err = os.Symlink(target, name)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	ask := func(method, id, route string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, link+"/assistants/"+id+"/editor"+route, nil)
		req.Header.Set("X-CSRF-Token", guestCSRF(token))
		return sa.guestSend(req)
	}
	trustOwner(t, sa.s, assistantKind.workspaceKey(sa.id))
	if rec := ask(http.MethodGet, sa.id, "/html-preview"); rec.Code != http.StatusForbidden {
		t.Fatalf("before the guest's yes the page answered %d", rec.Code)
	}
	for _, route := range []struct{ method, path string }{{http.MethodGet, "/html-preview"}, {http.MethodGet, "/trust"}, {http.MethodPost, "/trust"}} {
		if rec := ask(route.method, sa.other, route.path); rec.Code != http.StatusNotFound {
			t.Errorf("%s of another assistant answered %d", route.path, rec.Code)
		}
	}
	if rec := ask(http.MethodPost, sa.id, "/trust"); rec.Code != http.StatusOK {
		t.Fatalf("a guest without Write answers for the trust: %d %s", rec.Code, rec.Body.String())
	}
	get := anybody(sa.s)
	address := htmlAddress(t, ask(http.MethodGet, sa.id, "/html-preview"))
	for name, want := range map[string]int{"ok.js": http.StatusOK, "claude.js": http.StatusNotFound, ".hidden.js": http.StatusNotFound} {
		if rec := get(address + assistant.FilesDirName + "/" + name); rec.Code != want {
			t.Errorf("%s answered %d", name, rec.Code)
		}
	}
	for _, link := range sa.s.shares.List() {
		if err := sa.s.shares.Revoke(link.ID); err != nil {
			t.Fatal(err)
		}
	}
	if rec := get(address + assistant.FilesDirName + "/ok.js"); rec.Code != http.StatusNotFound {
		t.Fatalf("after the revoke the script answered %d", rec.Code)
	}
}
