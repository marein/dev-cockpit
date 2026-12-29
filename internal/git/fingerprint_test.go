package git

import (
	"context"
	"testing"
)

func pollRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "config", "user.email", "t@example.com")
	runGit(t, dir, "config", "user.name", "t")
	runGit(t, dir, "config", "commit.gpgsign", "false")
	writeAt(t, dir, "a.txt", "one\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-qm", "one")
	return dir
}

// A commit that is taken back between two rounds of the poller leaves HEAD and
// the working copy as they were. A page may have read the commit meanwhile, so
// the fingerprint moves all the same, with its base.
func TestFingerprintMovesOverACommitTakenBack(t *testing.T) {
	dir := pollRepo(t)
	repo := New(dir)
	read := func() Fingerprint {
		t.Helper()
		fingerprint, ok := repo.Fingerprint(context.Background())
		if !ok || fingerprint.Base == "" {
			t.Fatalf("fingerprint: %+v %v", fingerprint, ok)
		}
		return fingerprint
	}
	writeAt(t, dir, "more.txt", "more\n")

	before := read()
	if again := read(); again.Moved(before) {
		t.Fatalf("nothing happened, yet %+v became %+v", before, again)
	}
	runGit(t, dir, "add", "more.txt")
	runGit(t, dir, "commit", "-q", "-m", "more")
	runGit(t, dir, "reset", "-q", "HEAD~1")
	if after := read(); after.Base == before.Base || after.Worktree != before.Worktree {
		t.Fatalf("a commit taken back reads as %+v, before it %+v", after, before)
	}
}

// What a page read is compared with the poller's rounds, so every read names
// one state of the working copy alike.
func TestEveryReadNamesTheStateOfTheWorkingCopyAlike(t *testing.T) {
	dir := pollRepo(t)
	repo := New(dir)
	states := func() [3]string {
		t.Helper()
		fingerprint, polled := repo.Fingerprint(context.Background())
		summary, summed := repo.Summary(context.Background())
		changes, err := repo.Changes(context.Background())
		if !polled || !summed || err != nil {
			t.Fatalf("a read failed: %v %v %v", polled, summed, err)
		}
		return [3]string{fingerprint.Worktree, summary.State, changes.State}
	}

	clean := states()
	writeAt(t, dir, "more.txt", "more\n")
	dirty := states()
	for _, each := range [][3]string{clean, dirty} {
		if each[0] == "" || each[0] != each[1] || each[0] != each[2] {
			t.Fatalf("the reads name one state differently: %v", each)
		}
	}
	if clean[0] == dirty[0] {
		t.Fatal("a new file did not change the state")
	}
}
