package render

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/forge"
	"github.com/marein/dev-cockpit/internal/forge/github"
	"github.com/marein/dev-cockpit/internal/forge/gitlab"
	"github.com/marein/dev-cockpit/internal/gitfacts"
	"github.com/marein/dev-cockpit/internal/pluginhost"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/plugin"
)

// renderProjects executes the real projects list with one row.
func renderProjects(t *testing.T, data ProjectsListData) string {
	t.Helper()
	tmpl := HTMLTemplate(func(p string) string { return p }, "test", "test", nil, nil)
	var out strings.Builder
	if err := tmpl.ExecuteTemplate(&out, "projects_list.gohtml", data); err != nil {
		t.Fatalf("render projects list: %v", err)
	}
	return out.String()
}

func projectsData(deleting map[string]ProjectDelete) ProjectsListData {
	return ProjectsListData{
		Page:     Page{Title: "Projects"},
		Projects: []project.Project{{Name: "app", Path: "/tmp/app", Label: "app"}},
		Deleting: deleting,
	}
}

// A container is a runner too: a project whose only sign of life is one still
// sorts with the active ones.
func TestProjectRowCountsARunningContainerAsActive(t *testing.T) {
	data := projectsData(nil)
	data.Projects[0].ContainersRunning = true
	if !strings.Contains(renderProjects(t, data), `data-project-active="true"`) {
		t.Fatal("a project with a running container is not marked active")
	}
}

// A deletion that runs past its request takes the row's actions: nothing there
// can be pressed twice, and the row says what it is doing instead.
func TestProjectRowSaysItIsBeingDeleted(t *testing.T) {
	out := renderProjects(t, projectsData(map[string]ProjectDelete{"app": {Running: true}}))
	if !strings.Contains(out, "data-project-deleting") || !strings.Contains(out, "Deleting") {
		t.Fatal("the row does not say it is being deleted")
	}
	for _, gone := range []string{`action="/projects/delete"`, "/projects/app/editor", "/coders/new?project=app"} {
		if strings.Contains(out, gone) {
			t.Fatalf("a working row still offers %q", gone)
		}
	}
}

// The failure has nobody left to flash it, the request it belonged to is long
// answered, so it stands on the row until the next attempt.
func TestProjectRowKeepsTheDeleteFailure(t *testing.T) {
	out := renderProjects(t, projectsData(map[string]ProjectDelete{"app": {Failed: "permission denied"}}))
	if !strings.Contains(out, "permission denied") || !strings.Contains(out, "alert-danger") {
		t.Fatal("the failed deletion is not on the row")
	}
	if !strings.Contains(out, `action="/projects/delete"`) {
		t.Fatal("a failed deletion did not give the row its actions back")
	}
	if strings.Contains(out, "data-project-deleting") {
		t.Fatal("a finished deletion still reads as working")
	}
}

func TestDeleteWorktreeNote(t *testing.T) {
	p := project.Project{Name: "main", Path: "/p/main", GitWorktrees: []project.WorktreeRef{
		{Path: "/p/a", Project: "a"},
		{Path: "/p/b", Project: "b"},
		{Path: "/tmp/c"},
		{Path: "/p/main/.worktrees/d"},
	}}
	want := `The projects "a" and "b" are deleted too, because they are worktrees of this one. The worktree at /tmp/c loses its repository.`
	if got := DeleteWorktreeNote(p); got != want {
		t.Errorf("note = %q, want %q", got, want)
	}
	single := project.Project{Name: "main", Path: "/p/main", GitWorktrees: []project.WorktreeRef{{Path: "/p/a", Project: "a"}}}
	if got := DeleteWorktreeNote(single); got != `The project "a" is deleted too, because it is a worktree of this one.` {
		t.Errorf("note = %q", got)
	}
	if got := DeleteWorktreeNote(project.Project{Name: "plain"}); got != "" {
		t.Errorf("note for a project without worktrees = %q, want empty", got)
	}
}

// The confirm of a main with worktree projects names what goes with it.
func TestProjectRowDeleteConfirmNamesWorktrees(t *testing.T) {
	data := projectsData(nil)
	data.Projects[0].GitWorktrees = []project.WorktreeRef{{Path: "/tmp/app-feature", Project: "app-feature"}}
	out := renderProjects(t, data)
	if !strings.Contains(out, "The project &#34;app-feature&#34; is deleted too, because it is a worktree of this one.") {
		t.Fatalf("the delete confirm does not name the worktree:\n%s", out)
	}
}

// Nothing going on is the ordinary case: no deletion state, the ordinary row.
func TestProjectRowWithoutDeletion(t *testing.T) {
	out := renderProjects(t, projectsData(nil))
	if strings.Contains(out, "data-project-deleting") || strings.Contains(out, "alert-danger") {
		t.Fatal("an untouched row renders deletion state")
	}
	if !strings.Contains(out, `action="/projects/delete"`) {
		t.Fatal("the row lost its delete form")
	}
}

