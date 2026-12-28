package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/share"
)

func trustOwner(t *testing.T, s *Server, key string) {
	t.Helper()
	giveTrust(t, s, "", key)
}

func trustRouter(s *Server) *gin.Engine {
	r := gin.New()
	editor := r.Group("/projects/:name/editor")
	editor.GET("/html-preview", s.handleEditorHTMLPreview)
	editor.GET("/trust", s.handleTrust)
	editor.POST("/trust", s.handleTrustSave)
	return r
}

func askTrust(r *gin.Engine, method, name string, local bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/projects/"+name+"/editor/trust", nil)
	if local {
		req = req.WithContext(context.WithValue(req.Context(), localCallKey, true))
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestNoPageGetsItsFilesBeforeTheTrust(t *testing.T) {
	_, s := searchDraftServer(t)
	r := trustRouter(s)
	events, cancel := s.bus.Subscribe()
	defer cancel()
	if err := os.WriteFile(filepath.Join(s.projects.Root, "demo", "app.js"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	page := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/projects/demo/editor/html-preview", nil))
		return rec
	}
	if rec := page(); rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), htmlPreviewPath) {
		t.Fatalf("an untrusted project answered %d %s", rec.Code, rec.Body.String())
	}
	if rec := askTrust(r, http.MethodGet, "demo", false); rec.Body.String() != `{"trusted":false}` {
		t.Fatalf("the trust before the yes reads %s", rec.Body.String())
	}
	if rec := askTrust(r, http.MethodPost, "demo", false); rec.Code != http.StatusOK {
		t.Fatalf("the trust answered %d %s", rec.Code, rec.Body.String())
	}
	if ev := <-events; ev.Type != "trust" || ev.Data.(map[string]any)["project"] != "demo" {
		t.Fatalf("the trust says %+v", ev)
	}
	address := htmlAddress(t, page())
	get := anybody(s)
	if rec := get(address + "app.js"); rec.Code != http.StatusOK {
		t.Fatalf("a trusted script answered %d", rec.Code)
	}
	if rec := askTrust(r, http.MethodGet, "other", false); rec.Body.String() != `{"trusted":false}` {
		t.Fatalf("the trust covers another project: %s", rec.Body.String())
	}
	s.trust.Forget("demo")
	if rec := get(address + "app.js"); rec.Code != http.StatusNotFound {
		t.Fatalf("the script still answers %d once the trust went", rec.Code)
	}
}

func TestOnlyABrowserAnswersForTrust(t *testing.T) {
	_, s := searchDraftServer(t)
	r := trustRouter(s)
	if rec := askTrust(r, http.MethodPost, "demo", true); rec.Code != http.StatusForbidden || s.trust.Has("", "demo") {
		t.Errorf("a local call answered %d", rec.Code)
	}
	if rec := askTrust(r, http.MethodPost, "gone", false); rec.Code != http.StatusNotFound || s.trust.Has("", "gone") {
		t.Errorf("a project that is not there answered %d", rec.Code)
	}
	full := gin.New()
	s.registerRoutes(full)
	for _, base := range []string{"/projects/:name", "/assistants/:id", "/triggers/:id"} {
		if !slices.ContainsFunc(full.Routes(), func(route gin.RouteInfo) bool {
			return route.Method == http.MethodPost && route.Path == base+"/editor/trust"
		}) {
			t.Errorf("%s has no trust", base)
		}
	}
}

func TestTrustGoesWithItsProject(t *testing.T) {
	root := t.TempDir()
	projects := project.NewRepository(root, nil)
	s := deletionServer(t, t.TempDir(), projects)
	remove := map[string]func(p project.Project) error{
		"now":     s.removeProjectNow,
		"compose": func(p project.Project) error { s.deletes.start(p.Name, p.Path); return s.deleteProjectWithCompose(p) },
	}
	for name, drop := range remove {
		if _, err := projects.Create(name); err != nil {
			t.Fatal(err)
		}
		trustOwner(t, s, name)
		p, err := projects.FindByName(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := drop(p); err != nil {
			t.Fatal(err)
		}
		if s.trust.Has("", name) {
			t.Errorf("%s: a deleted project is still trusted", name)
		}
	}
}

func TestTheSweepTakesOnlyWhatIsGone(t *testing.T) {
	f := newGuestFixture(t)
	dir := t.TempDir()
	f.s.shares = share.NewStore(dir)
	link := func(name string) string {
		created, _, err := f.s.shares.Create(name, linkTo("shop"), time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return created.ID
	}
	standing, ended := link("Standing"), link("Ended")
	helper := assistantKind.workspaceKey("helper")
	answers := [][2]string{{"", "shop"}, {"", "outside"}, {"", helper}, {standing, "shop"}, {standing, "blog"}, {ended, "shop"}}
	expect := func(when string, kept ...bool) {
		t.Helper()
		for i, answer := range answers {
			if f.s.trust.Has(answer[0], answer[1]) != kept[i] {
				t.Errorf("%s: the answer of %q for %s, want %v", when, answer[0], answer[1], kept[i])
			}
		}
	}
	for _, answer := range answers {
		if _, err := f.s.trust.Give(answer[0], answer[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.s.shares.Revoke(ended); err != nil {
		t.Fatal(err)
	}
	projects := f.s.projects
	f.s.projects = project.NewRepository(t.TempDir(), nil)
	unread := filepath.Join(dir, "shares", strings.Repeat("a", 64)+".json")
	if err := os.WriteFile(unread, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.s.sweepTrust()
	expect("nothing could be read", true, true, true, true, true, true)
	f.s.projects = projects
	f.s.sweepTrust()
	expect("everything could be read", true, false, true, true, false, false)
}

func TestALinkAnswersForItselfAlone(t *testing.T) {
	f := newGuestFixture(t)
	f.s.bus = eventbus.New()
	g := guestRoutes{s: f.s, group: f.r.Group(sharePathPrefix+":token", f.s.openShare)}
	g.read(http.MethodGet, "/projects/:name/editor/html-preview", f.s.handleEditorHTMLPreview)
	g.read(http.MethodGet, "/projects/:name/editor/trust", f.s.handleTrust)
	g.own("/projects/:name/editor/trust", f.s.handleTrustSave)
	other, otherToken, err := f.s.shares.Create("Other", append(linkTo("shop"), linkTo("blog")...), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.root, "shop", "app.js"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	trusts := func(token, name string) bool {
		rec := f.do(http.MethodGet, sharePathPrefix+token+"/projects/"+name+"/editor/trust", "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("the trust answered %d", rec.Code)
		}
		return rec.Body.String() == `{"trusted":true}`
	}
	answer := func(token, name string, want int) {
		t.Helper()
		head := http.Header{"X-Csrf-Token": {guestCSRF(token)}}
		if rec := f.do(http.MethodPost, sharePathPrefix+token+"/projects/"+name+"/editor/trust", "", head); rec.Code != want {
			t.Fatalf("the answer for %s reads %d %s", name, rec.Code, rec.Body.String())
		}
	}
	page := func(token string) *httptest.ResponseRecorder {
		return f.do(http.MethodGet, sharePathPrefix+token+"/projects/shop/editor/html-preview", "", nil)
	}
	trustOwner(t, f.s, "shop")
	if trusts(f.token, "shop") || page(f.token).Code != http.StatusForbidden {
		t.Fatal("the owner's yes counts for a guest")
	}
	if rec := f.do(http.MethodPost, sharePathPrefix+f.token+"/projects/shop/editor/trust", "", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("an answer without the CSRF token reads %d", rec.Code)
	}
	answer(f.token, "blog", http.StatusNotFound)
	answer(f.token, "shop", http.StatusOK)
	answer(otherToken, "blog", http.StatusOK)
	if !trusts(f.token, "shop") || trusts(otherToken, "shop") || f.s.trust.Has("", "blog") {
		t.Fatal("a guest's yes counts for somebody else")
	}
	get := anybody(f.s)
	script := htmlAddress(t, page(f.token)) + "app.js"
	if rec := get(script); rec.Code != http.StatusOK {
		t.Fatalf("the guest's script answered %d", rec.Code)
	}
	answer(otherToken, "shop", http.StatusOK)
	if err := f.s.shares.Apply(other.ID, share.Change{Lifetime: 2 * time.Hour}); err != nil || !trusts(otherToken, "shop") {
		t.Fatalf("a longer lifetime took the trust: %v", err)
	}
	f.s.trust.Forget("blog")
	if f.s.trust.Has(other.ID, "blog") {
		t.Fatal("a deleted project is still trusted by a link")
	}
}
