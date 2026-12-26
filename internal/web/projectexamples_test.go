package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/web/render"
)

func TestTheEmptyProjectsPageMakesThePartyPageAtOnce(t *testing.T) {
	root := filepath.Join(t.TempDir(), "projects")
	projects := project.NewRepository(root, nil)
	s, raw := ownerPages(t, projects)
	t.Setenv("HOME", t.TempDir())
	get := func(path string) string { return raw(http.MethodGet, path, "", "").Body.String() }
	post := func() *httptest.ResponseRecorder {
		return raw(http.MethodPost, "/projects/new", "application/x-www-form-urlencoded", "")
	}
	offers := func(page string) bool {
		if at := strings.Index(page, "<dc-project-list"); at >= 0 {
			page = page[at:]
		}
		return strings.Count(page, "data-example") == 1 && strings.Contains(page, `<form method="post" action="/projects/new"`) &&
			strings.Contains(page, `name="csrf_token"`)
	}
	page := get("/projects")
	if !offers(page) || !strings.Contains(page, "Creates the project party-page.") || !strings.Contains(page, `href="/projects/new" class="btn btn-primary"`) {
		t.Error("the empty page does not offer it beside Create project")
	}
	if strings.Count(page, `data-region="slot-projects-empty-actions"`) != 1 {
		t.Error("the plugins' slot does not stand on the page once")
	}
	if !offers(get("/ctx/projects?path=/projects")) {
		t.Error("the phone's sheet does not offer it")
	}
	if form := get("/projects/new"); strings.Contains(form, "party-page") {
		t.Error("the create form knows the example")
	}

	if err := os.WriteFile(filepath.Join(root, "party-page"), []byte("kept"), 0o644); err != nil {
		t.Fatal(err)
	}
	taken := "The name party-page is already taken."
	if page := get("/projects"); !strings.Contains(page, taken) || strings.Contains(page, "Creates the project") {
		t.Error("the page does not say that the name is taken")
	}
	if answer := post(); answer.Code != http.StatusBadRequest || strings.Count(answer.Body.String(), taken) < 3 || !offers(answer.Body.String()) {
		t.Errorf("a taken name answered %d %s", answer.Code, answer.Body.String())
	}
	if err := os.Remove(filepath.Join(root, "party-page")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if answer := post(); answer.Code != http.StatusSeeOther || answer.Header().Get("Location") != "/projects#project-party-page" {
			t.Fatalf("the example answered %d %s", answer.Code, answer.Header().Get("Location"))
		}
	}
	if list := projects.List(); len(list) != 1 || !list[0].GitRepo {
		t.Fatalf("the projects are %+v", list)
	}
	if strings.Contains(get("/projects")+get("/ctx/projects?path=/projects"), "data-example") {
		t.Error("the example stays beside a project")
	}
	s.deletes.start(project.PartyPage, filepath.Join(root, project.PartyPage))
	if answer := post(); answer.Code != http.StatusBadRequest || !strings.Contains(answer.Body.String(), "being deleted") {
		t.Errorf("a project being deleted answered %d", answer.Code)
	}
}

func TestAGuestMakesNoProjectExample(t *testing.T) {
	f := newGuestFixture(t)
	data := render.ProjectsListData{Page: render.Page{Access: render.Access{Guest: true, Base: "/share/x"}}, Examples: []render.Example{{Name: "Some example"}}}
	for _, name := range []string{"projects_list.gohtml", "ctx_projects.gohtml"} {
		rec := httptest.NewRecorder()
		if err := render.HTMLTemplate(func(p string) string { return p }, "test", "test", nil, nil).ExecuteTemplate(rec, name, data); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(rec.Body.String(), "data-example") {
			t.Errorf("a guest's %s offers an example", name)
		}
	}
	if !neverForGuest("/projects/new") || guestMayRead(http.MethodPost, "/projects/new") {
		t.Error("a link reaches the example")
	}
	if rec := f.do(http.MethodPost, sharePathPrefix+f.token+"/projects/new", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("the example under a link answered %d", rec.Code)
	}
}

func TestAWorktreeStartsFromANewPartyPageAtOnce(t *testing.T) {
	root := t.TempDir()
	s, raw := ownerPages(t, worktreeProjects(t, root))
	s.gitWrites = newGitWrites()
	t.Setenv("HOME", t.TempDir())
	if _, err := s.exampleProject(t.Context()); err != nil {
		t.Fatal(err)
	}
	worktreeGit(t, filepath.Join(root, "party-page"), "diff", "--exit-code", "HEAD")
	form := raw(http.MethodGet, "/projects/new?create=worktree%3Aparty-page", "", "").Body.String()
	if !strings.Contains(form, `name="start" value="main"`) {
		t.Error("the form offers no new branch from main")
	}
	fork := url.Values{"create": {"worktree:party-page"}, "project_name": {"party-page-rsvp"}, "branch_mode": {"new"}, "new_branch": {"rsvp"}, "start": {"main"}}
	if answer := raw(http.MethodPost, "/projects?modal=1", "application/x-www-form-urlencoded", fork.Encode()); answer.Code != http.StatusOK {
		t.Fatalf("the worktree answered %d %s", answer.Code, answer.Body.String())
	}
	for _, file := range []string{"compose.yaml", "public/index.html"} {
		if _, err := os.Stat(filepath.Join(root, "party-page-rsvp", file)); err != nil {
			t.Errorf("the worktree misses %s: %v", file, err)
		}
	}
}

func TestWithoutGitThePartyPageIsAPlainProject(t *testing.T) {
	root := t.TempDir()
	s, _ := ownerPages(t, worktreeProjects(t, root))
	t.Setenv("PATH", t.TempDir())
	p, err := s.exampleProject(t.Context())
	if err != nil || p.GitRepo {
		t.Fatalf("exampleProject answered %+v %v", p, err)
	}
	entries, err := os.ReadDir(p.Path)
	if err != nil || len(entries) != 2 {
		t.Errorf("the project holds %v %v", entries, err)
	}
	if note := s.exampleProjectNote(t.Context()); note != "Uses the project party-page." {
		t.Errorf("the example then says %q", note)
	}
	if again, err := s.exampleProject(t.Context()); err != nil || again.Path != p.Path {
		t.Errorf("a second call answered %+v %v", again, err)
	}
}