// A worktree row shows where it comes from instead of the origin: the origin
// lives in the main's config, so it is the same url the main's row already
// carries. The main's name goes into the row's filter data as well, so
// filtering for a main finds the worktrees that belong to it.
func TestWorktreeRowCarriesItsMainInsteadOfTheOrigin(t *testing.T) {
	data := projectsData(nil)
	p := &data.Projects[0]
	p.GitRepo, p.GitBranch = true, "feature-a"
	p.GitOrigin, p.GitOriginURL = "github.com/marein/app", "https://github.com/marein/app"
	p.GitWorktree, p.GitWorktreeOf, p.GitWorktreeMain = true, "app-main", "/tmp/app-main"
	out := renderProjects(t, data)
	if !strings.Contains(out, `data-project-worktree-of="app-main"`) {
		t.Fatal("the row does not name its main for the filter")
	}
	if !strings.Contains(out, "/projects#project-app-main") {
		t.Fatal("the row does not link to its main")
	}
	if strings.Contains(out, "https://github.com/marein/app") {
		t.Fatal("the worktree row repeats the origin of its main")
	}

	p.GitWorktree, p.GitWorktreeOf, p.GitWorktreeMain = false, "", ""
	data.Forges = map[string]forge.Binding{"app": {Host: github.Builtin(), Path: "marein/app"}}
	out = renderProjects(t, data)
	if strings.Contains(out, "data-project-worktree-of") || strings.Contains(out, "data-project-worktree") {
		t.Fatal("a plain repository renders worktree state")
	}
	if !strings.Contains(out, "https://github.com/marein/app") {
		t.Fatal("a plain repository lost its origin")
	}
	if !strings.Contains(out, "ti-brand-github") {
		t.Fatal("the origin link carries no icon")
	}
}

// The origin wears the brand of the forge it binds to and leads to the
// repository's page there, also when the origin names an alias host or a
// host the user added under a path of its own. An origin on a host no forge
// is known on keeps the globe and the address read off its url.
func TestOriginRowAsksTheForge(t *testing.T) {
	forges := forge.Hosts{github.Builtin(), gitlab.Builtin(), {ID: "self", Kind: gitlab.Kind, WebURL: "https://git.example.com/gitlab", Aliases: []string{"gl"}}}
	cases := []struct{ origin, icon, url string }{
		{"git@github.com:marein/app.git", "ti-brand-github", "https://github.com/marein/app"},
		{"ssh://git@ssh.github.com:443/marein/app.git", "ti-brand-github", "https://github.com/marein/app"},
		{"https://user@gitlab.com/team/sub/app.git", "ti-brand-gitlab", "https://gitlab.com/team/sub/app"},
		{"https://git.example.com/gitlab/team/app.git", "ti-brand-gitlab", "https://git.example.com/gitlab/team/app"},
		{"gl:team/app.git", "ti-brand-gitlab", "https://git.example.com/gitlab/team/app"},
		{"git@gitlab.example.com:team/app.git", "ti-world", "https://gitlab.example.com/team/app"},
		{"git@bitbucket.org:team/app.git", "ti-world", "https://bitbucket.org/team/app"},
		{"/srv/git/app.git", "ti-world", ""},
	}
	for _, c := range cases {
		data := projectsData(nil)
		p := &data.Projects[0]
		p.GitRepo, p.GitOriginRaw = true, c.origin
		p.GitOrigin, p.GitOriginURL = gitfacts.OriginName(c.origin), gitfacts.OriginWebURL(c.origin)
		if b, ok := forges.Resolve(c.origin); ok {
			data.Forges = map[string]forge.Binding{"app": b}
		}
		row := data.Rows()[0]
		if row.OriginIcon() != c.icon || row.OriginURL() != c.url {
			t.Errorf("%q: icon %q, url %q, want %q, %q", c.origin, row.OriginIcon(), row.OriginURL(), c.icon, c.url)
		}
		out := renderProjects(t, data)
		if !strings.Contains(out, "ti "+c.icon+" icon icon-xs") {
			t.Errorf("%q: the row does not wear %s", c.origin, c.icon)
		}
		if c.url != "" && !strings.Contains(out, `href="`+c.url+`"`) {
			t.Errorf("%q: the row does not link %s", c.origin, c.url)
		}
	}
	row := ProjectRow{Forge: &forge.Binding{Host: forge.Host{Kind: forge.Kind{ID: "plain"}, WebURL: "https://git.example.com"}, Path: "team/app"}}
	if row.OriginIcon() != "ti-world" {
		t.Errorf("a forge without a brand wears %q, want the globe", row.OriginIcon())
	}
}

// A repository without an origin that is bound by hand names the repository
// it is bound to, with the brand and the link, and without a binding it
// names nothing.
func TestABindingWithoutOriginNamesItsRepository(t *testing.T) {
	data := projectsData(nil)
	data.Projects[0].GitRepo = true
	if out := renderProjects(t, data); strings.Contains(out, "data-project-origin") {
		t.Fatal("a repository without origin and binding names one")
	}
	data.Forges = map[string]forge.Binding{"app": {Host: forge.Host{ID: "self", Kind: gitlab.Kind, WebURL: "http://git.example.com:8080/gitlab"}, Path: "team/app"}}
	want := `<a href="http://git.example.com:8080/gitlab/team/app" target="_blank" rel="noopener" class="link-secondary small text-decoration-none text-break" data-project-origin><i class="ti ti-brand-gitlab icon icon-xs" aria-hidden="true"></i> git.example.com:8080/gitlab/team/app</a>`
	if out := renderProjects(t, data); !strings.Contains(out, want) {
		t.Fatalf("the row does not name the repository it is bound to:\n%s", out)
	}
}

