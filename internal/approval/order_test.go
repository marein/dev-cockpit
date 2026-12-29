package approval

import (
	"testing"

	"github.com/marein/dev-cockpit/internal/askpass"
)

// The question stands once Ask says that the approval waits, so two asked one
// after the other are shown in that order.
func TestApprovalsAskedOneAfterTheOtherStandInThatOrder(t *testing.T) {
	f := newFixture(t)
	keys := []string{"first", "second", "third"}
	for i, key := range keys {
		if waiting, err := f.s.Ask(Request{Owner: "a", Kind: "k", Key: key, What: key}); err != nil || !waiting {
			t.Fatalf("the ask answered %v, %v", waiting, err)
		}
		list := f.broker.Questions()
		if len(list) != i+1 || list[i].Action != key {
			t.Fatalf("%s waits and %d questions stand", key, len(list))
		}
	}
	for _, q := range f.broker.Questions() {
		f.broker.Find(q.Key).Decide(q.ID, askpass.Decision{})
	}
	f.gone(t)
}

// An answer or an end that comes before anybody waits for it counts like any
// other: only a yes runs the action, and only once.
func TestAnEndRightBehindTheAskCounts(t *testing.T) {
	answer := func(decision askpass.Decision) func(*fixture) {
		return func(f *fixture) {
			q := f.broker.Questions()[0]
			f.broker.Find(q.Key).Decide(q.ID, decision)
		}
	}
	for _, c := range []struct {
		name    string
		end     func(*fixture)
		runs    int
		verdict string
		text    string
	}{
		{"a yes", answer(askpass.Decision{Approved: true}), 1, Done, "done it"},
		{"a no", answer(askpass.Decision{}), 0, Declined, "declined by the user"},
		{"a timeout", func(f *fixture) { f.broker.Find(f.broker.Questions()[0].Key).End() }, 0, Declined, "the approval expired unanswered"},
		{"a deleted project", func(f *fixture) { f.s.DeclineProject("shop") }, 0, Declined, "the project was deleted"},
		{"a yes the deleted project overtakes", func(f *fixture) {
			q := f.broker.Questions()[0]
			bridge := f.broker.Find(q.Key)
			f.s.DeclineProject("shop")
			bridge.Decide(q.ID, askpass.Decision{Approved: true})
		}, 0, Declined, "the project was deleted"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			for range 50 {
				ran := 0
				req := deleting("a", "shop", counting(&ran, nil))
				req.Projects = []string{"shop"}
				if waiting, err := f.s.Ask(req); err != nil || !waiting {
					t.Fatalf("the ask answered %v, %v", waiting, err)
				}
				if len(f.broker.Questions()) != 1 {
					t.Fatal("the approval waits and its question does not stand")
				}
				c.end(f)
				e := f.ending(t)
				f.gone(t)
				if ran != c.runs || e.outcome.Verdict != c.verdict || e.outcome.Text != c.text {
					t.Fatalf("it ran %d times and ended %+v", ran, e.outcome)
				}
				if len(f.broker.Questions()) != 0 {
					t.Fatal("the question outlived its approval")
				}
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.endings) != 0 || len(f.closes) != 50 {
				t.Fatalf("%d ends too many, closed %d times", len(f.endings), len(f.closes))
			}
		})
	}
}
