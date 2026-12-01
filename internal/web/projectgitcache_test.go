package web

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/marein/dev-cockpit/internal/git"
	"github.com/marein/dev-cockpit/internal/project"
)

// gitCalls puts a git in front of the real one that writes every call it
// passes on into a log, and answers a reader of the calls made since the last
// read.
func gitCalls(t *testing.T) func() []string {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	shim := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + log + "\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(shim), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	seen := 0
	return func() []string {
		t.Helper()
		data, err := os.ReadFile(log)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
		if len(data) == 0 {
			lines = nil
		}
		calls := lines[seen:]
		seen = len(lines)
		return calls
	}
}

// branchRepo is a repository on a branch work, one commit past main, with
// one uncommitted file.
func branchRepo(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.email", "t@example.com"},
		{"config", "user.name", "t"},
		{"config", "commit.gpgsign", "false"},
		{"commit", "-q", "--allow-empty", "-m", "base"},
		{"switch", "-q", "-c", "work"},
	} {
		gitIn(t, dir, args...)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "a.txt")
	gitIn(t, dir, "commit", "-q", "-m", "work")
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("two\nlines\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
}

// pairCalls are the calls of a read of the pair, the expensive part a status
// alone never makes.
func pairCalls(calls []string) int {
	n := 0
	for _, call := range calls {
		if strings.Contains(call, " diff ") || strings.Contains(call, " merge-base ") || strings.Contains(call, " rev-list ") {
			n++
		}
	}
	return n
}

// The aside reads a working copy once per fingerprint. While the poller holds
// one, a second request, of the same tab or another one, runs no git command
// at all; without it the request takes a status and skips the pair when the
// fingerprint held. A round in which the working copy moved costs one read
// however many requests it sends, and a write of the cockpit itself makes
// the next request look again before the poller's next round.
func TestTheAsideReadsAnUnchangedWorkingCopyOnce(t *testing.T) {
	dir := t.TempDir()
	branchRepo(t, dir)
	calls := gitCalls(t)
	p := project.Project{Name: "app", Path: dir}
	var cache projectGitCache
	ctx := context.Background()

	first := cache.read(ctx, p)
	if !first.ok || first.glance.Summary.Branch.Name != "work" || first.since.Commits != 1 || first.since.Changed != 2 {
		t.Fatalf("the first read: %+v", first)
	}
	if made := calls(); pairCalls(made) == 0 {
		t.Fatalf("the first read did not read the pair: %v", made)
	}
	again := cache.read(ctx, p)
	if made := calls(); len(made) == 0 || pairCalls(made) != 0 || again.since.Changed != 2 {
		t.Fatalf("without a poller a second read takes a status and no pair: %v", made)
	}

	run := cache.startPoll()
	print, _ := git.New(dir).Fingerprint(ctx)
	cache.poll(run, p, print)
	calls()
	if got := cache.read(ctx, p); !got.ok || got.since.Changed != 2 {
		t.Fatalf("the polled read: %+v", got)
	}
	if made := calls(); len(made) != 0 {
		t.Fatalf("a second request for an unchanged working copy ran git: %v", made)
	}

	if err := os.WriteFile(filepath.Join(dir, "c.txt"), []byte("three\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	moved, _ := git.New(dir).Fingerprint(ctx)
	cache.poll(run, p, moved)
	calls()
	var wg sync.WaitGroup
	reads := make([]projectGitRead, 6)
	for i := range reads {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			reads[i] = cache.read(ctx, p)
		}(i)
	}
	wg.Wait()
	made := calls()
	statuses := 0
	for _, call := range made {
		if strings.Contains(call, " status ") {
			statuses++
		}
	}
	if statuses != 1 || pairCalls(made) == 0 {
		t.Fatalf("one round read the working copy once for six requests: %v", made)
	}
	for _, read := range reads {
		if read.since.Changed != 3 {
			t.Fatalf("a request of the round answered an old read: %+v", read.since)
		}
	}

	cache.moved("app")
	cache.read(ctx, p)
	if made := calls(); len(made) == 0 || pairCalls(made) != 0 {
		t.Fatalf("after a write of the cockpit the read looks again and keeps the pair: %v", made)
	}

	cache.poll(run, p, moved)
	newer := cache.startPoll()
	cache.poll(newer, p, moved)
	cache.endPoll(run, "app")
	calls()
	cache.read(ctx, p)
	if made := calls(); len(made) != 0 {
		t.Fatalf("a run that ended took the newer run's fingerprint along: %v", made)
	}
	cache.endPoll(newer, "app")
	cache.read(ctx, p)
	if made := calls(); len(made) == 0 {
		t.Fatal("without a poller the read trusted a fingerprint nobody renews")
	}
}