// renderProjectNew executes the real create form.
func renderProjectNew(t *testing.T, data ProjectNewData) string {
	t.Helper()
	tmpl := HTMLTemplate(func(p string) string { return p }, "test", "test", nil, nil)
	var out strings.Builder
	if err := tmpl.ExecuteTemplate(&out, "projects_new.gohtml", data); err != nil {
		t.Fatalf("render create form: %v", err)
	}
	return out.String()
}

func worktreeFormData() ProjectNewData {
	return ProjectNewData{
		Page:         Page{Title: "New Project"},
		Sources:      []ProjectOption{{Name: "app", Active: true, LastUsedUnix: 42}, {Name: "other"}},
		Create:       WorktreeChoice("app"),
		Source:       "app",
		SourceBranch: "master",
		Branches: []BranchChoice{
			{Ref: "master", Name: "master", Taken: "app", Head: true},
			{Ref: "feature", Name: "feature"},
			{Ref: "origin/shared", Name: "shared", Remote: true},
		},
	}
}

// Without a source the form is the plain create it has always been.
func TestCreateFormWithoutASourceOffersNoBranches(t *testing.T) {
	out := renderProjectNew(t, ProjectNewData{Page: Page{Title: "New Project"}, Sources: []ProjectOption{{Name: "app"}}})
	if strings.Contains(out, "data-branch-block") || strings.Contains(out, "branch_mode") {
		t.Fatal("the plain create renders branch fields")
	}
	if !strings.Contains(out, `<option value=""selected>An empty project</option>`) && !strings.Contains(out, `<option value="" selected>An empty project</option>`) {
		t.Fatalf("the source select does not stand on the empty project:\n%s", out)
	}
	if !strings.Contains(out, `name="project_name"`) {
		t.Fatal("the form lost its name field")
	}
}

// The source select is a project listing like every other one: the option
// reads as the project it names, so typing in the select finds it, and it
// carries what the shared sort compares.
func TestCreateFormSourcesReadAsProjectsAndCanBeSorted(t *testing.T) {
	out := renderProjectNew(t, worktreeFormData())
	if !strings.Contains(out, `data-project-name="app" data-project-active="true" data-project-used="42">app (new worktree)</option>`) {
		t.Fatalf("the source option does not carry the sort marks:\n%s", out)
	}
	if !strings.Contains(out, "<dc-project-select") {
		t.Fatal("the source select is not the shared one")
	}
	if strings.Contains(out, "A worktree of") {
		t.Fatal("the option still reads as a sentence instead of a project")
	}
	if !strings.Contains(out, `value="`+WorktreeChoice("app")+`" selected`) {
		t.Fatalf("the picked source is not the selected option:\n%s", out)
	}
}

// The three kinds the one select carries, and a choice that survives the way
// back into the form it came from.
func TestCreateFormOffersTheThreeKinds(t *testing.T) {
	out := renderProjectNew(t, ProjectNewData{Page: Page{Title: "New Project"}, Sources: []ProjectOption{{Name: "app"}}})
	if !strings.Contains(out, `<option value="" selected>An empty project</option>`) {
		t.Fatalf("the empty project is not the default:\n%s", out)
	}
	if !strings.Contains(out, `<option value="`+CreateClone+`">An existing repository</option>`) {
		t.Fatalf("the clone is not offered:\n%s", out)
	}
	if !strings.Contains(out, `value="`+WorktreeChoice("app")+`"`) {
		t.Fatal("the project is not offered as a worktree")
	}

	clone := renderProjectNew(t, ProjectNewData{Page: Page{Title: "New Project"}, Create: CreateClone, Sources: []ProjectOption{{Name: "app"}}})
	if !strings.Contains(clone, `<option value="`+CreateClone+`" selected>`) {
		t.Fatal("the clone choice does not come back selected")
	}
	if !strings.Contains(clone, `name="clone_url"`) || !strings.Contains(clone, "data-clone-url") {
		t.Fatalf("the clone asks for no url:\n%s", clone)
	}
	if strings.Contains(clone, "data-branch-block") {
		t.Fatal("a clone renders branch fields")
	}
	if strings.Contains(clone, "<dc-repo-search") || strings.Contains(clone, "From ") {
		t.Fatal("a form without the forges searches them")
	}
	forges := []RepositoryForge{{Choice: CreateForge + "github.com", ID: "github.com", Label: "GitHub"}, {Choice: CreateForge + "x1", ID: "x1", Label: "git.example.com"}}
	offered := renderProjectNew(t, ProjectNewData{Page: Page{Title: "New Project"}, Create: CreateClone, Forges: forges, Sources: []ProjectOption{{Name: "app"}}})
	if !strings.Contains(offered, `An existing repository</option>
        <option value="forge:github.com">From GitHub</option><option value="forge:x1">From git.example.com</option>
        <option value="worktree:app"`) || strings.Contains(offered, "<dc-repo-search") {
		t.Fatalf("the forges are not offered after the address:\n%s", offered)
	}
	search := renderProjectNew(t, ProjectNewData{Page: Page{Title: "New Project"}, Create: CreateForge + "x1", Forges: forges, Forge: &forges[1], Repository: "a/b", Fill: ProjectNewFill{CloneURL: "git@git.example.com:a/b.git"}})
	for _, want := range []string{
		`<option value="forge:x1" selected>From git.example.com</option>`,
		`<dc-repo-search class="d-block dropdown" data-repo-host="x1">`,
		`<input type="hidden" name="clone_url" value="git@git.example.com:a/b.git" data-clone-url data-repo-value data-repo-path="a/b">`,
		`id="repository" value="a/b" required maxlength="100" autofocus`,
		`role="combobox" aria-expanded="false" aria-autocomplete="list"`,
		`data-repo-menu`, `data-repo-list`,
		`<div class="form-hint text-break" data-repo-address-line>Clones from <span data-repo-address>git@git.example.com:a/b.git</span></div>`,
	} {
		if !strings.Contains(search, want) {
			t.Fatalf("the search lacks %s:\n%s", want, search)
		}
	}
	if strings.Contains(search, `id="clone_url"`) {
		t.Fatal("the search shape holds the address field too")
	}
	if fresh := renderProjectNew(t, ProjectNewData{Page: Page{Title: "New Project"}, Create: CreateForge + "x1", Forges: forges, Forge: &forges[1]}); !strings.Contains(fresh, `data-repo-address-line hidden>`) {
		t.Fatal("an empty pick names an address")
	}
	if ForgeHostID(CreateForge+"x1") != "x1" || ForgeHostID(CreateClone) != "" || ForgeHostID(WorktreeChoice("forge:x")) != "" {
		t.Fatal("ForgeHostID")
	}
}

