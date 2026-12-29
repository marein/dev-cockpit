package chatbot

import (
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/statefile"
)

func TestAWaitIsKeptForItsThreadAndThroughARestart(t *testing.T) {
	dir := t.TempDir()
	c := New("Test", "thread", dir, nil)
	c.pause("posts", time.Minute, false)
	c.pause("edits", time.Minute, true)
	c.pause("edits", time.Second, false)
	for name, c := range map[string]*Core{"the same": c, "the next": New("Test", "thread", dir, nil)} {
		for key, want := range map[string][2]bool{"posts": {true, false}, "edits": {true, true}, "other": {}} {
			if got := [2]bool{c.paused(key, false), c.paused(key, true)}; got != want {
				t.Fatalf("%s process holds back %s %v, want %v", name, key, got, want)
			}
		}
		if c.endPauses() {
			t.Fatalf("%s process ends a wait early", name)
		}
	}
}

func TestAWaitThatIsOverWakesTheBotOnceMore(t *testing.T) {
	c := New("Test", "thread", t.TempDir(), nil)
	if c.nextEnd() != nil {
		t.Fatal("a wake without a wait")
	}
	c.pause("a", time.Millisecond, true)
	time.Sleep(2 * time.Millisecond)
	select {
	case <-c.nextEnd():
	case <-time.After(5 * time.Second):
		t.Fatal("a wait that ended between two scans wakes nobody")
	}
	if !c.paused("a", true) || !c.endPauses() || c.paused("a", false) || c.nextEnd() != nil {
		t.Fatal("the wait does not end with the scan after it")
	}
}

// A clock set back leaves a time on disk that no wait reaches.
func TestAWaitFromAnotherClockHoldsNothingBack(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	c := New("Test", "thread", dir, nil)
	stored := map[string]pause{"past": {Posts: now.Add(-time.Second)}, "far": {Posts: now.Add(2 * longestWait)}, "soon": {Posts: now.Add(time.Minute)}}
	if err := statefile.Write(c.path(waits), 0o600, stored); err != nil {
		t.Fatal(err)
	}
	if c.paused("past", false) || c.paused("far", false) || !c.paused("soon", false) {
		t.Fatalf("the stored waits are read as %v", c.pauses)
	}
}

func TestANamedWaitHasBounds(t *testing.T) {
	for seconds, want := range map[int]time.Duration{-1: time.Second, 0: time.Second, 90: 90 * time.Second, 1 << 60: longestWait} {
		if got := WaitOf(seconds); got != want {
			t.Fatalf("%d seconds are %s, want %s", seconds, got, want)
		}
	}
}
