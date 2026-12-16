package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/project"
)

// pickBase posts a pick of the base for app as the page would, branch nil
// where the page saw no HEAD.
func (m *measuring) pickBase(branch *string, base string) *httptest.ResponseRecorder {
	m.t.Helper()
	body := map[string]any{"base": base}
	if branch != nil {
		body["branch"] = *branch
	}
	sent, _ := json.Marshal(body)
	return m.raw(http.MethodPost, "/projects/app/editor/git/base", "application/json", string(sent))
}

// changes is the owner's Changes of app.
func (m *measuring) changes() string {
	return m.raw(http.MethodGet, assistantProjectViewPath+"?assistant="+m.inst+"&project=app&section=changes", "", "").Body.String()
}

// editorPair is what the editor's compare with the working copy since the
// split answers of the pick.
func (m *measuring) editorPair() (picked bool, gone string, head *string) {
	m.t.Helper()
	var pair struct {
		Picked bool    `json:"picked"`
		Gone   string  `json:"gone"`
		Head   *string `json:"head"`
	}
	rec := m.raw(http.MethodGet, "/projects/app/editor/git/compare?worktree=1", "", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &pair); err != nil || rec.Code != http.StatusOK {
		m.t.Fatalf("the editor's compare answered %d: %s", rec.Code, rec.Body.String())
	}
	return pair.Picked, pair.Gone, pair.Head
}

// A base picked for a branch is what its card, its Changes with their diffs
// and the editor's compare with the working copy since the split measure
// against, before the target of its change request, for the branch it was
// picked for alone. A pick git no longer resolves gives way to the
// suggestion with a note, the reset brings the suggestion back, and a pick
// for a HEAD that moved, a name git does not resolve, one that reads as an
// option, one that shares no history and a pasted text change nothing.
func TestAPickedBaseIsWhatCardChangesAndTheEditorMeasureAgainst(t *testing.T) {
	m := newMeasuring(t, &changeTarget{into: "develop", state: "opened"})
	m.s.projects.UseBases(project.NewBases(m.s.cfg.StateDir))
	m.poll()
	m.want("develop", 1, "f.txt", "the change request's target before a pick")
	if picked, gone, head := m.editorPair(); picked || gone != "" || head == nil || *head != "feature" {
		t.Fatalf("the editor's compare names %v %q %v", picked, gone, head)
	}
	view := m.changes()
	for _, want := range []string{`data-assistant-changes-pick="/projects/app/editor/git/base"`, `data-refs-url="/projects/app/editor/git/refs"`, `data-branch="feature"`} {
		if !strings.Contains(view, want) {
			t.Fatalf("the owner's Changes lack %s:\n%s", want, view)
		}
	}
	if strings.Contains(view, "data-assistant-changes-reset") || strings.Contains(view, "data-assistant-changes-picked") {
		t.Fatal("the suggestion offers a reset")
	}

	worktreeGit(t, m.dir, "tag", "start", "master")
	feature := "feature"
	if rec := m.pickBase(&feature, "start"); rec.Code != http.StatusOK {
		t.Fatalf("the pick answered %d: %s", rec.Code, rec.Body.String())
	}
	m.want("start", 2, "d.txt f.txt", "the pick before the change request's target")
	if m.diff("d.txt") != http.StatusOK {
		t.Fatal("Changes draws no diff of a file the pick brings in")
	}
	if picked, gone, _ := m.editorPair(); !picked || gone != "" {
		t.Fatalf("the editor's compare does not name the pick: %v %q", picked, gone)
	}
	if view := m.changes(); !strings.Contains(view, "data-assistant-changes-reset") || !strings.Contains(view, "data-assistant-changes-picked") {
		t.Fatalf("a pick shows neither mark nor reset:\n%s", view)
	}

	worktreeGit(t, m.dir, "switch", "-q", "-c", "other")
	m.want("master", 2, "d.txt f.txt", "another branch")
	worktreeGit(t, m.dir, "switch", "-q", "feature")
	m.want("start", 2, "d.txt f.txt", "the branch picked for again")

	other := "other"
	for _, refused := range []struct {
		branch *string
		base   string
		code   int
		what   string
	}{
		{&other, "master", http.StatusConflict, "a HEAD that moved"},
		{&feature, "nope", http.StatusBadRequest, "a name git does not resolve"},
		{&feature, "--output=x", http.StatusBadRequest, "an option"},
		{&feature, strings.Repeat("a", 600), http.StatusBadRequest, "a pasted text"},
	} {
		if rec := m.pickBase(refused.branch, refused.base); rec.Code != refused.code {
			t.Fatalf("%s answered %d: %s", refused.what, rec.Code, rec.Body.String())
		}
		m.want("start", 2, "d.txt f.txt", refused.what)
	}
	worktreeGit(t, m.dir, "switch", "-q", "--orphan", "lonely")
	worktreeGit(t, m.dir, "commit", "-q", "--allow-empty", "-m", "lonely")
	worktreeGit(t, m.dir, "switch", "-q", "feature")
	if rec := m.pickBase(&feature, "lonely"); rec.Code != http.StatusConflict {
		t.Fatalf("a base without shared history answered %d", rec.Code)
	}

	worktreeGit(t, m.dir, "tag", "-d", "start")
	m.want("develop", 1, "f.txt", "a pick git no longer resolves")
	if picked, gone, _ := m.editorPair(); picked || gone != "start" {
		t.Fatalf("the editor's compare does not name the pick gone: %v %q", picked, gone)
	}
	if view := m.changes(); !strings.Contains(view, "data-assistant-changes-gone") || !strings.Contains(view, "data-assistant-changes-reset") {
		t.Fatalf("Changes say nothing of the pick gone:\n%s", view)
	}
	if rec := m.pickBase(nil, "master"); rec.Code != http.StatusOK {
		t.Fatalf("a pick without the page's branch answered %d", rec.Code)
	}
	m.want("master", 2, "d.txt f.txt", "a pick for the branch HEAD is on")
	if rec := m.pickBase(&feature, ""); rec.Code != http.StatusOK {
		t.Fatalf("the reset answered %d", rec.Code)
	}
	m.want("develop", 1, "f.txt", "the reset")
	if got := m.s.projects.PickedBases(); len(got) != 0 {
		t.Fatalf("the reset left %v", got)
	}
}