func TestWorktreeChoiceRoundTrip(t *testing.T) {
	if got := WorktreeSource(WorktreeChoice("app")); got != "app" {
		t.Fatalf("the choice does not name its project: %q", got)
	}
	// A project may carry the name of a kind, which is what the prefix is for.
	if got := WorktreeSource(WorktreeChoice(CreateClone)); got != CreateClone {
		t.Fatalf("a project named like a kind is lost: %q", got)
	}
	for _, choice := range []string{"", CreateClone, "app"} {
		if got := WorktreeSource(choice); got != "" {
			t.Fatalf("%q reads as a source: %q", choice, got)
		}
	}
}

// The two branch fields are autocompletes over the source repository, not
// lists the page was rendered with: the form carries the picked value in a
// hidden field, the visible one is the query, and the rows come from the
// server round by round. What it does render is where the pickers open: the
// first free branch, never a taken one.
func TestCreateFormRendersTheBranchPickers(t *testing.T) {
	out := renderProjectNew(t, worktreeFormData())
	if strings.Contains(out, "<option value=\"feature\"") || strings.Contains(out, "On a remote") {
		t.Fatalf("the branches are still rendered into the page:\n%s", out)
	}
	if !strings.Contains(out, `data-branch-picker="branch" data-branch-source="app" data-branch-marks-taken="true"`) {
		t.Fatalf("the checkout field is no picker:\n%s", out)
	}
	if !strings.Contains(out, `name="branch" value="feature" data-branch-value data-branch-name="feature"`) {
		t.Fatalf("the form does not post the first free branch:\n%s", out)
	}
	if !strings.Contains(out, `data-branch-picker="start"`) || !strings.Contains(out, `name="start" value="master" data-branch-value data-branch-name="master" disabled`) {
		t.Fatalf("the starting point is no picker on the source's own branch:\n%s", out)
	}
	// No prose in the form: what the rows and the labels say is what there is.
	if strings.Contains(out, "form-hint") {
		t.Fatalf("the form still explains itself in paragraphs:\n%s", out)
	}
	// The two modes are one select, the same control the create choice above
	// them is, and the names the POST carries are unchanged.
	if !strings.Contains(out, `<select class="form-select" id="branch_mode" name="branch_mode" data-branch-mode>`) {
		t.Fatalf("the branch mode is no select:\n%s", out)
	}
	if strings.Contains(out, "form-selectgroup") {
		t.Fatalf("the branch mode is still a radio group:\n%s", out)
	}
	if !strings.Contains(out, `<option value="existing" selected>Existing branch</option>`) {
		t.Fatalf("the form does not open on the existing branch:\n%s", out)
	}
	// The name field is the name and nothing else: no paragraph under it and no
	// path in front of it either.
	if !strings.Contains(out, `<input class="form-control" id="project_name" name="project_name"`) {
		t.Fatalf("the name field is not a plain field:\n%s", out)
	}
	if strings.Contains(out, "input-group") {
		t.Fatalf("the name field carries a directory prefix:\n%s", out)
	}
}

