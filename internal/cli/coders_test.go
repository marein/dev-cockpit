package cli

import (
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
)

// The reservation filter is what keeps the provider sessions of assistants and
// of running turns out of the coder lists, so this goes through the real
// stores, read the way the inspection commands read them.
func TestReservedSessionsCoverEveryAssistantAndRunningTurn(t *testing.T) {
	stateDir := t.TempDir()
	seed := func(store *assistant.Store, id string) {
		store.Save(assistant.Instance{
			Summary:         assistant.Summary{ID: id, Title: "seed", CoderID: "claude"},
			NativeSessionID: id,
		})
	}
	seed(assistant.NewStore(stateDir), "11111111-1111-4111-8111-111111111111")
	index, instances, _ := assistant.Paths(stateDir)
	seed(assistant.NewStoreAt(index, instances), "33333333-3333-4333-8333-333333333333")

	assistant.NewRunStore(stateDir).Save(assistant.RunRecord{ID: "run", Kind: assistant.RunReaction, Global: true, SessionID: "55555555-5555-4555-8555-555555555555"})

	hidden := reservedSessions(stateDir)
	for _, id := range []string{"11111111-1111-4111-8111-111111111111", "33333333-3333-4333-8333-333333333333", "55555555-5555-4555-8555-555555555555"} {
		if !hidden[id] {
			t.Fatalf("want the session %s hidden from the coder lists", id)
		}
	}
	if len(hidden) != 3 {
		t.Fatalf("want exactly the two assistants and the running turn hidden, got %v", hidden)
	}
}
