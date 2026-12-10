package git

import (
	"context"
	"testing"
)

// A base picked for the branch HEAD is on comes before every suggestion, the
// target a change request merges into included, in the pair, in a
// comparison that names no left side and in Since, whose counts are git's for
// that base. Another branch and a detached HEAD keep their own picks, and a
// pick git no longer resolves or that shares no history with HEAD gives way
// to the suggestion and is named as gone.
func TestAPickedBaseComesBeforeTheSuggestion(t *testing.T) {
	work, _ := staleDevelop(t)
	ctx := context.Background()
	runGit(t, work, "tag", "start", "origin/develop~1")
	picked := New(work).MergingInto("feature", "develop").Picked(map[string]string{"feature": "start", "side": "origin/main", "": "v0"})

	if got := picked.DefaultCompare(ctx); got.From != "start" || got.To != "feature" || !got.Picked || got.Gone != "" {
		t.Fatalf("the pick for feature is its base before the branch it merges into: %+v", got)
	}
	since, err := picked.Since(ctx)
	if err != nil || since.From.Name != "start" || !since.Picked || since.Base != gitOut(t, work, "rev-parse", "start") || since.Commits != 2 {
		t.Fatalf("Since counts from the pick, two commits: %v %+v", err, since)
	}
	pair, err := picked.Compare(ctx, CompareRequest{Since: true, Worktree: true})
	if err != nil || pair.From.Name != "start" || !pair.Picked || pair.Gone != "" {
		t.Fatalf("a comparison without a left side takes the pick: %v %+v", err, pair)
	}
	if named, err := picked.Compare(ctx, CompareRequest{From: "origin/main", Since: true, Worktree: true}); err != nil || named.From.Name != "origin/main" || named.Picked {
		t.Fatalf("a named left side is no pick: %v %+v", err, named)
	}

	runGit(t, work, "switch", "-q", "-c", "side")
	if got := picked.DefaultCompare(ctx); got.From != "origin/main" || !got.Picked {
		t.Fatalf("another branch has its own pick: %+v", got)
	}
	runGit(t, work, "switch", "-q", "-c", "plain", "feature")
	if got := picked.DefaultCompare(ctx); got.From != "origin/main" || got.Picked || got.Gone != "" {
		t.Fatalf("a branch without a pick gets the suggestion: %+v", got)
	}
	runGit(t, work, "switch", "-q", "--detach", "feature")
	runGit(t, work, "tag", "v0", "origin/main")
	if got := picked.DefaultCompare(ctx); got.From != "v0" || got.To != "HEAD" || !got.Picked {
		t.Fatalf("a detached HEAD keeps a pick of its own: %+v", got)
	}

	runGit(t, work, "switch", "-q", "feature")
	runGit(t, work, "tag", "-d", "start")
	if got := picked.DefaultCompare(ctx); got.From != "origin/develop" || got.Picked || got.Gone != "start" {
		t.Fatalf("a pick git no longer resolves gives way to the suggestion: %+v", got)
	}
	if since, err := picked.Since(ctx); err != nil || since.From.Name != "origin/develop" || since.Gone != "start" {
		t.Fatalf("Since names the pick gone: %v %+v", err, since)
	}
	runGit(t, work, "switch", "-q", "--orphan", "lonely")
	runGit(t, work, "commit", "-q", "--allow-empty", "-m", "lonely")
	runGit(t, work, "switch", "-q", "feature")
	unrelated := New(work).Picked(map[string]string{"feature": "lonely"})
	if got := unrelated.DefaultCompare(ctx); got.From != "origin/main" || got.Gone != "lonely" {
		t.Fatalf("a pick without shared history gives way to the suggestion: %+v", got)
	}
}

// On main a picked base comes before its upstream too, and a pick gone gives
// way to the upstream and is named.
func TestAPickedBaseComesBeforeTheUpstreamOfMain(t *testing.T) {
	work, _ := staleMain(t, "main")
	ctx := context.Background()
	runGit(t, work, "switch", "-q", "main")
	if got := New(work).Picked(map[string]string{"main": "v1"}).DefaultCompare(ctx); got.From != "v1" || got.To != "main" || !got.Picked || got.Gone != "" {
		t.Fatalf("the pick for main is its base before its upstream: %+v", got)
	}
	if got := New(work).Picked(map[string]string{"main": "nowhere"}).DefaultCompare(ctx); got.From != "origin/main" || got.Picked || got.Gone != "nowhere" {
		t.Fatalf("a pick gone gives way to the upstream: %+v", got)
	}
}

// HeadBranch names the branch below refs/heads as git status does, also where
// a tag of the same name makes git's short name heads/<name>, and a detached
// HEAD as "".
func TestHeadBranchNamesTheBranchAsGitStatusDoes(t *testing.T) {
	dir := t.TempDir()
	compareRepo(t, dir)
	ctx := context.Background()
	runGit(t, dir, "switch", "-q", "feature")
	runGit(t, dir, "tag", "feature", "main")
	if got, err := New(dir).HeadBranch(ctx); err != nil || got != "feature" {
		t.Fatalf("a branch beside a tag of its name: %q %v", got, err)
	}
	runGit(t, dir, "switch", "-q", "--detach", "main")
	if got, err := New(dir).HeadBranch(ctx); err != nil || got != "" {
		t.Fatalf("a detached HEAD: %q %v", got, err)
	}
	if _, err := New(t.TempDir()).HeadBranch(ctx); err == nil {
		t.Fatal("a directory without a repository answers an error")
	}
}
