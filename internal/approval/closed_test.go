package approval

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/askpass"
)

func (f *fixture) closed(t *testing.T, want ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.mu.Lock()
		got := slices.Clone(f.closes)
		f.mu.Unlock()
		if slices.Equal(got, want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("closed %q, want %q", got, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Every question closes once, with the answer it got, however it ended:
// approved before its run, declined, its owner gone, its project deleted, an
// awaited one that ran out of time, and one a restart lost. Waiting holds an
// approval only while its question stands.
func TestEveryApprovalClosesOnceWithItsAnswer(t *testing.T) {
	f := newFixture(t)
	release := make(chan struct{})
	ran := 0
	f.s.Ask(deleting("bot", "shop", func() (string, error) { <-release; ran++; return "done", nil }))
	if q := f.question(t); len(f.s.Waiting()) != 1 || f.s.Waiting()[0].What != "Delete project shop" || q.Action != "Delete project shop" {
		t.Fatalf("waiting %+v", f.s.Waiting())
	}
	f.decide(t, askpass.Decision{Approved: true})
	f.closed(t, "shop approved")
	if len(f.s.Waiting()) != 0 || ran != 0 {
		t.Fatalf("still waiting %+v after %d runs", f.s.Waiting(), ran)
	}
	close(release)
	f.ending(t)

	f.s.Ask(deleting("bot", "cart", counting(&ran, nil)))
	f.decide(t, askpass.Decision{})
	f.closed(t, "shop approved", "cart declined")
	f.ending(t)

	f.s.Ask(deleting("gone", "blog", counting(&ran, nil)))
	f.question(t)
	f.s.DeclineOwner("gone")
	f.closed(t, "shop approved", "cart declined", "blog withdrawn")

	f.s.Ask(Request{Owner: "bot", Kind: "delete", Key: "wiki", What: "Delete project wiki", Projects: []string{"wiki"}, Run: counting(&ran, nil)})
	f.question(t)
	f.s.DeclineProject("wiki")
	f.closed(t, "shop approved", "cart declined", "blog withdrawn", "wiki withdrawn")
	f.ending(t)

	remembered := 0
	if got := received(t, f.awaiting(context.Background(), "bot", "toolu_1", 50*time.Millisecond, &remembered)); got != Expired {
		t.Fatalf("the awaited approval answered %q", got)
	}
	f.closed(t, "shop approved", "cart declined", "blog withdrawn", "wiki withdrawn", "toolu_1 expired")

	f.s.Ask(deleting("bot", "docs", counting(&ran, nil)))
	f.question(t)
	f.service().Recover()
	f.closed(t, "shop approved", "cart declined", "blog withdrawn", "wiki withdrawn", "toolu_1 expired", "docs expired")
	f.ending(t)
	if ran != 1 {
		t.Fatalf("%d runs", ran)
	}
}
