package turndiff

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/git"
)

func gitIn(t *testing.T, dir string, args ...string) {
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

func write(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

type fixture struct {
	svc      *Service
	projects map[string]string
	on       *bool
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q")
	gitIn(t, repo, "config", "user.email", "t@example.com")
	gitIn(t, repo, "config", "user.name", "t")
	gitIn(t, repo, "config", "commit.gpgsign", "false")
	write(t, repo, "keep.txt", "one\n")
	write(t, repo, "dirty.txt", "clean\n")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-qm", "base")
	projects := map[string]string{"repo": repo, "plain": t.TempDir()}
	on := true
	svc := New(t.TempDir(), func(name string) (string, bool) {
		dir, ok := projects[name]
		return dir, ok
	}, func() bool { return on })
	return fixture{svc: svc, projects: projects, on: &on}
}

var job = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func TestALegKeepsWhatChangedBetweenItsStartAndTheReport(t *testing.T) {
	f := newFixture(t)
	repo := f.projects["repo"]
	write(t, repo, "dirty.txt", "dirty before\n")
	leg := Leg{Owner: "assistant-1", Terminal: "coder-1", Job: job}
	f.svc.Begin(leg, f.svc.Take("repo"))
	if !f.svc.Started(leg) {
		t.Fatal("the leg is not open")
	}
	write(t, repo, "keep.txt", "one\ntwo\n")
	write(t, repo, "src/new.go", "package src\n")

	f.svc.Finish(leg, "msg-1")

	if f.svc.Started(leg) {
		t.Fatal("the leg stayed open after its report")
	}
	sum := f.svc.Summaries("assistant-1")["msg-1"]
	if sum.Files != 2 || sum.Added != 2 || sum.Removed != 0 {
		t.Fatalf("summary %+v", sum)
	}
	turn, err := f.svc.Get("assistant-1", "msg-1")
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{}
	for _, file := range turn.Files {
		paths = append(paths, file.Status+" "+file.Path)
	}
	if strings.Join(paths, ",") != "M keep.txt,A src/new.go" {
		t.Fatalf("files %v", paths)
	}
	if _, err := f.svc.Get("assistant-2", "msg-1"); err != ErrNotFound {
		t.Fatal("another assistant reads the turn")
	}
}

func TestSwitchedOffNothingIsTakenAndKeptTurnsWaitForTheSwitch(t *testing.T) {
	f := newFixture(t)
	repo := f.projects["repo"]
	kept := Leg{Owner: "assistant-1", Terminal: "coder-1", Job: job}
	f.svc.Begin(kept, f.svc.Take("repo"))
	write(t, repo, "keep.txt", "kept\n")
	f.svc.Finish(kept, "msg-1")

	*f.on = false
	if snap := f.svc.Take("repo"); snap.Tree != "" || !snap.At.IsZero() {
		t.Fatalf("switched off a snapshot was taken: %+v", snap)
	}
	if len(f.svc.Summaries("assistant-1")) != 0 {
		t.Fatal("switched off a kept turn shows")
	}
	if _, err := f.svc.Get("assistant-1", "msg-1"); err != ErrNotFound {
		t.Fatal("switched off a kept turn answers")
	}
	leg := Leg{Owner: "assistant-1", Terminal: "coder-2", Job: job}
	f.svc.Begin(leg, Snapshot{Project: "repo", Tree: "abc", At: job})
	if f.svc.Started(leg) {
		t.Fatal("switched off a leg was opened")
	}

	*f.on = true
	open := Leg{Owner: "assistant-1", Terminal: "coder-3", Job: job}
	f.svc.Begin(open, f.svc.Take("repo"))
	*f.on = false
	write(t, repo, "keep.txt", "while off\n")
	f.svc.Finish(open, "msg-2")
	if f.svc.Started(open) {
		t.Fatal("a report while off left its leg open, the next one would count both")
	}

	*f.on = true
	sums := f.svc.Summaries("assistant-1")
	if sums["msg-1"].Files != 1 {
		t.Fatal("the turn kept before the switch went off is gone")
	}
	if _, ok := sums["msg-2"]; ok {
		t.Fatal("a report while off kept a turn")
	}
}

func TestALegOfAnotherJobOrWithoutChangesKeepsNothing(t *testing.T) {
	f := newFixture(t)
	leg := Leg{Owner: "assistant-1", Terminal: "coder-1", Job: job}
	f.svc.Begin(leg, f.svc.Take("repo"))
	f.svc.Finish(Leg{Owner: "assistant-1", Terminal: "coder-1", Job: job.Add(time.Second)}, "other")
	if !f.svc.Started(leg) {
		t.Fatal("a report of another job ended the leg")
	}
	f.svc.Finish(leg, "msg-1")
	if len(f.svc.Summaries("assistant-1")) != 0 {
		t.Fatal("a leg without changes kept a turn")
	}
}

func TestAProjectWithoutRepositoryKeepsNothing(t *testing.T) {
	f := newFixture(t)
	leg := Leg{Owner: "assistant-1", Terminal: "coder-1", Job: job}
	f.svc.Begin(leg, f.svc.Take("plain"))
	if !f.svc.Started(leg) {
		t.Fatal("a plain folder opened no leg, the input path would snapshot on every send")
	}
	write(t, f.projects["plain"], "a.txt", "x\n")
	f.svc.Finish(leg, "msg-1")
	if len(f.svc.Summaries("assistant-1")) != 0 {
		t.Fatal("a plain folder kept a turn")
	}
}

func TestAFinishFindsALegUnderTheKeyItMovedFrom(t *testing.T) {
	f := newFixture(t)
	f.svc.Begin(Leg{Owner: "assistant-1", Terminal: "old-key", Job: job}, f.svc.Take("repo"))
	write(t, f.projects["repo"], "keep.txt", "moved\n")
	f.svc.Finish(Leg{Owner: "assistant-1", Terminal: "new-key", Job: job}, "msg-1", "old-key")
	if f.svc.Summaries("assistant-1")["msg-1"].Files != 1 {
		t.Fatal("the leg under the old key was not found")
	}
}

func TestTurnsAreBoundedPerAssistantAndForgotten(t *testing.T) {
	f := newFixture(t)
	turn := Turn{Summary: Summary{Files: 1}, Files: []File{{Path: "a"}}}
	for i := 0; i < maxTurns+3; i++ {
		f.svc.keep("assistant-1", "m"+strings.Repeat("x", i%5)+string(rune('a'+i%26))+string(rune('a'+i/26)), turn)
	}
	sums := f.svc.Summaries("assistant-1")
	if len(sums) != maxTurns {
		t.Fatalf("kept %d turns", len(sums))
	}
	entries, _ := os.ReadDir(filepath.Join(f.svc.root, "assistant-1"))
	if len(entries) != maxTurns+1 {
		t.Fatalf("%d files beside the index", len(entries)-1)
	}
	f.svc.Forget("assistant-1")
	if len(f.svc.Summaries("assistant-1")) != 0 {
		t.Fatal("a forgotten assistant keeps its turns")
	}
}

func TestBoundCutsPatchesPerFileAndPerTurn(t *testing.T) {
	big := "@@ -0,0 +1 @@\n" + strings.Repeat("+line of text\n", maxFilePatch/14+10)
	files := []git.TreeChange{}
	for i := 0; i < 12; i++ {
		files = append(files, git.TreeChange{RevisionChange: git.RevisionChange{Path: "f" + string(rune('a'+i)), Status: "A", Added: 5000}, Patch: big})
	}
	files = append(files, git.TreeChange{RevisionChange: git.RevisionChange{Path: "bin", Status: "A", Binary: true}})
	turn := bound(git.TreeDiff{Files: files}, "repo", job)
	total := 0
	for _, file := range turn.Files {
		if len(file.Patch) > maxFilePatch || (file.Patch != "" && !strings.HasSuffix(file.Patch, "\n")) {
			t.Fatalf("%s holds %d bytes", file.Path, len(file.Patch))
		}
		total += len(file.Patch)
	}
	if total > maxTurnPatch {
		t.Fatalf("the turn holds %d bytes of patches", total)
	}
	if !turn.Files[0].Cut || turn.Files[11].Patch != "" || !turn.Files[11].Cut {
		t.Fatal("the cut files are not marked")
	}
	if last := turn.Files[12]; last.Cut || last.Patch != "" || !last.Binary {
		t.Fatalf("the binary file reads %+v", last)
	}
	if turn.Summary.Files != 13 || turn.Added != 60000 {
		t.Fatalf("summary %+v", turn.Summary)
	}

	many := make([]git.TreeChange, maxFiles+7)
	for i := range many {
		many[i] = git.TreeChange{RevisionChange: git.RevisionChange{Path: "p", Status: "M", Added: 1}}
	}
	turn = bound(git.TreeDiff{Files: many, Truncated: true}, "repo", job)
	if len(turn.Files) != maxFiles || turn.Summary.Files != maxFiles+7 || !turn.Cut {
		t.Fatalf("listed %d of %d, cut %v", len(turn.Files), turn.Summary.Files, turn.Cut)
	}
}

func TestIdsThatAreNoPathComponentAreRefused(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.Get("../x", "msg"); err != ErrNotFound {
		t.Fatal("an owner with a slash was read")
	}
	if _, err := f.svc.Get("assistant-1", "../../legs"); err != ErrNotFound {
		t.Fatal("a message id with a slash was read")
	}
}