// The resync belongs to the list it changes, so it is a row of each picker's
// menu: its head, outside the part that scrolls, and there whether anything
// matched or not. Both fields get one, and the plain create gets none.
func TestCreateFormOffersTheResyncInsideBothPickers(t *testing.T) {
	out := renderProjectNew(t, worktreeFormData())
	if got := strings.Count(out, "data-branch-resync>"); got != 2 {
		t.Fatalf("the pickers carry %d resync rows, want one each:\n%s", got, out)
	}
	if got := strings.Count(out, `data-branch-source="app"`); got != 2 {
		t.Fatalf("a picker does not know the project it fetches:\n%s", out)
	}
	// The hits scroll, the row above them does not: only the list inside the
	// menu is the scrolling box, so the row keeps its place however far
	// somebody scrolled.
	if got := strings.Count(out, `class="overflow-auto" style="max-height: min(14rem, 40vh)" data-branch-list`); got != 2 {
		t.Fatalf("the hits and the resync scroll together:\n%s", out)
	}
	// It is the head of the menu, so it stands before the hits in both.
	for _, menu := range strings.Split(out, "data-branch-menu>")[1:] {
		row := strings.Index(menu, "data-branch-resync>")
		list := strings.Index(menu, "data-branch-list")
		if row < 0 || list < 0 || row > list {
			t.Fatalf("the resync does not head its menu (row %d, list %d):\n%s", row, list, out)
		}
	}
	// The running state is the icon turning, so the row carries the icon it
	// spins and nothing that only exists while it runs: a node swapped in for
	// the busy state brings a box of its own and moves the rows below it.
	if !strings.Contains(out, `data-branch-resync-icon`) || strings.Contains(out, "spinner-border") {
		t.Fatalf("the resync has no icon to turn, or still swaps a spinner in:\n%s", out)
	}
	if !strings.Contains(out, "data-branch-fetched") {
		t.Fatalf("the resync does not say when it last fetched:\n%s", out)
	}
	// Nothing outside the menus explains the connection any more, the row is
	// the connection.
	if strings.Contains(out, "Resync fetches the remotes") {
		t.Fatalf("the form still explains the resync in prose:\n%s", out)
	}
	plain := renderProjectNew(t, ProjectNewData{Page: Page{Title: "New Project"}, Sources: []ProjectOption{{Name: "app"}}})
	if strings.Contains(plain, "data-branch-resync") {
		t.Fatal("the plain create renders a resync")
	}
}

// A new branch starts where the source project stands, except when standing
// there only means standing behind: a head that has fallen behind its upstream
// and holds nothing of its own starts at the upstream instead, because that is
// the same history further along. The moment the head is ahead or has
// diverged, its own commits exist nowhere else and it keeps the start, or
// branching would drop them without a word.
func TestDefaultStartLeavesAHeadThatOnlyFellBehind(t *testing.T) {
	behind := func(ahead, behindBy int, upstream string) ProjectNewData {
		return ProjectNewData{Branches: []BranchChoice{
			{Ref: "master", Name: "master", Head: true, Upstream: upstream, Ahead: ahead, Behind: behindBy},
			{Ref: "origin/master", Name: "master", Remote: true},
		}}
	}
	for _, c := range []struct {
		why  string
		data ProjectNewData
		want string
	}{
		{"purely behind starts at the upstream", behind(0, 3, "origin/master"), "origin/master"},
		{"level stays on the branch", behind(0, 0, "origin/master"), "master"},
		{"ahead keeps its own commits", behind(2, 0, "origin/master"), "master"},
		{"diverged keeps its own commits", behind(2, 3, "origin/master"), "master"},
		{"no upstream, nothing to compare", behind(0, 0, ""), "master"},
	} {
		if got := c.data.DefaultStart(); got != c.want {
			t.Errorf("%s: DefaultStart() = %q, want %q", c.why, got, c.want)
		}
	}

	// What somebody already typed outranks all of it, a refused create comes
	// back on the start it was refused with.
	filled := behind(0, 3, "origin/master")
	filled.Fill = ProjectNewFill{Start: "master"}
	if got := filled.DefaultStart(); got != "master" {
		t.Fatalf("the refused form did not come back on its own start: %q", got)
	}
}

// The ordinary state of a project with one branch: it stands in the project
// itself, so there is nothing to check out and the form opens on the new
// branch instead of on a list where everything is refused.
func TestCreateFormOpensOnANewBranchWhenEveryBranchIsTaken(t *testing.T) {
	data := worktreeFormData()
	data.Branches = []BranchChoice{{Ref: "master", Name: "master", Taken: "app", Head: true}}
	out := renderProjectNew(t, data)
	if !strings.Contains(out, `<option value="new" selected>New branch</option>`) {
		t.Fatalf("the form does not open on the new branch:\n%s", out)
	}
	// A select that offers a half with nothing behind it leads into an empty
	// list, so that half is closed while every branch stands somewhere.
	if !strings.Contains(out, `<option value="existing" disabled>Existing branch</option>`) {
		t.Fatalf("the existing branch can be picked with nothing to check out:\n%s", out)
	}
	if !strings.Contains(out, `<div class="mb-3" data-branch-block="existing" hidden>`) {
		t.Fatal("the branch list is not put away")
	}
	if !strings.Contains(out, `id="start"`) || !strings.Contains(out, `name="start" value="master" data-branch-value`) {
		t.Fatalf("the new branch does not start at the source's own branch:\n%s", out)
	}
}

