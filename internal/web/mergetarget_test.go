package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/forge"
	"github.com/marein/dev-cockpit/internal/forge/github"
	"github.com/marein/dev-cockpit/internal/forge/gitlab"
	"github.com/marein/dev-cockpit/internal/git"
)

// changeTarget is what targetGitLab answers of the repository: the branch
// feature's merge request merges into and where it stands, none for no state,
// and the default branch, a failed read for none.
type changeTarget struct {
	mu    sync.Mutex
	into  string
	state string
	def   string
}

func (m *changeTarget) set(into, state, def string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.into, m.state, m.def = into, state, def
}

// targetGitLab answers like fakeGitLabProject, feature's merge request merging
// into what target holds and the project naming target's default branch.
func targetGitLab(head string, target *changeTarget, asked *[]string, mu *sync.Mutex) http.Handler {
	fake := fakeGitLabProject(head, asked, mu)
	project := "/api/v4/projects/group%2Fsub%2Fapp"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.EscapedPath()
		target.mu.Lock()
		into, state, def := target.into, target.state, target.def
		target.mu.Unlock()
		mine := path == project+"/merge_requests" && r.URL.Query().Get("source_branch") == "feature" || path == project && def != ""
		if !mine || r.Header.Get("Authorization") != "Bearer "+forgeStatusToken {
			fake.ServeHTTP(w, r)
			return
		}
		mu.Lock()
		*asked = append(*asked, path+"?"+r.URL.RawQuery)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case path == project:
			fmt.Fprintf(w, `{"id":2,"path_with_namespace":"group/sub/app","default_branch":%q}`, def)
		case state == "":
			fmt.Fprint(w, `[]`)
		default:
			fmt.Fprintf(w, `[{"id":104,"iid":4,"project_id":2,"title":"Fix the login","state":%q,"target_branch":%q,"source_branch":"feature","source_project_id":2,"target_project_id":2,"draft":true,"sha":%q,"web_url":"https://gitlab.example.com/group/sub/app/-/merge_requests/4"}]`, state, into, head)
		}
	})
}

// measuring is a repository app with master, develop on top of it and
// feature on top of develop, pushed, bound to the fake GitLab with a job of
// an assistant there, so its card, its Changes and the editor read it.
type measuring struct {
	t      *testing.T
	dir    string
	s      *Server
	raw    func(method, path, contentType, body string) *httptest.ResponseRecorder
	f      *forge.Service
	target *changeTarget
	inst   string
	mu     sync.Mutex
	asked  []string
}

// measured is what the card, Changes and the editor's suggested compare name
// as the base, the card's counts and the editor's files.
type measured struct {
	card, changes, editor string
	commits, files        int
	paths                 []string
}

func newMeasuring(t *testing.T, target *changeTarget) *measuring {
	t.Helper()
	m := &measuring{t: t, target: target}
	root := t.TempDir()
	m.dir = worktreeSourceRepo(t, root, "app")
	worktreeGit(t, m.dir, "switch", "-q", "-c", "develop")
	m.commit("d.txt")
	worktreeGit(t, m.dir, "switch", "-q", "-C", "feature", "develop")
	m.commit("f.txt")
	srv := httptest.NewServer(targetGitLab(strings.TrimSpace(gitOutput(t, m.dir, "rev-parse", "feature")), target, &m.asked, &m.mu))
	t.Cleanup(srv.Close)
	worktreeGit(t, m.dir, "remote", "add", "origin", srv.URL+"/group/sub/app.git")
	worktreeGit(t, m.dir, "update-ref", "refs/remotes/origin/feature", "feature")
	m.s, m.raw = ownerPages(t, worktreeProjects(t, root))
	m.f = forge.New(t.TempDir(), []forge.Provider{github.Provider{}, gitlab.Provider{}}, github.Builtin(), gitlab.Builtin())
	m.s.SetForge(m.f)
	addForgeHost(t, m.f, forge.Input{Kind: "gitlab", WebURL: srv.URL}, forgeStatusToken)
	inst, err := m.s.assistants.Create("claude")
	if err != nil {
		t.Fatal(err)
	}
	m.inst = inst.ID
	assistant.NewJobs(assistant.NewStore(m.s.cfg.StateDir)).Of(inst.ID).Save(assistant.Job{Terminal: "t-app", Project: "app", CoderID: "claude", DoneWhen: "x", State: assistant.JobSteering, CreatedAt: time.Now().UTC()})
	return m
}

