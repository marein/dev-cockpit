package antigravity

import (
	"path/filepath"
	"strings"
	"sync"

	"github.com/marein/dev-cockpit/internal/statefile"
)

// assistantSessions keeps which agy conversation an assistant's session is.
// The assistant addresses a session by an id it chose, and agy mints the
// conversation's id itself with the first turn and takes neither an id nor
// a name on `agy -p` (verified on 1.5.30). So the cockpit writes down, per
// id it chose, the name it gave the session and the id agy minted, the name
// when the turn starts and the id once the turn's first record names it. It
// names agy's conversations, so it travels in the backup with them, in the
// section antigravity-sessions.
type assistantSessions struct {
	path string
	mu   sync.Mutex
}

type assistantSession struct {
	Name   string `json:"name,omitempty"`
	Native string `json:"native,omitempty"`
}

const assistantSessionsFile = "assistant-sessions.json"

func newAssistantSessions(stateDir string) *assistantSessions {
	if stateDir == "" {
		return nil
	}
	return &assistantSessions{path: filepath.Join(stateDir, "antigravity", assistantSessionsFile)}
}

func (s *assistantSessions) read() map[string]assistantSession {
	out := map[string]assistantSession{}
	if s == nil {
		return out
	}
	statefile.Load(s.path, &out)
	return out
}

// session answers what is written down for the id the cockpit chose.
func (s *assistantSessions) session(id string) (assistantSession, bool) {
	entry, ok := s.read()[strings.TrimSpace(id)]
	return entry, ok
}

// listed is how a conversation agy minted for an assistant is listed: under
// the id and the name the cockpit chose.
type listed struct {
	id   string
	name string
}

func (s *assistantSessions) byNative() map[string]listed {
	out := map[string]listed{}
	for id, entry := range s.read() {
		if entry.Native != "" {
			out[entry.Native] = listed{id: id, name: entry.Name}
		}
	}
	return out
}

// begin writes down a session about to be made under name, which replaces
// whatever stood under the id: a session agy no longer has is started anew.
func (s *assistantSessions) begin(id, name string) error {
	return s.change(func(all map[string]assistantSession) bool {
		all[id] = assistantSession{Name: name}
		return true
	})
}

// minted writes down the conversation agy made for the id. It answers false
// where another conversation stands under the id already, which is a turn
// that answered somewhere else.
func (s *assistantSessions) minted(id, native string) (bool, error) {
	same := true
	err := s.change(func(all map[string]assistantSession) bool {
		entry := all[id]
		if entry.Native == native {
			return false
		}
		if entry.Native != "" {
			same = false
			return false
		}
		entry.Native = native
		all[id] = entry
		return true
	})
	return same, err
}

// unminted forgets a session agy never made a conversation for, a turn agy
// refused before it began, so a check that failed that way leaves nothing.
func (s *assistantSessions) unminted(id string) error {
	return s.change(func(all map[string]assistantSession) bool {
		entry, ok := all[id]
		if !ok || entry.Native != "" {
			return false
		}
		delete(all, id)
		return true
	})
}

func (s *assistantSessions) forget(id string) error {
	return s.change(func(all map[string]assistantSession) bool {
		if _, ok := all[id]; !ok {
			return false
		}
		delete(all, id)
		return true
	})
}

// change is one read, modify and write under the lock. A file that could not
// be read is never replaced, so no other session's entry is lost to it.
func (s *assistantSessions) change(apply func(map[string]assistantSession) bool) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	all := map[string]assistantSession{}
	if err := statefile.Read(s.path, &all); err != nil {
		return err
	}
	if !apply(all) {
		return nil
	}
	return statefile.Write(s.path, 0o600, all)
}