// A refused create comes back as the form it was: everything that was typed
// stands in it again, and a branch that is taken meanwhile is not picked
// again just because it was picked before.
func TestCreateFormComesBackFilled(t *testing.T) {
	data := worktreeFormData()
	data.Fill = ProjectNewFill{Name: "app-wip", Mode: "new", NewBranch: "wip/one", Start: "origin/shared"}
	out := renderProjectNew(t, data)
	if !strings.Contains(out, `value="app-wip"`) {
		t.Fatalf("the name is gone:\n%s", out)
	}
	if !strings.Contains(out, `value="wip/one"`) {
		t.Fatalf("the typed branch is gone:\n%s", out)
	}
	if !strings.Contains(out, `<option value="new" selected>New branch</option>`) {
		t.Fatal("the form came back on the other branch mode")
	}
	if !strings.Contains(out, `name="start" value="origin/shared" data-branch-value`) {
		t.Fatalf("the starting point is gone:\n%s", out)
	}

	clone := renderProjectNew(t, ProjectNewData{Page: Page{Title: "New Project"}, Create: CreateClone, Fill: ProjectNewFill{Name: "thing", CloneURL: "https://example.com/thing.git"}})
	if !strings.Contains(clone, `value="https://example.com/thing.git"`) || !strings.Contains(clone, `value="thing"`) {
		t.Fatalf("the clone form came back empty:\n%s", clone)
	}

	taken := worktreeFormData()
	taken.Fill = ProjectNewFill{Mode: "existing", Branch: "master"}
	if out := renderProjectNew(t, taken); !strings.Contains(out, `name="branch" value="feature"`) {
		t.Fatalf("a branch that is taken meanwhile was picked again:\n%s", out)
	}
}

// A repository without a single commit has nothing a worktree could stand on,
// and the form says so instead of offering a button that only fails.
func TestCreateFormSaysWhenTheSourceHasNoBranch(t *testing.T) {
	data := worktreeFormData()
	data.Branches = nil
	out := renderProjectNew(t, data)
	if !strings.Contains(out, "has no branch yet") {
		t.Fatalf("the empty repository is not explained:\n%s", out)
	}
	if !strings.Contains(out, `<button type="submit" class="btn btn-primary" disabled>`) {
		t.Fatalf("the create button is still offered:\n%s", out)
	}
}

// The git button stands on every repository row and leads where the server
// says: the create form with this project as the source only on a main
// repository, the editor's two views on every repository, and nothing at all
// on a plain directory.
func TestProjectRowCarriesTheGitMenuOnARepository(t *testing.T) {
	data := projectsData(nil)
	data.Projects[0].GitRepo = true
	data.Projects[0].GitBranch = "master"
	out := renderProjects(t, data)
	for _, want := range []string{
		`data-git-project-menu`,
		`data-git-worktree="/projects/new?create=worktree%3Aapp"`,
		`data-git-commit="/projects/app/editor?view=commit"`,
		`data-git-compare="/projects/app/editor?view=compare"`,
		`data-git-fetch="/projects/app/fetch"`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("the repository row lacks %s:\n%s", want, out)
		}
	}

	data.Projects[0].GitWorktree = true
	data.Projects[0].GitWorktreeOf = "main"
	out = renderProjects(t, data)
	if !strings.Contains(out, "data-git-project-menu") || strings.Contains(out, "data-git-worktree=") {
		t.Fatal("a worktree row must carry the menu without the worktree entry")
	}

	if out := renderProjects(t, projectsData(nil)); strings.Contains(out, "data-git-project-menu") || strings.Contains(out, "/fetch") {
		t.Fatal("a plain directory carries a git menu")
	}
}

func groupedProjectsData() ProjectsListData {
	return ProjectsListData{
		Page: Page{Title: "Projects"},
		Projects: []project.Project{
			{Name: "app-feature", Path: "/p/app-feature", Label: "app-feature", GitRepo: true, GitWorktree: true, GitWorktreeOf: "app", GitWorktreeMain: "/p/app"},
			{Name: "app", Path: "/p/app", Label: "app", GitRepo: true},
			{Name: "lib", Path: "/p/lib", Label: "lib", GitRepo: true},
			{Name: "stray", Path: "/p/stray", Label: "stray", GitRepo: true, GitWorktree: true, GitWorktreeMain: "/elsewhere/main"},
			{Name: "zed", Path: "/p/zed", Label: "zed", GitRepo: true},
			{Name: "app-fix", Path: "/p/app-fix", Label: "app-fix", GitRepo: true, GitWorktree: true, GitWorktreeOf: "app"},
		},
	}
}

// badgeOf cuts the one fold badge out of a rendered list.
func badgeOf(t *testing.T, out string) string {
	t.Helper()
	start := strings.Index(out, "data-worktrees-toggle")
	if start < 0 {
		t.Fatal("no fold badge rendered")
	}
	open := strings.LastIndex(out[:start], "<button")
	return out[open : start+strings.Index(out[start:], "</button>")]
}