func (m *measuring) commit(name string) {
	m.t.Helper()
	if err := os.WriteFile(filepath.Join(m.dir, name), []byte(name+"\n"), 0o644); err != nil {
		m.t.Fatal(err)
	}
	worktreeGit(m.t, m.dir, "add", "-A")
	worktreeGit(m.t, m.dir, "commit", "-qm", name)
}

func (m *measuring) measure() measured {
	m.t.Helper()
	data := m.s.assistantProjectsData(context.Background(), m.inst, false)
	if len(data.Projects) != 1 || data.Projects[0].Git.Since.Error != "" {
		m.t.Fatalf("the card reads %+v", data.Projects)
	}
	since := data.Projects[0].Git.Since
	view := m.raw(http.MethodGet, assistantProjectViewPath+"?assistant="+m.inst+"&project=app&section=changes", "", "").Body.String()
	_, from, ok := strings.Cut(view, "data-assistant-changes-from>")
	if !ok {
		m.t.Fatalf("Changes names no base:\n%s", view)
	}
	rec := m.raw(http.MethodGet, "/projects/app/editor/git/compare?worktree=1", "", "")
	var pair git.Comparison
	if err := json.Unmarshal(rec.Body.Bytes(), &pair); err != nil || rec.Code != http.StatusOK {
		m.t.Fatalf("the editor's compare answered %d: %s", rec.Code, rec.Body.String())
	}
	var paths []string
	for _, file := range pair.Files {
		paths = append(paths, file.Path)
	}
	return measured{card: since.From, changes: from[:strings.Index(from, "<")], editor: pair.From.Name, commits: since.Commits, files: since.Changed, paths: paths}
}

// want measures and fails unless card, Changes and the editor name base and
// count commits and the files paths lists, asking the forge nothing.
func (m *measuring) want(base string, commits int, paths string, what string) {
	m.t.Helper()
	before := m.requests()
	got := m.measure()
	if got.card != base || got.changes != base || got.editor != base || got.commits != commits || got.files != len(strings.Fields(paths)) || strings.Join(got.paths, " ") != paths {
		m.t.Fatalf("%s: want %s, %d commits, %s: %+v", what, base, commits, paths, got)
	}
	if after := m.requests(); after != before {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.t.Fatalf("%s: measuring asked the forge %d times: %v", what, after-before, m.asked[before:])
	}
}

func (m *measuring) requests() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.asked)
}

func (m *measuring) diff(path string) int {
	return m.raw(http.MethodGet, assistantProjectDiffPath+"?assistant="+m.inst+"&project=app&list=files&path="+path, "", "").Code
}

// poll is one round of the forge poller.
func (m *measuring) poll() {
	m.f.PollOnce(context.Background(), m.s.ForgeWatches)
}

// read has the forge read HEAD's branch afresh, as the poller does.
func (m *measuring) read() {
	m.t.Helper()
	p, err := m.s.projects.FindByName("app")
	if err != nil {
		m.t.Fatal(err)
	}
	w, _, _, err := m.s.forgeWatch(context.Background(), p, "")
	if err != nil {
		m.t.Fatal(err)
	}
	if _, err := m.f.Status(context.Background(), w, true); err != nil {
		m.t.Fatal(err)
	}
}

