package assistant

import (
	"path/filepath"
	"slices"
	"sync"

	"github.com/marein/dev-cockpit/internal/statefile"
)

// historyFileName is what the history of a global trigger is stored as, inside
// that trigger's own directory.
const historyFileName = "history.json"

// maxHistoryAnswers is how many answers a global trigger keeps, and as many
// notes of the cockpit beside them, so neither pushes the other out.
const maxHistoryAnswers = 50

// triggerHistory keeps the answers of the global triggers and the notes about
// what they started, one file per trigger, the oldest entry first.
type triggerHistory struct {
	store *Store
	mu    sync.Mutex
}

func (h *triggerHistory) path(id string) string {
	return filepath.Join(h.store.TriggerDir(id), historyFileName)
}

func (h *triggerHistory) list(id string) []Message {
	if !ValidID(id) {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []Message
	statefile.Load(h.path(id), &out)
	return out
}

// add appends one entry and lets the oldest of its kind go past
// maxHistoryAnswers. One that stands under its id already is not written twice,
// what answers is the entry that stands and whether it is the new one.
func (h *triggerHistory) add(id string, m Message) (standing Message, fresh bool, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var kept []Message
	if err := statefile.Read(h.path(id), &kept); err != nil {
		return Message{}, false, err
	}
	if at := slices.IndexFunc(kept, func(have Message) bool { return have.ID == m.ID }); at >= 0 {
		return kept[at], false, nil
	}
	kept = append(kept, m)
	alike := func(have Message) bool { return have.IsNote() == m.IsNote() }
	count := 0
	for _, have := range kept {
		if alike(have) {
			count++
		}
	}
	if count > maxHistoryAnswers {
		oldest := slices.IndexFunc(kept, alike)
		kept = slices.Delete(kept, oldest, oldest+1)
	}
	return m, true, statefile.Write(h.path(id), 0o600, kept)
}
