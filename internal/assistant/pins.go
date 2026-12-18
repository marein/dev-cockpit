package assistant

import (
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"time"

	"github.com/marein/dev-cockpit/internal/statefile"
)

// pinsFileName sits in the instance directory, so the pins go into the
// backup with the thread and leave with the assistant.
const pinsFileName = "pins.json"

// MaxPins bounds the pins of one assistant.
const MaxPins = 200

// maxPinIDBytes bounds a posted message id before it is looked up.
const maxPinIDBytes = 64

// Pin names a message and copies nothing of it, so a pin never outlives
// what it points at.
type Pin struct {
	Message string    `json:"message"`
	At      time.Time `json:"at"`
}

// Pins are the pins of one assistant, the newest first. Rev grows with every
// write, so a page that hears a reading by the answer of its own post and by
// the stream keeps the newer one, whichever arrives last.
type Pins struct {
	Assistant string `json:"assistant,omitempty"`
	Rev       int64  `json:"rev"`
	Pins      []Pin  `json:"pins"`
}

// Pinned reports whether the message is pinned.
func (p Pins) Pinned(messageID string) bool {
	return slices.ContainsFunc(p.Pins, func(pin Pin) bool { return pin.Message == messageID })
}

// within keeps the pins of messages the thread still holds, a retry or a
// discard takes a message out without asking the pins.
func (p Pins) within(c Instance) Pins {
	held := make(map[string]bool, len(c.Messages))
	for _, m := range c.Messages {
		held[m.ID] = true
	}
	kept := make([]Pin, 0, len(p.Pins))
	for _, pin := range p.Pins {
		if held[pin.Message] {
			kept = append(kept, pin)
		}
	}
	return Pins{Assistant: c.ID, Rev: p.Rev, Pins: kept}
}

// Pinnable reports whether a message can be pinned. An answer still being
// written may yet fail, and one that failed or stopped without a word holds
// nothing to come back to, nor does a compaction's line.
func (m Message) Pinnable() bool {
	if m.Compact != nil || m.State == StateStreaming {
		return false
	}
	return m.Content != "" || len(m.Attachments) > 0 || m.Note != nil || !m.State.Retryable()
}

func (s *Store) pinsPath(id string) string {
	return filepath.Join(s.InstanceDir(id), pinsFileName)
}

// Pins answers the pins of a loaded thread.
func (s *Service) Pins(c Instance) Pins {
	var p Pins
	statefile.Load(s.store.pinsPath(c.ID), &p)
	return p.within(c)
}

// SetPin sets the pin of a message to what the owner asked for instead of
// flipping it, so a second tap that overtakes the first never turns it back.
// It runs under the service lock, which a delete holds too, so no pin file
// lands in the directory of an assistant that just left. Taking the pin of a
// message that left the thread is no error, the pin is gone either way.
func (s *Service) SetPin(id, messageID string, pinned bool) (Pins, error) {
	if messageID == "" || len(messageID) > maxPinIDBytes {
		return Pins{}, errors.New("That message is not in this thread.")
	}
	s.mu.Lock()
	c, ok := s.store.Load(id)
	if !ok {
		s.mu.Unlock()
		return Pins{}, ErrNotFound
	}
	at := slices.IndexFunc(c.Messages, func(m Message) bool { return m.ID == messageID })
	if pinned && at < 0 {
		s.mu.Unlock()
		return Pins{}, errors.New("That message is not in this thread.")
	}
	if pinned && !c.Messages[at].Pinnable() {
		s.mu.Unlock()
		return Pins{}, errors.New("This message cannot be pinned.")
	}
	path := s.store.pinsPath(id)
	var stored Pins
	if err := statefile.Read(path, &stored); err != nil {
		s.mu.Unlock()
		log.Printf("assistant: pins of %s: %v", id, err)
		return Pins{}, errors.New("The pins could not be read.")
	}
	p := stored.within(c)
	changed := len(p.Pins) != len(stored.Pins)
	switch has := p.Pinned(messageID); {
	case pinned && !has:
		if len(p.Pins) >= MaxPins {
			s.mu.Unlock()
			return Pins{}, fmt.Errorf("At most %d messages can be pinned.", MaxPins)
		}
		p.Pins = append([]Pin{{Message: messageID, At: s.now().UTC()}}, p.Pins...)
		changed = true
	case !pinned && has:
		p.Pins = slices.DeleteFunc(p.Pins, func(pin Pin) bool { return pin.Message == messageID })
		changed = true
	}
	if !changed {
		s.mu.Unlock()
		return p, nil
	}
	p.Rev++
	if err := statefile.Write(path, 0o600, Pins{Rev: p.Rev, Pins: p.Pins}); err != nil {
		s.mu.Unlock()
		log.Printf("assistant: pins of %s: %v", id, err)
		return Pins{}, errors.New("The pin could not be saved.")
	}
	s.mu.Unlock()
	s.hub.publish(id, StreamEvent{Kind: FramePins, Pins: &p})
	return p, nil
}
