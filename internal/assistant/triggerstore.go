package assistant

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"

	"github.com/marein/dev-cockpit/internal/statefile"
)

// triggersFileName is what the triggers of one instance are stored as, inside
// that instance's own directory, next to its jobs. The global ones stand
// under the same name in triggersDirName.
const (
	triggersFileName = "triggers.json"
	triggersDirName  = "triggers"
)

// TriggerStore persists the triggers of one assistant, one file, read through
// on every call like every other state file.
type TriggerStore struct {
	owner string
	path  string
	mu    sync.Mutex
}

// NewTriggerStore returns the store for one instance's directory.
func NewTriggerStore(owner, dir string) *TriggerStore {
	return &TriggerStore{owner: owner, path: filepath.Join(dir, triggersFileName)}
}

func (s *TriggerStore) load() []Trigger {
	var out []Trigger
	statefile.Load(s.path, &out)
	for i := range out {
		out[i].Owner = s.owner
		// The one target of a file written before several were possible. It is
		// read once into the list and dropped by the next write of the entry,
		// so a trigger made then keeps firing on its terminal. TODO(v2.0.0)
		if len(out[i].Targets) == 0 && out[i].Target != "" {
			out[i].Targets = []TriggerTarget{{Terminal: out[i].Target, Name: out[i].TargetName}}
		}
		out[i].Target, out[i].TargetName = "", ""
	}
	return out
}

func (s *TriggerStore) write(list []Trigger) {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		log.Printf("assistant: create the trigger directory of %s: %v", s.owner, err)
		return
	}
	statefile.Save(s.path, 0o600, list)
}

// List returns every trigger of this owner. SortTriggers sorts an assistant's.
// The global ones keep the order of the file, which is the user's: Save puts a
// new one at the top and only Reorder moves the others.
func (s *TriggerStore) List() []Trigger {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.load()
	if s.owner != GlobalOwner {
		SortTriggers(out)
	}
	return out
}

// Reorder writes the file in the order of ids, see reordered.
func (s *TriggerStore) Reorder(ids []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if list, ok := reordered(s.load(), func(trigger Trigger) string { return trigger.ID }, ids); ok {
		s.write(list)
	}
}

// Get returns one trigger by id.
func (s *TriggerStore) Get(id string) (Trigger, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, trigger := range s.load() {
		if trigger.ID == id {
			return trigger, true
		}
	}
	return Trigger{}, false
}

// gone reports an id the list does not hold, off a list that was read: a file
// that is missing or does not parse says nothing about any trigger.
func (s *TriggerStore) gone(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path)
	if err != nil {
		return false
	}
	var list []Trigger
	if json.Unmarshal(data, &list) != nil {
		return false
	}
	return !slices.ContainsFunc(list, func(t Trigger) bool { return t.ID == id })
}

// Save writes one trigger, replacing the entry of the same id.
func (s *TriggerStore) Save(trigger Trigger) {
	s.mu.Lock()
	defer s.mu.Unlock()
	trigger.Owner = s.owner
	list := s.load()
	replaced := false
	for i := range list {
		if list[i].ID == trigger.ID {
			list[i] = trigger
			replaced = true
			break
		}
	}
	if !replaced {
		list = append([]Trigger{trigger}, list...)
	}
	s.write(list)
}

// Update changes one trigger in place, under the same lock that reads it: the
// reactor's tick and a fired event write to the same entry, and neither may
// put back what the other wrote. change decides whether its change stands; the
// bool says whether the entry was written.
func (s *TriggerStore) Update(id string, change func(*Trigger) bool) (Trigger, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.load()
	for i := range list {
		if list[i].ID != id {
			continue
		}
		if !change(&list[i]) {
			return list[i], false
		}
		s.write(list)
		return list[i], true
	}
	return Trigger{}, false
}

// Delete removes one trigger. Reports whether there was one.
func (s *TriggerStore) Delete(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.load()
	kept := list[:0]
	for _, trigger := range list {
		if trigger.ID != id {
			kept = append(kept, trigger)
		}
	}
	if len(kept) == len(list) {
		return false
	}
	s.write(kept)
	return true
}

// Triggers is every trigger there is, one store per instance and one for the
// global ones, the
// way Jobs holds the jobs. It reads the index for the instances that exist, so
// a deleted instance takes its triggers out of every answer the moment its
// entry is gone.
type Triggers struct {
	store *Store

	mu     sync.Mutex
	stores map[string]*TriggerStore
}

// NewTriggers wires the registry over the index of instances.
func NewTriggers(store *Store) *Triggers {
	return &Triggers{store: store, stores: map[string]*TriggerStore{}}
}

// Of is the store of one assistant. The owner becomes a path component, so it
// has to be an id that is one, see Jobs.Of.
func (r *Triggers) Of(owner string) *TriggerStore {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.stores[owner]; ok {
		return s
	}
	dir := r.store.InstanceDir(owner)
	if owner == GlobalOwner {
		dir = r.store.triggersDir()
	}
	s := NewTriggerStore(owner, dir)
	r.stores[owner] = s
	return s
}

// Forget drops the store of an assistant that is gone; the file went with
// the instance directory.
func (r *Triggers) Forget(owner string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.stores, owner)
}

// Owners are the assistants that exist right now, and GlobalOwner behind them.
func (r *Triggers) Owners() []string {
	entries := r.store.List()
	out := make([]string, 0, len(entries)+1)
	for _, entry := range entries {
		out = append(out, entry.ID)
	}
	return append(out, GlobalOwner)
}

// All returns every trigger, each carrying its owner.
func (r *Triggers) All() []Trigger {
	var out []Trigger
	for _, owner := range r.Owners() {
		out = append(out, r.Of(owner).List()...)
	}
	return out
}

// Find is one trigger by id, whoever owns it.
func (r *Triggers) Find(id string) (Trigger, bool) {
	for _, owner := range r.Owners() {
		if trigger, ok := r.Of(owner).Get(id); ok {
			return trigger, true
		}
	}
	return Trigger{}, false
}

// SortTriggers puts the ones that still fire first, then the newest.
func SortTriggers(list []Trigger) {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Open() != list[j].Open() {
			return list[i].Open()
		}
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
}
