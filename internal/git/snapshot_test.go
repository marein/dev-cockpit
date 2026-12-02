package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func snapshot(t *testing.T, dir string) string {
	t.Helper()
	tree, ok, err := New(dir).Snapshot(context.Background())
	if err != nil || !ok {
		t.Fatalf("snapshot: %v %v", ok, err)
	}
	return tree
}

func TestSnapshotLeavesIndexHeadAndRefsAlone(t *testing.T) {
	dir := t.TempDir()
	commitRepo(t, dir)
	writeAt(t, dir, "a.txt", "one\n")
	writeAt(t, dir, "staged.txt", "staged\n")
	runGit(t, dir, "add", "a.txt")
	runGit(t, dir, "commit", "-qm", "base")
	runGit(t, dir, "add", "staged.txt")
	writeAt(t, dir, "untracked.txt", "new\n")
	writeAt(t, dir, ".gitignore", "ignored.txt\n")
	writeAt(t, dir, "ignored.txt", "secret\n")
	head := gitOut(t, dir, "rev-parse", "HEAD")
	refs := gitOut(t, dir, "for-each-ref")
	status := gitOut(t, dir, "status", "--porcelain")
	index, err := os.ReadFile(filepath.Join(dir, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}

	tree := snapshot(t, dir)

	if gitOut(t, dir, "rev-parse", "HEAD") != head || gitOut(t, dir, "for-each-ref") != refs || gitOut(t, dir, "status", "--porcelain") != status {
		t.Fatal("the snapshot moved HEAD, a ref or the status")
	}
	after, _ := os.ReadFile(filepath.Join(dir, ".git", "index"))
	if string(after) != string(index) {
		t.Fatal("the snapshot rewrote the repository's index")
	}
	listed := strings.Fields(gitOut(t, dir, "ls-tree", "-r", "--name-only", tree))
	if strings.Join(listed, " ") != ".gitignore a.txt staged.txt untracked.txt" {
		t.Fatalf("the tree holds %q", listed)
	}
}

func TestSnapshotWithoutRepositoryAnswersNoRepo(t *testing.T) {
	_, ok, err := New(t.TempDir()).Snapshot(context.Background())
	if ok || err != nil {
		t.Fatalf("a plain folder answered %v %v", ok, err)
	}
}

func TestSnapshotInARepositoryWithoutCommit(t *testing.T) {
	dir := t.TempDir()
	commitRepo(t, dir)
	writeAt(t, dir, "first.txt", "hello\n")
	if tree := snapshot(t, dir); !strings.Contains(gitOut(t, dir, "ls-tree", "--name-only", tree), "first.txt") {
		t.Fatal("the first file is not in the tree")
	}
}

func TestDiffTreesListsWhatChangedBetweenTwoSnapshots(t *testing.T) {
	dir := t.TempDir()
	commitRepo(t, dir)
	writeAt(t, dir, "keep.txt", "one\ntwo\nthree\n")
	writeAt(t, dir, "gone.txt", "bye\n")
	writeAt(t, dir, "moved/old.txt", "line 1\nline 2\nline 3\nline 4\nline 5\n")
	writeAt(t, dir, "dirty.txt", "before\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-qm", "base")
	writeAt(t, dir, "dirty.txt", "dirty before the turn\n")

	start := snapshot(t, dir)
	writeAt(t, dir, "keep.txt", "one\ntwo changed\nthree\n")
	writeAt(t, dir, "fresh/new.txt", "a\nb\n")
	writeAt(t, dir, "blob.bin", "\x00\x01\x02")
	if err := os.Remove(filepath.Join(dir, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "mv", "moved/old.txt", "moved/new.txt")
	runGit(t, dir, "commit", "-qm", "the coder commits", "--", "moved")
	end := snapshot(t, dir)

	got, err := New(dir).DiffTrees(context.Background(), start, end)
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]TreeChange{}
	for _, f := range got.Files {
		byPath[f.Path] = f
	}
	if _, ok := byPath["dirty.txt"]; ok {
		t.Fatal("what was dirty before the turn counts")
	}
	keep := byPath["keep.txt"]
	if keep.Status != "M" || keep.Added != 1 || keep.Removed != 1 || !strings.HasPrefix(keep.Patch, "@@") || !strings.Contains(keep.Patch, "+two changed\n") || strings.Contains(keep.Patch, "diff --git") {
		t.Fatalf("keep.txt reads %+v", keep)
	}
	if f := byPath["fresh/new.txt"]; f.Status != "A" || f.Added != 2 || !strings.Contains(f.Patch, "+a\n+b\n") {
		t.Fatalf("fresh/new.txt reads %+v", f)
	}
	if f := byPath["gone.txt"]; f.Status != "D" || f.Removed != 1 || !strings.Contains(f.Patch, "-bye") {
		t.Fatalf("gone.txt reads %+v", f)
	}
	if f := byPath["moved/new.txt"]; f.Status != "R" || f.From != "moved/old.txt" || f.Patch != "" {
		t.Fatalf("the committed rename reads %+v", f)
	}
	if f := byPath["blob.bin"]; !f.Binary || f.Patch != "" {
		t.Fatalf("the binary file reads %+v", f)
	}
	if len(got.Files) != 5 {
		t.Fatalf("want 5 files, got %+v", got.Files)
	}
}

func TestDiffTreesStaysInsideASubdirectoryProject(t *testing.T) {
	dir := t.TempDir()
	commitRepo(t, dir)
	writeAt(t, dir, "app/a.txt", "a\n")
	writeAt(t, dir, "other/b.txt", "b\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-qm", "base")
	project := filepath.Join(dir, "app")
	start := snapshot(t, project)
	writeAt(t, dir, "app/a.txt", "a changed\n")
	writeAt(t, dir, "other/b.txt", "b changed\n")
	end := snapshot(t, project)
	got, err := New(project).DiffTrees(context.Background(), start, end)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 1 || got.Files[0].Path != "a.txt" {
		t.Fatalf("the project sees %+v", got.Files)
	}
}

func TestDiffTreesRefusesWhatIsNoTree(t *testing.T) {
	dir := t.TempDir()
	commitRepo(t, dir)
	if _, err := New(dir).DiffTrees(context.Background(), "--output=/tmp/x", strings.Repeat("a", 40)); !errors.Is(err, ErrRevision) {
		t.Fatalf("an option shaped tree was taken: %v", err)
	}
}

func TestSplitPatchCutsAtFileHeadersOnly(t *testing.T) {
	patch := "diff --git a/x b/x\n@@ -1 +1 @@\n-diff --git a/y b/y\n+z\ndiff --git a/q b/q\nBinary files differ\n"
	chunks := splitPatch([]byte(patch))
	if len(chunks) != 2 || hunks(chunks[0]) != "@@ -1 +1 @@\n-diff --git a/y b/y\n+z\n" || hunks(chunks[1]) != "" {
		t.Fatalf("chunks %q", chunks)
	}
}
