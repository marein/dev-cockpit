package web

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/turndiff"
	"github.com/marein/dev-cockpit/internal/web/render"
)

func gitAt(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
}

// reportWithChanges makes app a repository, lets a leg of a job of the
// shared assistant change it and lands the report m3 under it.
func reportWithChanges(t *testing.T, sa *sharedAssistant) {
	t.Helper()
	s := sa.s
	root, err := s.projects.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(root, "app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "README.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitAt(t, app, "init", "-q")
	gitAt(t, app, "config", "user.email", "t@example.com")
	gitAt(t, app, "config", "user.name", "t")
	gitAt(t, app, "config", "commit.gpgsign", "false")
	gitAt(t, app, "add", "-A")
	gitAt(t, app, "commit", "-qm", "base")
	s.turns = turndiff.New(t.TempDir(), func(name string) (string, bool) {
		p, err := s.projects.FindByName(name)
		return p.Path, err == nil
	})
	job := assistant.Job{Owner: sa.id, Terminal: "coder-1", Project: "app", CreatedAt: time.Now().UTC()}
	s.beginTurn(job, turndiff.Snapshot{})
	if err := os.MkdirAll(filepath.Join(app, "src", "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"README.md": "x\ny\n", "src/web/page.html": "<script>alert(1)</script>\n"} {
		if err := os.WriteFile(filepath.Join(app, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s.turns.Finish(turndiff.Leg{Owner: job.Owner, Terminal: job.Terminal, Job: job.CreatedAt}, "m3")
	inst, err := s.assistants.Get(sa.id)
	if err != nil {
		t.Fatal(err)
	}
	inst.Messages = append(inst.Messages, assistant.Message{ID: "m3", Role: assistant.RoleCockpit, Content: "The job is finished.", State: assistant.StateComplete, CreatedAt: time.Now(),
		Note: &assistant.Note{Source: assistant.NoteCheck, Headline: "DONE: coder-1", Verdict: "done", Terminal: "coder-1", Project: "app"}})
	assistant.NewStore(s.cfg.StateDir).Save(inst)
}

func TestAReportCarriesTheChangesOfItsLegForTheOwnerAndTheGuest(t *testing.T) {
	path := os.Getenv("PATH")
	sa := newSharedAssistant(t)
	t.Setenv("PATH", path)
	reportWithChanges(t, sa)

	page := sa.get("/assistants/" + sa.id)
	fold := `<dc-turn-changes class="d-block mt-2" src="/assistants/` + sa.id + `/messages/m3/changes"`
	if !strings.Contains(page, fold) || !strings.Contains(page, "2 files changed") || !strings.Contains(page, `data-turn-counts="+2 -0"`) {
		t.Fatal("the owner's report lacks its fold")
	}
	if strings.Count(page, "<dc-turn-changes") != 1 {
		t.Fatal("a message without a leg carries a fold")
	}
	if one := sa.get("/assistants/" + sa.id + "/messages/m3"); !strings.Contains(one, fold) {
		t.Fatal("the single report the page pulls lacks its fold")
	}

	tree := sa.get("/assistants/" + sa.id + "/messages/m3/changes")
	for _, want := range []string{`data-turn-file="README.md"`, `data-turn-folder="src/web"`, `data-turn-file="src/web/page.html" data-turn-status="added"`, "&#43;&lt;script&gt;alert(1)&lt;/script&gt;", `data-turn-line="add"`} {
		if !strings.Contains(tree, want) {
			t.Fatalf("the tree lacks %s", want)
		}
	}
	if strings.Contains(tree, "<script>alert") {
		t.Fatal("the diff reached the page as markup")
	}

	base := sa.link(t, nil, sa.id)
	guestPage := sa.guest(base + "/assistants/" + sa.id).Body.String()
	if !strings.Contains(guestPage, `src="`+base+`/assistants/`+sa.id+`/messages/m3/changes"`) {
		t.Fatal("the guest's report lacks its fold under the link")
	}
	if rec := sa.guest(base + "/assistants/" + sa.id + "/messages/m3/changes"); rec.Code != 200 || rec.Body.String() != tree {
		t.Fatalf("the guest's tree answered %d", rec.Code)
	}
	sa.notFound(t, "another assistant's report", base+"/assistants/"+sa.other+"/messages/m3/changes")
	sa.notFound(t, "a message without changes", base+"/assistants/"+sa.id+"/messages/m2/changes")
	sa.notFound(t, "a message that is no report", base+"/assistants/"+sa.id+"/messages/nope/changes")

	sa.s.deleteAssistant(sa.id)
	if len(sa.s.turns.Summaries(sa.id)) != 0 {
		t.Fatal("a deleted assistant keeps its changes")
	}
}

func TestTheTreeFoldsLoneFoldersAndSumsTheirCounts(t *testing.T) {
	view := render.NewTurnChangesView(turndiff.Turn{
		Summary: turndiff.Summary{Files: 5},
		Files: []turndiff.File{
			{Path: "z.txt", Status: "M", Added: 1, Removed: 1, Patch: "@@ -1 +1 @@\n-a\n+b\n\\ No newline at end of file\n"},
			{Path: "internal/web/a.go", Status: "A", Added: 3},
			{Path: "internal/web/b.go", Status: "D", Removed: 2, Cut: true},
			{Path: "img.png", Status: "A", Binary: true},
		},
	})
	if len(view.Nodes) != 3 || view.Hidden != 1 {
		t.Fatalf("top level %+v, hidden %d", view.Nodes, view.Hidden)
	}
	dir := view.Nodes[0]
	if !dir.Folder || dir.Name != "internal/web" || dir.Added != 3 || dir.Removed != 2 || len(dir.Children) != 2 {
		t.Fatalf("the folder reads %+v", dir)
	}
	if view.Nodes[1].Name != "img.png" || view.Nodes[1].Note == "" || view.Nodes[2].Name != "z.txt" {
		t.Fatalf("the files read %+v", view.Nodes[1:])
	}
	kinds := []string{}
	for _, line := range view.Nodes[2].Lines {
		kinds = append(kinds, line.Kind)
	}
	if strings.Join(kinds, " ") != "hunk del add meta" {
		t.Fatalf("the lines read %v", kinds)
	}
	if dir.Children[1].Status != "deleted" || dir.Children[1].Note == "" {
		t.Fatalf("the cut deletion reads %+v", dir.Children[1])
	}
	if line := (render.ChatChangesView{Summary: turndiff.Summary{Files: 1}}).Line(); line != "1 file changed" {
		t.Fatal(line)
	}
}

func TestTheTreeCountsOnlyTheFilesTheKeptTurnLeftOut(t *testing.T) {
	repo := t.TempDir()
	gitAt(t, repo, "init", "-q")
	gitAt(t, repo, "config", "user.email", "t@example.com")
	gitAt(t, repo, "config", "user.name", "t")
	gitAt(t, repo, "config", "commit.gpgsign", "false")
	put := func(rel, content string) {
		t.Helper()
		full := filepath.Join(repo, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("cart.go", "package cart\n\nfunc Total() int { return 0 }\n")
	put("price.go", "package cart\n\nconst Tax = 19\n")
	put("old/name.go", "package cart\n\nfunc Name() string { return \"cart\" }\n")
	gitAt(t, repo, "add", "-A")
	gitAt(t, repo, "commit", "-qm", "base")
	turns := turndiff.New(t.TempDir(), func(string) (string, bool) { return repo, true })
	job := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	leg := func(id string, change func()) render.TurnChangesView {
		t.Helper()
		l := turndiff.Leg{Owner: "assistant-1", Terminal: "coder-1", Job: job}
		turns.Begin(l, turns.Take("app"))
		change()
		turns.Finish(l, id)
		turn, err := turns.Get("assistant-1", id)
		if err != nil {
			t.Fatal(err)
		}
		if turn.Summary != turns.Summaries("assistant-1")[id] {
			t.Fatalf("the kept turn reads %+v, the index %+v", turn.Summary, turns.Summaries("assistant-1")[id])
		}
		return render.NewTurnChangesView(turn)
	}

	view := leg("rename", func() {
		put("new/name.go", "package cart\n\nfunc Name() string { return \"cart\" }\n")
		if err := os.RemoveAll(filepath.Join(repo, "old")); err != nil {
			t.Fatal(err)
		}
		put("cart.go", "package cart\n\nfunc Total() int { return 1 }\n")
		put("price.go", "package cart\n\nconst Tax = 7\n")
	})
	if view.Hidden != 0 {
		t.Fatalf("a turn of 3 listed files with a rename hides %d", view.Hidden)
	}

	view = leg("add", func() {
		put("coupon.go", "package cart\n")
		put("cart.go", "package cart\n\nfunc Total() int { return 2 }\n")
	})
	if view.Hidden != 0 {
		t.Fatalf("a turn of 2 listed files hides %d", view.Hidden)
	}

	view = leg("capped", func() {
		for i := 0; i < 302; i++ {
			put(filepath.Join("many", strings.Repeat("f", 1+i/26)+string(rune('a'+i%26))+".txt"), "x\n")
		}
	})
	listed := 0
	for _, node := range view.Nodes {
		listed += len(node.Children)
	}
	if view.Hidden != 2 || listed != 300 {
		t.Fatalf("a turn of 302 files lists %d and hides %d", listed, view.Hidden)
	}

	if hidden := render.NewTurnChangesView(turndiff.Turn{Files: []turndiff.File{{Path: "a"}, {Path: "b"}}}).Hidden; hidden != 0 {
		t.Fatalf("a turn that counts fewer files than it lists hides %d", hidden)
	}
}
