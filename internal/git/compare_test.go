package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// compareRepo builds a history with a split in it: main gets a base commit,
// a branch grows an addition, a modification, a deletion and two renames on
// top of it, and main moves on with a change of its own after the split.
// It answers the branch name.
func compareRepo(t *testing.T, dir string) {
	t.Helper()
	commitRepo(t, dir)
	runGit(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	writeAt(t, dir, "keep/modify.txt", "one\ntwo\nthree\n")
	writeAt(t, dir, "keep/delete.txt", "gone\n")
	writeAt(t, dir, "keep/exact.txt", "same\ncontent\n")
	writeAt(t, dir, "keep/edited.txt", "line 1\nline 2\nline 3\nline 4\nline 5\nline 6\nline 7\nline 8\nline 9\nline 10\n")
	writeAt(t, dir, "keep/main-only.txt", "base\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-qm", "base")
	runGit(t, dir, "tag", "v1")
	runGit(t, dir, "switch", "-q", "-c", "feature")
	writeAt(t, dir, "keep/modify.txt", "one\ntwo changed\nthree\n")
	writeAt(t, dir, "keep/added.txt", "new\n")
	runGit(t, dir, "rm", "-q", "keep/delete.txt", "keep/exact.txt", "keep/edited.txt")
	writeAt(t, dir, "moved/exact.txt", "same\ncontent\n")
	writeAt(t, dir, "moved/edited.txt", "line 1\nline 2\nline 3\nline 4\nline 5\nline 6\nline 7\nline 8\nline 9\nline 10 edited\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-qm", "feature work")
	runGit(t, dir, "switch", "-q", "main")
	writeAt(t, dir, "keep/main-only.txt", "base moved on\n")
	writeAt(t, dir, "keep/main-new.txt", "only main has this\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-qm", "main moves on")
}

func changesByPath(files []RevisionChange) map[string]RevisionChange {
	byPath := map[string]RevisionChange{}
	for _, f := range files {
		byPath[f.Path] = f
	}
	return byPath
}

func TestCompareSinceTheSplitListsOnlyWhatTheBranchDid(t *testing.T) {
	dir := t.TempDir()
	compareRepo(t, dir)

	got, err := New(dir).Compare(context.Background(), CompareRequest{From: "main", To: "feature", Since: true})
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if !got.Repo || got.From.Name != "main" || got.To.Name != "feature" {
		t.Fatalf("the sides are not named back: %+v", got)
	}
	if got.Base == got.From.SHA {
		t.Fatalf("since the split must measure from the merge base, not from main's tip")
	}
	if base := gitOut(t, dir, "merge-base", "main", "feature"); got.Base != base {
		t.Fatalf("base %s, git says %s", got.Base, base)
	}
	byPath := changesByPath(got.Files)
	if len(byPath) != 5 {
		t.Fatalf("five paths differ since the split, got %d: %+v", len(byPath), got.Files)
	}
	if f := byPath["keep/modify.txt"]; f.Status != "M" || f.Added != 1 || f.Removed != 1 {
		t.Fatalf("the modification: %+v", f)
	}
	if f := byPath["keep/added.txt"]; f.Status != "A" || f.Added != 1 {
		t.Fatalf("the addition: %+v", f)
	}
	if f := byPath["keep/delete.txt"]; f.Status != "D" || f.Removed != 1 {
		t.Fatalf("the deletion: %+v", f)
	}
	if f := byPath["moved/exact.txt"]; f.Status != "R" || f.From != "keep/exact.txt" || f.Added != 0 {
		t.Fatalf("the exact rename must be one entry with its source: %+v", f)
	}
	if f := byPath["moved/edited.txt"]; f.Status != "R" || f.From != "keep/edited.txt" || f.Added != 1 || f.Removed != 1 {
		t.Fatalf("the edited rename must be one entry with its source and its numbers: %+v", f)
	}
	if _, ok := byPath["keep/main-new.txt"]; ok {
		t.Fatalf("what main did after the split is not what the branch did")
	}
}

func TestCompareDirectListsEverythingThatDiffers(t *testing.T) {
	dir := t.TempDir()
	compareRepo(t, dir)

	got, err := New(dir).Compare(context.Background(), CompareRequest{From: "main", To: "feature"})
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if got.Base != got.From.SHA {
		t.Fatalf("a direct comparison measures from the left side itself")
	}
	byPath := changesByPath(got.Files)
	if len(byPath) != 7 {
		t.Fatalf("seven paths differ between the tips, got %d: %+v", len(byPath), got.Files)
	}
	// Seen from main, the file only main has is gone on the branch, and the
	// file main moved on with is modified, which is git's own reading of the
	// two tips.
	if f := byPath["keep/main-new.txt"]; f.Status != "D" {
		t.Fatalf("main's own addition reads as a deletion on the branch: %+v", f)
	}
	if f := byPath["keep/main-only.txt"]; f.Status != "M" {
		t.Fatalf("main's own modification reads as modified: %+v", f)
	}
	want := strings.Fields(gitOut(t, dir, "diff", "--name-only", "main", "feature"))
	if len(want) != len(byPath) {
		t.Fatalf("git names %d paths, the comparison %d", len(want), len(byPath))
	}
	for _, path := range want {
		if _, ok := byPath[path]; !ok {
			t.Fatalf("git names %s, the comparison does not", path)
		}
	}
}

func TestCompareResolvesWhatGitResolvesAndNamesTheSideItRefuses(t *testing.T) {
	dir := t.TempDir()
	compareRepo(t, dir)
	repo := New(dir)

	got, err := repo.Compare(context.Background(), CompareRequest{From: "v1", To: "HEAD"})
	if err != nil {
		t.Fatalf("a tag and HEAD: %v", err)
	}
	if got.From.SHA != strings.TrimSpace(gitOut(t, dir, "rev-parse", "v1^{commit}")) {
		t.Fatalf("the tag resolves to its commit: %+v", got.From)
	}
	if len(got.Files) != 2 {
		t.Fatalf("main moved two files since v1, got %+v", got.Files)
	}
	got, err = repo.Compare(context.Background(), CompareRequest{From: "HEAD~1", To: "main", Since: true})
	if err != nil || len(got.Files) != 2 {
		t.Fatalf("HEAD~1 is a revision like any other: %v %+v", err, got.Files)
	}

	_, err = repo.Compare(context.Background(), CompareRequest{From: "nowhere", To: "main"})
	var refused *RevisionError
	if !errors.As(err, &refused) || refused.Side != "from" || refused.Rev != "nowhere" || !errors.Is(err, ErrRevision) {
		t.Fatalf("an unknown from must be refused by name: %v", err)
	}
	_, err = repo.Compare(context.Background(), CompareRequest{From: "main", To: "--output=/tmp/x"})
	if !errors.As(err, &refused) || refused.Side != "to" {
		t.Fatalf("an option shaped to must be refused as a revision: %v", err)
	}
}

func TestCompareTheSameCommitAnswersNothing(t *testing.T) {
	dir := t.TempDir()
	compareRepo(t, dir)

	got, err := New(dir).Compare(context.Background(), CompareRequest{From: "main", To: "main", Since: true})
	if err != nil || len(got.Files) != 0 || got.Base != got.To.SHA {
		t.Fatalf("main against main: %v %+v", err, got)
	}
	// Since the split with nothing on the right side since it: v1 is behind
	// main, so main brought nothing to v1.
	got, err = New(dir).Compare(context.Background(), CompareRequest{From: "main", To: "v1", Since: true})
	if err != nil || len(got.Files) != 0 {
		t.Fatalf("a tag behind its branch changed nothing since the split: %v %+v", err, got)
	}
}

func TestCompareRefusesRevisionsWithoutSharedHistory(t *testing.T) {
	dir := t.TempDir()
	compareRepo(t, dir)
	runGit(t, dir, "switch", "-q", "--orphan", "island")
	writeAt(t, dir, "island.txt", "alone\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-qm", "island")

	_, err := New(dir).Compare(context.Background(), CompareRequest{From: "main", To: "island", Since: true})
	if !errors.Is(err, ErrNoSplit) {
		t.Fatalf("no merge base must say so: %v", err)
	}
	got, err := New(dir).Compare(context.Background(), CompareRequest{From: "main", To: "island"})
	if err != nil || len(got.Files) == 0 {
		t.Fatalf("a direct comparison needs no shared history: %v %+v", err, got)
	}
}

func TestCompareStaysInsideASubdirectoryProject(t *testing.T) {
	dir := t.TempDir()
	compareRepo(t, dir)
	sub := dir + "/keep"

	got, err := New(sub).Compare(context.Background(), CompareRequest{From: "main", To: "feature", Since: true})
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	byPath := changesByPath(got.Files)
	for path := range byPath {
		if strings.HasPrefix(path, "keep/") || strings.HasPrefix(path, "moved/") {
			t.Fatalf("a path is not relative to the project: %s", path)
		}
	}
	if f := byPath["modify.txt"]; f.Status != "M" || f.Added != 1 {
		t.Fatalf("the project's own file, by its own path: %+v", f)
	}
	if _, ok := byPath["exact.txt"]; !ok {
		t.Fatalf("a file moved out of the project is a deletion here: %+v", got.Files)
	}
}

func TestCompareWithoutARepositoryOrACommitAnswersNoRepo(t *testing.T) {
	dir := t.TempDir()
	got, err := New(dir).Compare(context.Background(), CompareRequest{From: "a", To: "b"})
	if err != nil || got.Repo {
		t.Fatalf("no repository: %v %+v", err, got)
	}
	commitRepo(t, dir)
	got, err = New(dir).Compare(context.Background(), CompareRequest{})
	if err != nil || got.Repo {
		t.Fatalf("no commit yet: %v %+v", err, got)
	}
}

func TestDefaultCompareMeasuresABranchAgainstMainAndMainAgainstItsLastTag(t *testing.T) {
	dir := t.TempDir()
	compareRepo(t, dir)
	repo := New(dir)

	runGit(t, dir, "switch", "-q", "feature")
	if got := repo.DefaultCompare(context.Background()); got.From != "main" || got.To != "feature" {
		t.Fatalf("on a branch the preset is main to the branch: %+v", got)
	}
	runGit(t, dir, "switch", "-q", "main")
	if got := repo.DefaultCompare(context.Background()); got.From != "v1" || got.To != "main" {
		t.Fatalf("on main the preset is the last tag to main: %+v", got)
	}
	// A tag at HEAD itself is not a place to measure from, the one before it is.
	runGit(t, dir, "tag", "v2")
	if got := repo.DefaultCompare(context.Background()); got.From != "v1" || got.To != "main" {
		t.Fatalf("a tag on HEAD is skipped for the one before: %+v", got)
	}
	// An empty request takes the preset, and the answer names it.
	got, err := repo.Compare(context.Background(), CompareRequest{Since: true})
	if err != nil || got.From.Name != "v1" || got.To.Name != "main" || len(got.Files) != 2 {
		t.Fatalf("the preset answers as a comparison: %v %+v", err, got)
	}
}

func TestDefaultCompareWithoutATagFallsBackToTheCommitBefore(t *testing.T) {
	dir := t.TempDir()
	commitRepo(t, dir)
	writeAt(t, dir, "a.txt", "one\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-qm", "first")
	repo := New(dir)
	head := strings.TrimSpace(gitOut(t, dir, "symbolic-ref", "--short", "HEAD"))
	if got := repo.DefaultCompare(context.Background()); got.From != head || got.To != head {
		t.Fatalf("one commit compares with itself: %+v", got)
	}
	writeAt(t, dir, "a.txt", "two\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-qm", "second")
	if got := repo.DefaultCompare(context.Background()); got.From != head+"~1" || got.To != head {
		t.Fatalf("without a tag the commit before HEAD: %+v", got)
	}
	runGit(t, dir, "switch", "-q", "--detach")
	if got := repo.DefaultCompare(context.Background()); got.From != "HEAD~1" || got.To != "HEAD" {
		t.Fatalf("detached is HEAD: %+v", got)
	}
}

// staleMain builds the clone somebody made long ago: the remote's HEAD names
// name, the local branch of it stands where the clone left it, one commit
// after the tag v1, and the remote's one moved on by two commits another
// working copy pushed, fetched here, so only origin/<name> knows them. The
// branch feature starts on origin/<name> with a commit of its own. It answers
// the clone and the other working copy.
func staleMain(t *testing.T, name string) (string, string) {
	t.Helper()
	other := t.TempDir()
	commitRepo(t, other)
	runGit(t, other, "symbolic-ref", "HEAD", "refs/heads/"+name)
	for _, file := range []string{"a.txt", "b.txt"} {
		writeAt(t, other, file, file+"\n")
		runGit(t, other, "add", "-A")
		runGit(t, other, "commit", "-qm", file)
		if file == "a.txt" {
			runGit(t, other, "tag", "v1")
		}
	}
	remote := t.TempDir()
	runGit(t, remote, "init", "-q", "--bare")
	runGit(t, remote, "symbolic-ref", "HEAD", "refs/heads/"+name)
	runGit(t, other, "remote", "add", "origin", remote)
	runGit(t, other, "push", "-q", "-u", "origin", name, "v1")
	work := cloneOf(t, remote)
	for _, file := range []string{"c.txt", "d.txt"} {
		writeAt(t, other, file, file+"\n")
		runGit(t, other, "add", "-A")
		runGit(t, other, "commit", "-qm", file)
	}
	runGit(t, other, "push", "-q", "origin", name)
	runGit(t, work, "fetch", "-q", "origin")
	runGit(t, work, "switch", "-q", "-c", "feature", "origin/"+name)
	writeAt(t, work, "f.txt", "f\n")
	runGit(t, work, "add", "-A")
	runGit(t, work, "commit", "-qm", "feature")
	return work, other
}

// pushOne commits a file in dir and pushes it to the remote's branch name.
func pushOne(t *testing.T, dir, name, file string) {
	t.Helper()
	writeAt(t, dir, file, file+"\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-qm", file)
	runGit(t, dir, "push", "-q", "origin", name)
}

func TestDefaultCompareMeasuresAgainstTheFresherCopyOfMain(t *testing.T) {
	work, other := staleMain(t, "main")
	repo := New(work)
	from := func() string { return repo.DefaultCompare(context.Background()).From }

	if got := from(); got != "origin/main" {
		t.Fatalf("a local main behind the remote's is no base: %q", got)
	}
	runGit(t, work, "branch", "-f", "main", "origin/main")
	if got := from(); got != "main" {
		t.Fatalf("a local main equal to the remote's stays the base: %q", got)
	}
	runGit(t, work, "switch", "-q", "main")
	writeAt(t, work, "local.txt", "local\n")
	runGit(t, work, "add", "-A")
	runGit(t, work, "commit", "-qm", "local")
	runGit(t, work, "switch", "-q", "feature")
	if got := from(); got != "main" {
		t.Fatalf("a local main ahead with commits of its own stays the base: %q", got)
	}
	pushOne(t, other, "main", "e.txt")
	runGit(t, work, "fetch", "-q", "origin")
	if got := from(); got != "origin/main" {
		t.Fatalf("a local main that went its own way is no base: %q", got)
	}
	runGit(t, work, "branch", "-D", "-q", "main")
	if got := from(); got != "origin/main" {
		t.Fatalf("without a local main the remote's is the base: %q", got)
	}
}

func TestDefaultCompareWithoutTheRemotesHEADKeepsTheFreshnessRule(t *testing.T) {
	for _, name := range []string{"main", "master"} {
		work, _ := staleMain(t, name)
		runGit(t, work, "remote", "set-head", "origin", "-d")
		repo := New(work)
		if got := repo.DefaultCompare(context.Background()); got.From != "origin/"+name || got.To != "feature" {
			t.Fatalf("a stale local %s is no base without origin/HEAD: %+v", name, got)
		}
		runGit(t, work, "branch", "-f", name, "origin/"+name)
		if got := repo.DefaultCompare(context.Background()); got.From != name {
			t.Fatalf("a fresh local %s is the base without origin/HEAD: %+v", name, got)
		}
		runGit(t, work, "remote", "remove", "origin")
		runGit(t, work, "branch", "-f", name, name+"~3")
		if got := repo.DefaultCompare(context.Background()); got.From != name {
			t.Fatalf("without a remote the local %s is the base: %+v", name, got)
		}
	}
}

func TestDefaultCompareOnMainWithoutItsUpstreamOrDetachedMeasuresFromTheLastTag(t *testing.T) {
	work, _ := staleMain(t, "main")
	repo := New(work)
	runGit(t, work, "switch", "-q", "main")
	tracked := gitOut(t, work, "rev-parse", "origin/main")
	runGit(t, work, "update-ref", "-d", "refs/remotes/origin/main")
	if got := repo.DefaultCompare(context.Background()); got.From != "v1" || got.To != "main" {
		t.Fatalf("on main whose upstream is gone, the tag before it: %+v", got)
	}
	if got, err := repo.Since(context.Background()); err != nil || got.From.Name != "v1" {
		t.Fatalf("a gone upstream is no error: %v %+v", err, got)
	}
	runGit(t, work, "update-ref", "refs/remotes/origin/main", tracked)
	runGit(t, work, "branch", "-q", "--unset-upstream")
	if got := repo.DefaultCompare(context.Background()); got.From != "v1" || got.To != "main" {
		t.Fatalf("on main without an upstream, stale or not, the tag before it: %+v", got)
	}
	runGit(t, work, "switch", "-q", "--detach", "feature")
	if got := repo.DefaultCompare(context.Background()); got.From != "v1" || got.To != "HEAD" {
		t.Fatalf("detached, the tag before it: %+v", got)
	}
	runGit(t, work, "switch", "-q", "-c", "trunk")
	runGit(t, work, "branch", "-D", "-q", "main", "feature")
	runGit(t, work, "remote", "remove", "origin")
	runGit(t, work, "tag", "-d", "v1")
	if got := repo.DefaultCompare(context.Background()); got.From != "trunk~1" || got.To != "trunk" {
		t.Fatalf("without any main the commit before: %+v", got)
	}
}

// On the main branch the pair is measured against the upstream it follows,
// every other branch against the main branch, an upstream of its own or not.
func TestDefaultCompareMeasuresMainAgainstItsUpstream(t *testing.T) {
	work, _ := staleMain(t, "main")
	repo := New(work)
	runGit(t, work, "switch", "-q", "main")
	if got := repo.DefaultCompare(context.Background()); got.From != "origin/main" || got.To != "main" {
		t.Fatalf("on main its upstream: %+v", got)
	}
	runGit(t, work, "switch", "-q", "-c", "develop")
	runGit(t, work, "push", "-q", "-u", "origin", "develop")
	if got := repo.DefaultCompare(context.Background()); got.From != "origin/main" || got.To != "develop" {
		t.Fatalf("another branch with an upstream of its own is measured against main: %+v", got)
	}
}

func TestDefaultCompareOfAWorktreeFollowsAFetchOfTheMainCopy(t *testing.T) {
	work, other := staleMain(t, "main")
	runGit(t, work, "branch", "-f", "main", "origin/main")
	tree := filepath.Join(t.TempDir(), "tree")
	runGit(t, work, "worktree", "add", "-q", "-b", "side", tree, "origin/main")
	writeAt(t, tree, "s.txt", "s\n")
	runGit(t, tree, "add", "-A")
	runGit(t, tree, "commit", "-qm", "side")
	repo := New(tree)
	if got := repo.DefaultCompare(context.Background()); got.From != "main" || got.To != "side" {
		t.Fatalf("the worktree measures against the fresh main: %+v", got)
	}
	pushOne(t, other, "main", "e.txt")
	runGit(t, work, "fetch", "-q", "origin")
	if got := repo.DefaultCompare(context.Background()); got.From != "origin/main" {
		t.Fatalf("a fetch in the main copy leaves its main behind for the worktree too: %+v", got)
	}
}

// staleDevelop is staleMain with an integration branch: develop leaves
// origin's main with a commit of its own, the clone keeps a local develop from
// before the other working copy pushed a second one, and feature starts anew
// on origin's develop with a commit of its own. The local main stays stale. It
// answers the clone and the other working copy.
func staleDevelop(t *testing.T) (string, string) {
	t.Helper()
	work, other := staleMain(t, "main")
	runGit(t, other, "switch", "-q", "-c", "develop")
	pushOne(t, other, "develop", "g.txt")
	runGit(t, work, "fetch", "-q", "origin")
	runGit(t, work, "branch", "-q", "--no-track", "develop", "origin/develop")
	pushOne(t, other, "develop", "h.txt")
	runGit(t, work, "fetch", "-q", "origin")
	runGit(t, work, "switch", "-q", "-C", "feature", "origin/develop")
	writeAt(t, work, "f.txt", "f\n")
	runGit(t, work, "add", "-A")
	runGit(t, work, "commit", "-qm", "feature")
	return work, other
}

func TestDefaultCompareMeasuresAgainstTheFresherCopyOfTheBranchItMergesInto(t *testing.T) {
	work, other := staleDevelop(t)
	repo := New(work)
	into := repo.MergingInto("feature", "develop")
	from := func(r *Repo) string { return r.DefaultCompare(context.Background()).From }

	if got := into.DefaultCompare(context.Background()); got.From != "origin/develop" || got.To != "feature" {
		t.Fatalf("a local develop behind origin's is no base: %+v", got)
	}
	runGit(t, work, "branch", "-f", "develop", "origin/develop")
	if got := from(into); got != "develop" {
		t.Fatalf("a local develop equal to origin's is the base: %q", got)
	}
	runGit(t, work, "switch", "-q", "develop")
	writeAt(t, work, "local.txt", "local\n")
	runGit(t, work, "add", "-A")
	runGit(t, work, "commit", "-qm", "local")
	runGit(t, work, "switch", "-q", "feature")
	if got := from(into); got != "develop" {
		t.Fatalf("a local develop ahead with commits of its own stays the base: %q", got)
	}
	pushOne(t, other, "develop", "i.txt")
	runGit(t, work, "fetch", "-q", "origin")
	if got := from(into); got != "origin/develop" {
		t.Fatalf("a local develop that went its own way is no base: %q", got)
	}
	runGit(t, work, "branch", "-D", "-q", "develop")
	if got := from(into); got != "origin/develop" {
		t.Fatalf("without a local develop origin's is the base: %q", got)
	}
	for _, other := range []*Repo{repo, repo.MergingInto("side", "develop"), repo.MergingInto("feature", "gone"), repo.MergingInto("feature", "feature"), repo.MergingInto("", "develop")} {
		if got := from(other); got != "origin/main" {
			t.Fatalf("without a target of this branch here the main branch is the base: %q", got)
		}
	}
	runGit(t, work, "branch", "-q", "develop", "origin/develop~1")
	runGit(t, work, "remote", "remove", "origin")
	if got := from(into); got != "develop" {
		t.Fatalf("without a remote the local develop is the base: %q", got)
	}
}

func TestDefaultCompareReadsTheTargetAsABranchAlone(t *testing.T) {
	work, other := staleDevelop(t)
	repo := New(work)
	ctx := context.Background()
	runGit(t, work, "branch", "-f", "develop", "origin/develop")
	runGit(t, work, "tag", "develop", "main")
	named := func(name string) []*Repo {
		return []*Repo{repo.MergingInto("feature", name), repo.MainNamed("feature", name)}
	}
	for _, r := range named("develop") {
		got := r.DefaultCompare(ctx)
		if sha, err := repo.Resolve(ctx, got.From); got.From != "heads/develop" || err != nil || sha != gitOut(t, work, "rev-parse", "refs/heads/develop") {
			t.Fatalf("a tag of the same name is no base: %+v %s %v", got, sha, err)
		}
	}
	runGit(t, work, "branch", "-D", "-q", "develop")
	runGit(t, work, "branch", "-q", "--no-track", "origin/develop", "main")
	for _, r := range named("develop") {
		got := r.DefaultCompare(ctx)
		if sha, err := repo.Resolve(ctx, got.From); got.From != "remotes/origin/develop" || err != nil || sha != gitOut(t, work, "rev-parse", "refs/remotes/origin/develop") {
			t.Fatalf("a local branch named like origin's is no base: %+v %s %v", got, sha, err)
		}
	}
	runGit(t, other, "push", "-q", "origin", "develop:refs/heads/team/x")
	runGit(t, work, "fetch", "-q", "origin")
	hostile := []string{"team", "", "-develop", "--output=x", "develop..main", "develop...main", "develop@{1}", "@{-1}", "develop~1", "develop^", "develop^{tree}",
		"@", "HEAD", "dev*", "devel?p", "[d]evelop", "refs/remotes/origin/develop", ":/f", "develop:x", "develop.lock", ".develop", "develop/",
		"develop.", "team//x", " develop", "develop\n", "../develop", "team/../develop", "develop\x00x", "develop\\x"}
	for _, name := range hostile {
		for _, r := range named(name) {
			if got := r.DefaultCompare(ctx); got.From != "origin/main" || got.To != "feature" {
				t.Fatalf("the branch %q is none here, origin/HEAD's main branch is the base: %+v", name, got)
			}
		}
	}
}

func TestDefaultCompareTakesTheMainBranchTheCallerNamesBeforeOriginsHEAD(t *testing.T) {
	work, other := staleDevelop(t)
	repo := New(work)
	from := func(r *Repo) string { return r.DefaultCompare(context.Background()).From }
	named := repo.MainNamed("feature", "develop")

	if got := from(named); got != "origin/develop" {
		t.Fatalf("a local develop behind origin's is no main branch: %q", got)
	}
	runGit(t, work, "branch", "-f", "develop", "origin/develop")
	if got := from(named); got != "develop" {
		t.Fatalf("a local develop equal to origin's is the main branch: %q", got)
	}
	pushOne(t, other, "develop", "i.txt")
	runGit(t, work, "fetch", "-q", "origin")
	if got := from(named); got != "origin/develop" {
		t.Fatalf("a local develop behind origin's after a fetch is no main branch: %q", got)
	}
	if got := from(repo.MainNamed("feature", "main")); got != "origin/main" || got != from(repo) {
		t.Fatalf("the main branch origin/HEAD names measures as before: %q", got)
	}
	for _, r := range []*Repo{repo.MainNamed("side", "develop"), repo.MainNamed("feature", "gone"), repo.MainNamed("feature", ""), repo.MainNamed("", "develop")} {
		if got := from(r); got != "origin/main" {
			t.Fatalf("without a main branch of this branch here origin/HEAD's is the base: %q", got)
		}
	}
	runGit(t, work, "switch", "-q", "--track", "-C", "develop", "origin/develop")
	onDevelop := repo.MainNamed("develop", "develop")
	if got := onDevelop.DefaultCompare(context.Background()); got.From != "origin/develop" || got.To != "develop" || from(repo) != "origin/main" {
		t.Fatalf("the main branch itself is measured against its upstream, not origin/HEAD's: %+v", got)
	}
	runGit(t, work, "update-ref", "refs/heads/origin/develop", "HEAD")
	if got := from(onDevelop); got != "remotes/origin/develop" {
		t.Fatalf("a local branch named like the upstream never stands in for it: %q", got)
	}
	runGit(t, work, "branch", "-q", "--unset-upstream")
	if got := from(onDevelop); got != "v1" {
		t.Fatalf("the main branch itself without an upstream is measured from its newest tag, never against itself: %q", got)
	}
	runGit(t, work, "tag", "-d", "v1")
	if got := from(onDevelop); got != "develop~1" {
		t.Fatalf("the main branch itself without a tag is measured from the commit before: %q", got)
	}
}

// worktreeOnFeature stands on the branch of compareRepo with work on top that
// no commit holds: a modification, a staged addition, a file gone from the
// disk, and untracked files of every kind the listing has to cope with, an
// ignored one among them.
func worktreeOnFeature(t *testing.T, dir string) {
	t.Helper()
	compareRepo(t, dir)
	runGit(t, dir, "switch", "-q", "feature")
	writeAt(t, dir, "keep/modify.txt", "one\ntwo changed\nthree\nfour\n")
	writeAt(t, dir, "staged.txt", "staged\n")
	runGit(t, dir, "add", "staged.txt")
	if err := os.Remove(filepath.Join(dir, "keep/main-only.txt")); err != nil {
		t.Fatal(err)
	}
	writeAt(t, dir, "loose/new.txt", "a\nb\nc")
	writeAt(t, dir, "loose/blob.bin", "bin\x00ary\n")
	writeAt(t, dir, "keep/extra.txt", "x\ny\n")
	writeAt(t, dir, "loose/noise.log", "ignored\n")
	writeAt(t, dir, ".git/info/exclude", "*.log\n")
	if err := os.Symlink(filepath.Join(dir, "keep/modify.txt"), filepath.Join(dir, "loose/link")); err != nil {
		t.Fatal(err)
	}
}

func TestCompareWithTheWorkingCopyListsWhatNoCommitHolds(t *testing.T) {
	dir := t.TempDir()
	worktreeOnFeature(t, dir)

	got, err := New(dir).Compare(context.Background(), CompareRequest{From: "main", Since: true, Worktree: true})
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if !got.Worktree || got.To.Name != "" || got.To.SHA != "" || got.From.Name != "main" {
		t.Fatalf("the working copy has no name and no commit: %+v", got)
	}
	if base := gitOut(t, dir, "merge-base", "main", "HEAD"); got.Base != base {
		t.Fatalf("since the split measures from the merge base with HEAD %s, got %s", base, got.Base)
	}
	byPath := changesByPath(got.Files)
	if f := byPath["keep/modify.txt"]; f.Status != "M" || f.Added != 2 || f.Removed != 1 {
		t.Fatalf("the modification counts against the base, not the branch tip: %+v", f)
	}
	if f := byPath["staged.txt"]; f.Status != "A" || f.Added != 1 {
		t.Fatalf("a staged addition is a change of the working copy: %+v", f)
	}
	if f := byPath["keep/main-only.txt"]; f.Status != "D" || f.Removed != 1 {
		t.Fatalf("a file gone from the disk is deleted: %+v", f)
	}
	if f := byPath["moved/edited.txt"]; f.Status != "R" || f.From != "keep/edited.txt" {
		t.Fatalf("the branch's committed rename stays one entry: %+v", f)
	}
	if f := byPath["loose/new.txt"]; f.Status != "?" || f.Added != 3 || f.Removed != 0 || f.Binary {
		t.Fatalf("an untracked file counts every line, the last one without its newline too: %+v", f)
	}
	if f := byPath["loose/blob.bin"]; f.Status != "?" || !f.Binary || f.Added != 0 {
		t.Fatalf("an untracked binary file counts nothing and says why: %+v", f)
	}
	if f, ok := byPath["loose/link"]; !ok || f.Added != 0 || f.Binary {
		t.Fatalf("an untracked symlink is listed and never followed: %+v", f)
	}
	if _, ok := byPath["loose/noise.log"]; ok {
		t.Fatalf("an ignored file is not a change")
	}
	tracked := strings.Fields(gitOut(t, dir, "diff", "--name-only", "-M", got.Base))
	untracked := strings.Fields(gitOut(t, dir, "ls-files", "--others", "--exclude-standard"))
	if len(got.Files) != len(tracked)+len(untracked) {
		t.Fatalf("git names %d tracked and %d untracked paths, the comparison %d: %+v", len(tracked), len(untracked), len(got.Files), got.Files)
	}
}

func TestCompareWithTheWorkingCopyDirectlyMeasuresFromTheLeftSide(t *testing.T) {
	dir := t.TempDir()
	worktreeOnFeature(t, dir)

	got, err := New(dir).Compare(context.Background(), CompareRequest{From: "main", Worktree: true})
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if got.Base != got.From.SHA || got.Base != gitOut(t, dir, "rev-parse", "main") {
		t.Fatalf("a direct comparison measures from main itself: %+v", got)
	}
	byPath := changesByPath(got.Files)
	if f := byPath["keep/main-new.txt"]; f.Status != "D" {
		t.Fatalf("what only main has reads as gone from the working copy: %+v", f)
	}
	if f := byPath["loose/new.txt"]; f.Status != "?" || f.Added != 3 {
		t.Fatalf("the untracked file: %+v", f)
	}

	_, err = New(dir).Compare(context.Background(), CompareRequest{From: "nowhere", Worktree: true})
	var refused *RevisionError
	if !errors.As(err, &refused) || refused.Side != "from" {
		t.Fatalf("an unknown from is refused by name with the working copy too: %v", err)
	}
	got, err = New(dir).Compare(context.Background(), CompareRequest{To: "--output=/tmp/x", Worktree: true, Since: true})
	if err != nil || !got.Worktree || got.To.Name != "" {
		t.Fatalf("the working copy never reads To: %v %+v", err, got)
	}
}

func TestCompareWithTheWorkingCopyStaysInsideASubdirectoryProject(t *testing.T) {
	dir := t.TempDir()
	worktreeOnFeature(t, dir)

	got, err := New(filepath.Join(dir, "keep")).Compare(context.Background(), CompareRequest{From: "main", Since: true, Worktree: true})
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	byPath := changesByPath(got.Files)
	if f := byPath["extra.txt"]; f.Status != "?" || f.Added != 2 {
		t.Fatalf("the project's own untracked file, by its own path and counted: %+v", f)
	}
	if f := byPath["modify.txt"]; f.Status != "M" {
		t.Fatalf("the project's own modification: %+v", f)
	}
	for path := range byPath {
		if strings.HasPrefix(path, "loose/") || strings.HasPrefix(path, "keep/") || path == "staged.txt" {
			t.Fatalf("a path outside the project or not relative to it: %s", path)
		}
	}
}

func TestSplitPointIsWhereHEADLeftTheRevision(t *testing.T) {
	dir := t.TempDir()
	compareRepo(t, dir)
	runGit(t, dir, "switch", "-q", "feature")
	repo := New(dir)

	base, at, err := repo.SplitPoint(context.Background(), "main")
	if err != nil {
		t.Fatalf("split from main: %v", err)
	}
	if at != gitOut(t, dir, "rev-parse", "main") || base != gitOut(t, dir, "merge-base", "main", "HEAD") || base == at {
		t.Fatalf("main moved on after the split, so the split is the merge base and not main's tip: base %s at %s", base, at)
	}
	base, at, err = repo.SplitPoint(context.Background(), "v1")
	if err != nil || base != at || at != gitOut(t, dir, "rev-parse", "v1^{commit}") {
		t.Fatalf("an ancestor of HEAD is its own split: %v %s %s", err, base, at)
	}
	for _, rev := range []string{"nowhere", "--output=/tmp/x", ""} {
		if _, _, err := repo.SplitPoint(context.Background(), rev); !errors.Is(err, ErrRevision) {
			t.Fatalf("%q must be refused as a revision: %v", rev, err)
		}
	}
	runGit(t, dir, "switch", "-q", "--orphan", "island")
	writeAt(t, dir, "island.txt", "alone\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-qm", "island")
	if _, _, err := repo.SplitPoint(context.Background(), "main"); !errors.Is(err, ErrNoSplit) {
		t.Fatalf("no shared history has no split: %v", err)
	}
}

func TestParseNameStatusReadsRenamesAndACutAnswer(t *testing.T) {
	files, cut := parseNameStatus([]byte("M\x00a.txt\x00R095\x00old.txt\x00new.txt\x00A\x00b.txt\x00"))
	if cut || len(files) != 3 {
		t.Fatalf("three entries, none cut: %v %+v", cut, files)
	}
	if files[1].Status != "R" || files[1].From != "old.txt" || files[1].Path != "new.txt" {
		t.Fatalf("the rename: %+v", files[1])
	}
	files, cut = parseNameStatus([]byte("M\x00a.txt\x00R095\x00old.txt\x00ne"))
	if !cut || len(files) != 1 || files[0].Path != "a.txt" {
		t.Fatalf("a cut answer keeps the whole entries and says so: %v %+v", cut, files)
	}
	if files, cut := parseNameStatus(nil); cut || len(files) != 0 {
		t.Fatalf("nothing differs: %v %+v", cut, files)
	}
}
