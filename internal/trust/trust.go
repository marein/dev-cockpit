// Package trust keeps who trusts which project, assistant or global trigger. The
// owner of the cockpit and every share link answer for themselves. One yes counts
// for every feature that asks for it.
package trust

import (
	"log"
	"path/filepath"
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/statefile"
)

type entry struct {
	Since time.Time `json:"since"`
}

type entries map[string]entry

type file struct {
	Owner  entries            `json:"owner"`
	Guests map[string]entries `json:"guests"`
}

// of answers the entries of a guest, for "" those of the owner.
func (f file) of(guest string) entries {
	if guest == "" {
		return f.Owner
	}
	return f.Guests[guest]
}

// Store keeps the answers. key is the caller's name for what is trusted. guest is
// the id of the share link whose guests answer, "" is the owner.
type Store struct {
	mu   sync.Mutex
	path string
}

func New(stateDir string) *Store {
	return &Store{path: filepath.Join(stateDir, "trust.json")}
}

func (s *Store) Has(guest, key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	var f file
	statefile.Load(s.path, &f)
	_, ok := f.of(guest)[key]
	return ok
}

// Give answers whether the yes is new.
func (s *Store) Give(guest, key string) (bool, error) {
	return s.change(func(f *file) bool {
		if _, ok := f.of(guest)[key]; ok {
			return false
		}
		if guest != "" && f.Guests[guest] == nil {
			f.Guests[guest] = entries{}
		}
		f.of(guest)[key] = entry{Since: time.Now().UTC()}
		return true
	})
}

// Take takes one yes back and answers whether it stood.
func (s *Store) Take(guest, key string) (bool, error) {
	return s.change(func(f *file) bool {
		_, ok := f.of(guest)[key]
		delete(f.of(guest), key)
		return ok
	})
}

// Answer is one yes, Guest and Key as they were given.
type Answer struct {
	Guest string
	Key   string
	Since time.Time
}

// List answers every yes, in no order.
func (s *Store) List() []Answer {
	s.mu.Lock()
	defer s.mu.Unlock()
	var f file
	statefile.Load(s.path, &f)
	var all []Answer
	add := func(guest string) {
		for key, e := range f.of(guest) {
			all = append(all, Answer{Guest: guest, Key: key, Since: e.Since})
		}
	}
	add("")
	for guest := range f.Guests {
		add(guest)
	}
	return all
}

// Forget drops every answer for key, of the owner and of all guests.
func (s *Store) Forget(key string) {
	s.Tidy(func(_, k string) bool { return k != key })
}

// Tidy drops every answer for which stands is false.
func (s *Store) Tidy(stands func(guest, key string) bool) {
	_, err := s.change(func(f *file) bool {
		dropped := false
		tidy := func(guest string) {
			for key := range f.of(guest) {
				if !stands(guest, key) {
					delete(f.of(guest), key)
					dropped = true
				}
			}
		}
		tidy("")
		for guest := range f.Guests {
			tidy(guest)
		}
		return dropped
	})
	if err != nil {
		log.Printf("trust: %v, nothing was dropped", err)
	}
}

func (s *Store) change(edit func(f *file) bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var f file
	if err := statefile.Read(s.path, &f); err != nil {
		return false, err
	}
	if f.Owner == nil {
		f.Owner = entries{}
	}
	if f.Guests == nil {
		f.Guests = map[string]entries{}
	}
	if !edit(&f) {
		return false, nil
	}
	for guest, kept := range f.Guests {
		if len(kept) == 0 {
			delete(f.Guests, guest)
		}
	}
	if err := statefile.Write(s.path, 0o644, f); err != nil {
		return false, err
	}
	return true, nil
}