// A branch with an open change request, a draft included, is measured against
// the branch it merges into on its card, in Changes with their diffs and in
// the editor's suggested compare, read from what the forge poller holds alone.
// Before the poller read it, and for a target that is no branch here or a
// change request that stands no longer open, the main branch stays the base
// without an error, and the card follows a new target.
func TestABranchIsMeasuredAgainstTheBranchItsChangeRequestMergesInto(t *testing.T) {
	target := &changeTarget{into: "develop", state: "opened"}
	m := newMeasuring(t, target)

	m.want("master", 2, "d.txt f.txt", "before the poller read the branch")
	m.poll()
	m.want("develop", 1, "f.txt", "an open draft into develop")
	if got, gone := m.diff("f.txt"), m.diff("d.txt"); got != http.StatusOK || gone != http.StatusNotFound {
		t.Fatalf("the diffs of Changes answer %d for the branch's file and %d for develop's", got, gone)
	}

	for _, step := range []struct{ into, state, what string }{
		{"release", "opened", "a target that is no branch here"},
		{"develop", "merged", "a merged change request"},
		{"develop", "closed", "a closed change request"},
	} {
		target.set(step.into, step.state, "")
		m.read()
		m.want("master", 2, "d.txt f.txt", step.what)
	}
	worktreeGit(t, m.dir, "update-ref", "refs/remotes/origin/release", "develop")
	target.set("release", "opened", "")
	m.read()
	m.want("origin/release", 1, "f.txt", "a target retargeted to origin's release")
	worktreeGit(t, m.dir, "switch", "-q", "-c", "other")
	m.want("master", 2, "d.txt f.txt", "a checkout of another branch")
}

// A pushed branch without an open change request is measured against the
// forge's default branch the poller holds before the one origin/HEAD names,
// and follows a new one. A default origin/HEAD names, one that is no branch
// here, one the forge did not tell, an open change request and a branch not
// pushed leave the rule as it was, and the default branch itself is measured
// like the main branch, never against itself.
func TestABranchWithoutAChangeRequestIsMeasuredAgainstTheForgesDefaultBranch(t *testing.T) {
	target := &changeTarget{def: "develop"}
	m := newMeasuring(t, target)
	worktreeGit(t, m.dir, "update-ref", "refs/remotes/origin/master", "master")
	worktreeGit(t, m.dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master")

	m.want("master", 2, "d.txt f.txt", "before the poller read the branch")
	m.poll()
	m.want("develop", 1, "f.txt", "the forge's default develop")
	if got, gone := m.diff("f.txt"), m.diff("d.txt"); got != http.StatusOK || gone != http.StatusNotFound {
		t.Fatalf("the diffs of Changes answer %d for the branch's file and %d for develop's", got, gone)
	}
	for _, step := range []struct {
		into, state, def, base string
		commits                int
		paths, what            string
	}{
		{"", "", "master", "master", 2, "d.txt f.txt", "the default origin/HEAD names"},
		{"", "", "release", "master", 2, "d.txt f.txt", "a default that is no branch here"},
		{"", "", "", "master", 2, "d.txt f.txt", "a default the forge did not tell"},
		{"", "", "develop", "develop", 1, "f.txt", "a default moved to develop"},
		{"master", "opened", "develop", "master", 2, "d.txt f.txt", "an open change request into master"},
		{"master", "closed", "develop", "develop", 1, "f.txt", "a closed change request"},
	} {
		target.set(step.into, step.state, step.def)
		m.read()
		m.want(step.base, step.commits, step.paths, step.what)
	}
	worktreeGit(t, m.dir, "update-ref", "refs/remotes/origin/develop", "develop")
	worktreeGit(t, m.dir, "switch", "-q", "develop")
	m.poll()
	m.want("develop~1", 1, "d.txt", "the default branch itself")
	worktreeGit(t, m.dir, "switch", "-q", "-c", "local", "feature")
	m.poll()
	m.want("master", 2, "d.txt f.txt", "a branch not pushed")
}