// No link reaches the pick: a guest of an assistant sees the base the owner
// picked in the Changes of its project, with no picker and no reset.
func TestNoGuestPicksABase(t *testing.T) {
	for _, route := range guestRouteTable(t) {
		if strings.HasSuffix(route.Path, "/git/base") {
			t.Fatalf("%s %s is a guest's", route.Method, route.Path)
		}
	}
	path := os.Getenv("PATH")
	sa := newSharedAssistant(t)
	t.Setenv("PATH", path)
	root, err := sa.s.projects.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}
	shop := filepath.Join(root, "shop")
	worktreeGit(t, shop, "init", "-q", "-b", "master")
	worktreeGit(t, shop, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "start")
	worktreeGit(t, shop, "tag", "start")
	worktreeGit(t, shop, "switch", "-q", "-c", "feature")
	if err := os.WriteFile(filepath.Join(shop, "f.txt"), []byte("f\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sa.s.projects.UseBases(project.NewBases(sa.s.cfg.StateDir))
	p, err := sa.s.projects.FindByName("shop")
	if err != nil {
		t.Fatal(err)
	}
	if err := sa.s.projects.PickBase(p, "feature", "start"); err != nil {
		t.Fatal(err)
	}
	assistant.NewJobs(assistant.NewStore(sa.s.cfg.StateDir)).Of(sa.id).Save(assistant.Job{Terminal: "own-shop", Project: "shop", CoderID: "claude", DoneWhen: "done", State: assistant.JobSteering, CreatedAt: time.Now().UTC()})
	base := sa.link(t, []string{"shop"}, sa.id)
	view := sa.guest(base + assistantProjectViewPath + "?assistant=" + sa.id + "&project=shop&section=changes").Body.String()
	if !strings.Contains(view, "data-assistant-changes-from>start<") || !strings.Contains(view, "data-assistant-changes-picked") {
		t.Fatalf("the guest does not see the picked base:\n%s", view)
	}
	for _, never := range []string{"data-assistant-changes-pick=", "data-assistant-changes-reset", "/git/base", "/git/refs"} {
		if strings.Contains(view, never) {
			t.Fatalf("the guest's Changes carry %s", never)
		}
	}
	if owner := sa.get(assistantProjectViewPath + "?assistant=" + sa.id + "&project=shop&section=changes"); !strings.Contains(owner, `data-assistant-changes-pick="/projects/shop/editor/git/base"`) {
		t.Fatalf("the owner's Changes offer no pick:\n%s", owner)
	}
}