// The badge carries a dot for the news of the worktrees folded under it, the
// same dot the rows wear, naming the rows it collects from so the live
// decoration finds them; the main's own dot stays its own. Without news in
// any worktree the badge's dot is rendered hidden.
func TestProjectRowBadgeCollectsTheWorktreesNews(t *testing.T) {
	data := groupedProjectsData()
	rows := data.Rows()
	if rows[0].WorktreeNews {
		t.Fatal("a group without news reports news")
	}
	quiet := badgeOf(t, renderProjects(t, data))
	if !strings.Contains(quiet, `status-blue dc-news-dot d-none" data-notify-project-dot data-notify-projects="project-app-feature project-app-fix"`) {
		t.Fatalf("the quiet badge's dot is not hidden or names no rows: %q", quiet)
	}
	for i := range data.Projects {
		if data.Projects[i].Name == "app-fix" {
			data.Projects[i].HasNews = true
		}
	}
	rows = data.Rows()
	if !rows[0].WorktreeNews || rows[1].WorktreeNews || rows[2].WorktreeNews {
		t.Fatalf("news in app-fix: main %v, rows %v %v", rows[0].WorktreeNews, rows[1].WorktreeNews, rows[2].WorktreeNews)
	}
	out := renderProjects(t, data)
	loud := badgeOf(t, out)
	if !strings.Contains(loud, `status-blue dc-news-dot" data-notify-project-dot data-notify-projects="project-app-feature project-app-fix"`) {
		t.Fatalf("the badge does not show the worktree's news: %q", loud)
	}
	main := out[strings.Index(out, `id="project-app"`):strings.Index(out, "data-worktrees-toggle")]
	if !strings.Contains(main, `status-blue dc-news-dot ms-1 d-none" data-notify-project-dot`) {
		t.Fatalf("the main's own dot shows for a worktree's news: %q", main)
	}
}

// A worktree at work greens the badge's fork the way a running chip's icon
// is green, and the main's own row stays out of it.
func TestProjectRowBadgeCollectsTheWorktreesWork(t *testing.T) {
	data := groupedProjectsData()
	for i := range data.Projects {
		if data.Projects[i].Name == "app-feature" {
			data.Projects[i].ActiveRefs = []project.TerminalRef{{ID: "s1", Name: "shell", Kind: "shell"}}
		}
	}
	rows := data.Rows()
	if !rows[0].WorktreeActive || rows[0].Active() {
		t.Fatalf("work in app-feature: badge %v, main itself %v", rows[0].WorktreeActive, rows[0].Active())
	}
	if !strings.Contains(badgeOf(t, renderProjects(t, data)), ` data-worktrees-active `) {
		t.Fatal("the badge does not mark the worktree's work")
	}
}

// A worktree project folds under its main's row when that main is a project of
// the list, in list order and right behind it; one whose main lies elsewhere
// stands on its own line, and a row without worktrees of its own counts none.
func TestProjectRowsGroupWorktreesUnderTheirMain(t *testing.T) {
	rows := groupedProjectsData().Rows()
	var got []string
	for _, r := range rows {
		got = append(got, fmt.Sprintf("%s:%d:%v", r.Name, len(r.Worktrees), r.Grouped))
	}
	want := []string{"app:2:false", "app-feature:0:true", "app-fix:0:true", "lib:0:false", "stray:0:false", "zed:0:false"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("rows = %v, want %v", got, want)
	}
	if rows[0].WorktreeCount() != "2 worktrees" || rows[0].WorktreeIDs() != "project-app-feature project-app-fix" {
		t.Fatalf("badge = %q controls %q", rows[0].WorktreeCount(), rows[0].WorktreeIDs())
	}
	one := ProjectRow{Worktrees: []string{"a"}}
	if one.WorktreeCount() != "1 worktree" {
		t.Fatalf("one worktree reads %q", one.WorktreeCount())
	}
}

// The rendered list carries the group: the main's row wears the count and
// controls its worktree rows, which start folded; a worktree without a main
// here starts visible like any other row.
func TestProjectRowRendersTheFoldedGroup(t *testing.T) {
	out := renderProjects(t, groupedProjectsData())
	rowTag := func(name string) string {
		start := strings.Index(out, `id="project-`+name+`"`)
		if start < 0 {
			t.Fatalf("row %q is missing", name)
		}
		open := strings.LastIndex(out[:start], "<div")
		return out[open : strings.Index(out[start:], ">")+start]
	}
	main := rowTag("app")
	if !strings.Contains(main, `data-project-worktrees="2"`) || strings.Contains(main, "hidden") {
		t.Fatalf("the main's row reads %q", main)
	}
	badge := badgeOf(t, out)
	for _, want := range []string{`data-worktrees-toggle="2 worktrees"`, `aria-expanded="false"`, `aria-controls="project-app-feature project-app-fix"`, `aria-label="Show its 2 worktrees"`, `title="Show its 2 worktrees"`, `</i>2<i class="ti ti-chevron-right" aria-hidden="true"></i><span class="status-dot`} {
		if !strings.Contains(badge, want) {
			t.Fatalf("the count badge lacks %q: %q", want, badge)
		}
	}
	if strings.Contains(badge, "worktrees<") || strings.Contains(badge, "data-worktrees-active") {
		t.Fatalf("the badge spells the count out or reports work in an idle group: %q", badge)
	}
	withBranch := groupedProjectsData()
	withBranch.Projects[1].GitBranch = "main"
	branched := renderProjects(t, withBranch)
	row := branched[strings.Index(branched, `id="project-app"`):strings.Index(branched, `id="project-app-feature"`)]
	if b, c := strings.Index(row, "data-worktrees-toggle"), strings.Index(row, "ti-git-branch"); b < 0 || c < 0 || b > c {
		t.Fatalf("the badge does not stand before the branch: %d vs %d", b, c)
	}
	for _, name := range []string{"app-feature", "app-fix"} {
		tag := rowTag(name)
		if !strings.Contains(tag, "project-row-worktree") || !strings.Contains(tag, " data-project-grouped hidden") {
			t.Fatalf("the worktree row %q is not folded: %q", name, tag)
		}
	}
	stray := rowTag("stray")
	if strings.Contains(stray, "hidden") || strings.Contains(stray, "data-project-grouped") || strings.Contains(stray, "data-project-worktrees") {
		t.Fatalf("a worktree without a main here is grouped: %q", stray)
	}
	if !strings.Contains(out, "/elsewhere/main") {
		t.Fatal("the stray worktree's row does not name its main's path")
	}
	order := []string{`id="project-app"`, `id="project-app-feature"`, `id="project-app-fix"`, `id="project-lib"`}
	last := -1
	for _, id := range order {
		at := strings.Index(out, id)
		if at <= last {
			t.Fatalf("%s is out of order", id)
		}
		last = at
	}
}

