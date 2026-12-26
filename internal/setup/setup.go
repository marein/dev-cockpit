// Package setup keeps the state of the setup: which items are done or hidden and
// which tips were read. The caller hands in the items and the tips and says how
// each is checked.
package setup

import (
	"errors"
	"log"
	"slices"
	"strings"
	"sync"

	"github.com/marein/dev-cockpit/internal/settings"
)

const (
	doneKey   = "setup-done-items"
	hiddenKey = "setup-hidden-items"
	knownKey  = "setup-known-items"
	readKey   = "setup-read-tips"
)

// ErrUnknown refuses an id that is not offered.
var ErrUnknown = errors.New("Setup has no such entry.")

// Item is one thing to set up. Offered says whether this instance can have it,
// Works whether it works now, read from what its service holds.
type Item struct {
	ID      string
	Offered func() bool
	Works   func() bool
}

// State is the state of one item. A done item is never hidden.
type State struct {
	ID     string
	Done   bool
	Hidden bool
}

// Open says whether the item still waits for the user.
func (s State) Open() bool { return !s.Done && !s.Hidden }

// Tip is one tip. Offered says whether this instance can do what it describes.
type Tip struct {
	ID      string
	Offered func() bool
}

// TipState is a tip and whether the user opened it before.
type TipState struct {
	ID   string
	Read bool
}

// Service answers from memory, because every page asks it. It reads the store
// once, so a restored settings file takes effect with the next start. A nil
// Service offers nothing.
type Service struct {
	store    *settings.Store
	items    []Item
	tips     []Tip
	onChange func(ended bool)

	mu     sync.Mutex
	done   []string
	hidden []string
	read   []string
	// ring is what Meet got, nil before it.
	ring func(ids []string)
}

// New reads what is stored. onChange runs after every change, outside the lock.
// ended says that the change left no item open.
func New(store *settings.Store, items []Item, tips []Tip, onChange func(ended bool)) *Service {
	return &Service{store: store, items: items, tips: tips, onChange: onChange, done: ids(store.Get(doneKey)), hidden: ids(store.Get(hiddenKey)), read: ids(store.Get(readKey))}
}

func ids(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool { return r == ',' })
}

// States answers the offered items in the order of the list.
func (s *Service) States() []State {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.states()
}

func (s *Service) states() []State {
	var states []State
	for _, item := range s.items {
		if !item.Offered() {
			continue
		}
		done := slices.Contains(s.done, item.ID)
		states = append(states, State{ID: item.ID, Done: done, Hidden: !done && slices.Contains(s.hidden, item.ID)})
	}
	return states
}

func (s *Service) anyOpen() bool { return slices.ContainsFunc(s.states(), State.Open) }

// Check checks the items with these ids, all of them without an id, and stores
// each that works as done for good. It asks them outside the lock, so a slow
// one delays no page.
func (s *Service) Check(only ...string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	done := slices.Clone(s.done)
	s.mu.Unlock()
	var works []string
	for _, item := range s.items {
		if slices.Contains(done, item.ID) || (len(only) > 0 && !slices.Contains(only, item.ID)) {
			continue
		}
		if item.Offered() && item.works() {
			works = append(works, item.ID)
		}
	}
	s.change(doneKey, &s.done, union, works)
}

// works treats a panic as not working, the caller may be a service's own
// goroutine.
func (i Item) works() (ok bool) {
	defer func() {
		if cause := recover(); cause != nil {
			log.Printf("setup: %s could not be asked: %v", i.ID, cause)
			ok = false
		}
	}()
	return i.Works()
}

// Hide hides an item. One that got done meanwhile stays done and visible.
func (s *Service) Hide(id string) error {
	if !s.offers(id) {
		return ErrUnknown
	}
	s.change(hiddenKey, &s.hidden, union, []string{id})
	return nil
}

// Unhide brings a hidden item back.
func (s *Service) Unhide(id string) error {
	if !s.offers(id) {
		return ErrUnknown
	}
	s.change(hiddenKey, &s.hidden, without, []string{id})
	return nil
}

func (s *Service) offers(id string) bool {
	return slices.ContainsFunc(s.items, func(i Item) bool { return i.ID == id && i.Offered() })
}

// Meet compares the list with the items met before. The first call takes all of
// them as known. Later ring gets the open ones an update added, before they are
// stored, so a process that ends in between rings again for the same ids. From
// here on ring also gets nil each time the last open item gets done. Before, an
// item may only be found to have worked all along.
func (s *Service) Meet(ring func(ids []string)) {
	s.mu.Lock()
	s.ring = ring
	s.mu.Unlock()
	stored, met := s.store.Lookup(knownKey)
	known := ids(stored)
	var added, open []string
	for _, state := range s.States() {
		if slices.Contains(known, state.ID) {
			continue
		}
		added = append(added, state.ID)
		if state.Open() {
			open = append(open, state.ID)
		}
	}
	if met && len(added) == 0 {
		return
	}
	if met && len(open) > 0 {
		ring(open)
	}
	s.store.Set(knownKey, strings.Join(union(known, added), ","))
}

// Tips answers the offered tips in the order of their list.
func (s *Service) Tips() []TipState {
	s.mu.Lock()
	read := slices.Clone(s.read)
	s.mu.Unlock()
	var tips []TipState
	for _, tip := range s.tips {
		if tip.Offered() {
			tips = append(tips, TipState{ID: tip.ID, Read: slices.Contains(read, tip.ID)})
		}
	}
	return tips
}

// ReadTip marks a tip as read for good.
func (s *Service) ReadTip(id string) error {
	if !slices.ContainsFunc(s.tips, func(t Tip) bool { return t.ID == id && t.Offered() }) {
		return ErrUnknown
	}
	s.change(readKey, &s.read, union, []string{id})
	return nil
}

// change stores what move makes of a held list and these ids. It calls onChange
// and ring outside the lock.
func (s *Service) change(key string, held *[]string, move func(have, ids []string) []string, ids []string) {
	s.mu.Lock()
	wasOpen := s.anyOpen()
	next := move(*held, ids)
	moved := !slices.Equal(*held, next)
	if moved {
		*held = next
		s.store.Set(key, strings.Join(next, ","))
	}
	ended, ring := wasOpen && !s.anyOpen(), s.ring
	s.mu.Unlock()
	if moved {
		s.onChange(ended)
	}
	if ended && key == doneKey && ring != nil {
		ring(nil)
	}
}

func union(have, more []string) []string {
	out := slices.Clone(have)
	for _, id := range more {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func without(have, gone []string) []string {
	return slices.DeleteFunc(slices.Clone(have), func(id string) bool { return slices.Contains(gone, id) })
}
