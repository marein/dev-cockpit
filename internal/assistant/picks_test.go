package assistant

import (
	"fmt"
	"sync"
	"testing"
)

// Two people may pick at the same moment, each save keeps what the others
// moved.
func TestPicksSavedAtOnceAllHold(t *testing.T) {
	svc, _, _ := newTestService(t, &fakeRunner{})
	created, err := svc.create("claude")
	if err != nil {
		t.Fatal(err)
	}
	for round := range 20 {
		name := fmt.Sprintf("m%d", round)
		var wg sync.WaitGroup
		for _, choice := range []ModelChoice{
			{Chat: name, ChatSet: true},
			{Check: name, CheckSet: true},
			{Trigger: name, TriggerSet: true},
		} {
			wg.Go(func() {
				if _, err := svc.SetModels(created.ID, choice); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if got, _ := svc.Get(created.ID); got.Model != name || got.CheckModel != name || got.TriggerModel != name {
			t.Fatalf("round %d keeps %v", round, got.picks())
		}
	}
}