// slotPlugin adds one widget to the create project slot.
type slotPlugin struct{}

func (slotPlugin) ConfigureServe(s plugin.Serve) error {
	s.AddSlotHTML(plugin.SlotProjectsActions, "<demo-widget></demo-widget>")
	return nil
}

// The slot is where a plugin hangs its own way to start a project, so it
// belongs next to the plus that starts one, in the projects column. That
// column is also the sheet a phone opens, so one place serves both.
func TestProjectsActionsSlotStandsLeftOfTheCreateButton(t *testing.T) {
	serves, err := pluginhost.ConfigureServe([]plugin.Named[plugin.ServePlugin]{{ID: "demo", Plugin: slotPlugin{}}}, t.TempDir(), t.TempDir(), nil, nil, nil)
	if err != nil {
		t.Fatalf("configure serve: %v", err)
	}
	tmpl := HTMLTemplate(func(p string) string { return p }, "test", "test", pluginhost.NewSet(serves, nil), nil)
	var b strings.Builder
	if err := tmpl.ExecuteTemplate(&b, "projects_list.gohtml", projectsData(nil)); err != nil {
		t.Fatalf("render projects list: %v", err)
	}
	out := b.String()
	if !regexp.MustCompile(`<demo-widget></demo-widget>\s*<a href="/projects/new"`).MatchString(out) {
		t.Fatal("the slot does not stand in front of the create project button")
	}
	if at, head := strings.Index(out, "<demo-widget>"), strings.Index(out, `class="dc-work-head"`); at < 0 || at > head {
		t.Fatalf("the slot does not render in the projects column: slot at %d, work head at %d", at, head)
	}
	if n := strings.Count(out, "<demo-widget>"); n != 1 {
		t.Fatalf("the slot renders %d times, the column is the one place it belongs", n)
	}
}

// The first steps stand above the board only while the handler says so, and
// their Hide posts with the session's token.
func TestTheGettingStartedPanelFollowsTheFlag(t *testing.T) {
	data := projectsData(nil)
	if out := renderProjects(t, data); strings.Contains(out, "data-getting-started") {
		t.Fatal("the panel shows without the flag")
	}
	data.GettingStarted.FirstSteps = true
	data.CSRFToken = "tok"
	out := renderProjects(t, data)
	for _, want := range []string{"data-getting-started", ">Getting started<", `action="/projects/getting-started"`, `value="tok"`, "Pick a project", "Start a coder", "Hand work to an assistant", `href="/docs#concepts">About projects<`, `href="/docs#concepts">About coders<`, `href="/docs#assistants">About assistants<`, `data-getting-started-step="project"`, `data-getting-started-step="coder"`, `data-getting-started-step="assistant"`} {
		if !strings.Contains(out, want) {
			t.Errorf("the panel misses %q", want)
		}
	}
	if strings.Contains(out, "data-default-login") {
		t.Error("the panel warns of a default login that was changed")
	}
	if strings.Contains(out, "ti-check") {
		t.Error("a step is ticked before anything was started")
	}
	for _, step := range []struct {
		coder, assistant bool
		number           string
	}{{true, false, "2"}, {false, true, "3"}} {
		data.GettingStarted.CoderStarted, data.GettingStarted.AssistantStarted = step.coder, step.assistant
		done := renderProjects(t, data)
		if strings.Count(done, "Done: ") != 1 || !strings.Contains(done, `data-getting-started-mark="`+step.number+`"><i class="ti ti-check"`) {
			t.Errorf("step %s alone is not ticked", step.number)
		}
	}
	data.GettingStarted.CoderStarted, data.GettingStarted.AssistantStarted = false, false
	data.GettingStarted.UsesDefaultLogin = true
	if out := renderProjects(t, data); !strings.Contains(out, "data-default-login") || !strings.Contains(out, `href="/docs#settings"`) {
		t.Error("the panel does not warn of the default login")
	}
	data.Projects = nil
	out = renderProjects(t, data)
	if strings.Contains(out, `data-getting-started-step="coder"`) || strings.Contains(out, `data-getting-started-step="project"`) || !strings.Contains(out, "It needs a project first.") {
		t.Error("without a project the panel offers a coder or repeats Create project")
	}
}

func TestCreateFormSaysWhatEachChoiceMakes(t *testing.T) {
	for want, data := range map[string]ProjectNewData{
		"Makes an empty folder": {},
		"Clones the repository": {Create: "clone"},
	} {
		if out := renderProjectNew(t, data); !strings.Contains(out, want) {
			t.Errorf("the form for %q does not say %q", data.Create, want)
		}
	}
}
