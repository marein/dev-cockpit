package coder

import (
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/terminal"
	"github.com/marein/dev-cockpit/internal/tmux"
)

// LateSessionRecords is the optional capability of a repository whose CLI
// writes a session's record only with the first message, under an id the CLI
// mints and tells nobody: until then there is nothing a promote could find.
// A session that comes up without a task therefore keeps the key the cockpit
// minted, and the one exact tie between its pane and the record that appears
// later is the process that writes it. ProcessSession answers the id of the
// stored session the process tree under pid writes, and every snapshot asks
// it for a pane that has no record under its own name.
type LateSessionRecords interface {
	ProcessSession(pid int) (string, bool)
}

// SwitchingSessionRecords is the optional capability of a LateSessionRecords
// repository whose CLI switches its running process to another session, a
// new one or one it had before, while the pane stays. The pane's name may
// then be a record the process left, so every snapshot asks the process tie
// for every pane of the coder, and the record the process holds wins over
// the pane's name.
type SwitchingSessionRecords interface {
	LateSessionRecords
	SwitchesSessions() bool
}

func switchesSessions(prov Coder) bool {
	switching, ok := prov.SessionRepository().(SwitchingSessionRecords)
	return ok && switching.SwitchesSessions()
}

// SessionNamer is the optional capability of a repository to write a name
// into a session's own record, for a CLI that takes no name on its command
// line. The cockpit names a fresh session through it once its record exists.
type SessionNamer interface {
	NameSession(sessionID, name string) error
}

// lateRecord finds the stored session of a pane that has none under its own
// name, see LateSessionRecords. The pane keeps its name, so the address a
// page was opened under keeps reaching it.
func lateRecord(p tmux.Pane, prov Coder, resumableByID map[string]Session) (Session, bool) {
	late, ok := prov.SessionRepository().(LateSessionRecords)
	if !ok {
		return Session{}, false
	}
	pid, err := strconv.Atoi(p.PID)
	if err != nil {
		return Session{}, false
	}
	id, ok := late.ProcessSession(pid)
	if !ok {
		return Session{}, false
	}
	match, ok := resumableByID[id]
	return match, ok
}

// lastCarried answers the session a pane of a switching coder was last listed
// under. It counts while the process holds none, between two sessions or while
// a resume starts. Without it the pane would be listed under its own name, a
// session it left or a key.
func lastCarried(p tmux.Pane, resumableByID map[string]Session) (Session, bool) {
	carried := carriedIDs(p)
	if len(carried) == 0 {
		return Session{}, false
	}
	match, ok := resumableByID[carried[len(carried)-1]]
	return match, ok
}

// resumePane names the pane a session is resumed in: the session's id, or a
// fresh key if a coder that left the session still holds the pane of that
// name, see SwitchingSessionRecords.
func (s *Manager) resumePane(sessionID string) (string, error) {
	for _, p := range s.listPanesBestEffort() {
		if p.Name != sessionID {
			continue
		}
		if p.Coder == s.coder.ID() && switchesSessions(s.coder) {
			return terminal.NewKey()
		}
		return "", fmt.Errorf(`Coder "%s" already exists.`, sessionID)
	}
	return sessionID, nil
}

// renameKeyed names a pane after its session. The pane was already listed under
// its key, so a page may hold that address.
func (s *Manager) renameKeyed(tempKey, sessionID string, launched time.Time) bool {
	_ = s.tmux.SetOption(tempKey, coderIDsOption, launchOf(tempKey, launched)+" "+tempKey)
	if err := s.tmux.Rename(tempKey, sessionID); err == nil {
		return true
	}
	_ = s.tmux.SetOption(tempKey, coderIDsOption, "")
	return false
}

// lateTarget is the promote of a coder that ties a pane to its record through
// the process, see LateSessionRecords: the record the pane's own process
// writes, never a guess on the working directory, so two sessions started in
// one project at the same moment each land on their own.
func lateTarget(candidates []Session, seen map[string]bool, late LateSessionRecords, pid int) (Session, bool) {
	id, ok := late.ProcessSession(pid)
	if !ok || seen[id] {
		return Session{}, false
	}
	for _, r := range candidates {
		if r.SessionID == id {
			return r, true
		}
	}
	return Session{}, false
}

// nameSession writes the name a session was started with into its record,
// for a CLI that takes no name on its command line. Best effort: a session that keeps the CLI's own title is still the
// session that was asked for.
func (s *Manager) nameSession(sessionID, name string) {
	namer, ok := s.coder.SessionRepository().(SessionNamer)
	if !ok || name == "" {
		return
	}
	if err := namer.NameSession(sessionID, name); err != nil {
		log.Printf("coder %s: session %s keeps the name its CLI gave it: %v", s.coder.ID(), sessionID, err)
	}
}

// nameLateSessions names a session whose record appeared after its start,
// see LateSessionRecords, with the name it was started under. The name comes
// off the pane once the attempt is over, so it is written once and a rename
// made inside the coder afterwards stands. It runs beside the snapshot, the
// CLI call behind it takes its time.
func (s *Manager) nameLateSessions(panes []tmux.Pane, running []Running) {
	if _, ok := s.coder.SessionRepository().(SessionNamer); !ok {
		return
	}
	for i, r := range running {
		if r.TmuxSession == r.Identifier {
			continue
		}
		for _, p := range panes {
			if p.Name != r.TmuxSession || p.Coder != s.coder.ID() || p.CoderName == "" {
				continue
			}
			running[i].Name = p.CoderName
			if _, busy := s.naming.LoadOrStore(p.Name, true); busy {
				continue
			}
			go func(pane, id, name string) {
				defer s.naming.Delete(pane)
				s.nameSession(id, name)
				_ = s.tmux.SetOption(pane, coderNameOption, "")
				s.Invalidate()
			}(p.Name, r.Identifier, p.CoderName)
		}
	}
}

// Addressed answers the running coder id is an address of: the launch of its
// terminal, the name of its pane, the key it was started under or the session
// it was started or resumed with, or a session its process held before, see
// SwitchingSessionRecords. A page opened before still holds that address, so
// the coder's terminal answers to it. A session that runs is no address of
// another coder: resumed beside the coder that left it, it is a coder of its
// own.
func (s *Manager) Addressed(id string) (Running, bool) {
	return addressed(s.Snapshot(), id)
}

// KeyedAs is Addressed for an action on a session: it answers only for an
// address that names no stored session, the launch of a terminal or the key a
// coder was started under before its record appeared. Any other address is a
// session of its own, which a stop, a rename or a delete acts on and never on
// the running coder.
func (s *Manager) KeyedAs(id string) (Running, bool) {
	return keyed(s.Snapshot(), id)
}

func addressed(snap Snapshot, id string) (Running, bool) {
	var held Running
	found := false
	for _, r := range snap.Running {
		switch {
		case r.Identifier == id:
			return Running{}, false
		case r.Launch() == id:
			return r, true
		case r.TmuxSession == id:
			held, found = r, true
		case !found && slices.Contains(r.Carried, id):
			held, found = r, true
		}
	}
	return held, found
}

func keyed(snap Snapshot, id string) (Running, bool) {
	if slices.ContainsFunc(snap.Resumable, func(stored Session) bool { return stored.SessionID == id }) {
		return Running{}, false
	}
	return addressed(snap, id)
}

// addresses are the ids a page may hold for the coder: the launch of its
// terminal, the name of its pane and every session it was listed under.
func (r Running) addresses() []string {
	return append([]string{r.Launch(), r.TmuxSession}, r.Carried...)
}

// reached finds the running coder behind id in the last snapshot taken. It runs
// for every input, so it takes no new snapshot.
func (s *Manager) reached(id string) (Running, bool) {
	snap := s.snapshots.newest()
	for _, r := range snap.Running {
		if r.Identifier == id {
			return r, true
		}
	}
	return addressed(snap, id)
}

// ListedID answers the id the coder behind id is listed under, id itself if
// there is none. It takes no new snapshot, see reached.
func (s *Manager) ListedID(id string) string {
	if r, ok := s.reached(id); ok {
		return r.Identifier
	}
	return id
}

// paneOf names the pane of the coder behind id, id itself if there is none.
func (s *Manager) paneOf(id string) string {
	if r, ok := s.reached(id); ok {
		return r.TmuxSession
	}
	return id
}

// StartKeys answers, for the running coders among ids, every other address
// each was reached under, mapped to its id. A page opened before still holds
// such an address, see Addressed, and only one that Addressed leads to the
// coder is named for it.
func (s *Manager) StartKeys(ids []string) map[string]string {
	return startKeys(s.Snapshot().Running, ids)
}

func startKeys(running []Running, ids []string) map[string]string {
	snap := Snapshot{Running: running}
	keys := map[string]string{}
	for _, r := range running {
		if !slices.Contains(ids, r.Identifier) {
			continue
		}
		for _, address := range r.addresses() {
			if held, ok := addressed(snap, address); ok && held.TmuxSession == r.TmuxSession {
				keys[address] = r.Identifier
			}
		}
	}
	return keys
}

// movedPanes answers the running sessions whose pane was seen under another
// id on the tick before, and the panes of this tick. A pane seen for the first
// time counts as seen under its own name, a page may hold that address since
// the start.
func movedPanes(before map[string]string, running map[string]Running) ([]Running, map[string]string) {
	now := make(map[string]string, len(running))
	var moved []Running
	for id, r := range running {
		now[r.TmuxSession] = id
		was, ok := before[r.TmuxSession]
		if !ok {
			was = r.TmuxSession
		}
		if was != id {
			moved = append(moved, r)
		}
	}
	return moved, now
}

// OnMoved hands fn every session whose record appeared late, see
// LateSessionRecords, once its pane is tied to that record: from is the id
// the pane was announced under before, the key it keeps at first, to the
// record's id, which its signals carry from then on and its resume comes
// back under. A pane whose process switched sessions moves again, see
// SwitchingSessionRecords. Whatever was arranged under the old id follows
// it there, before any snapshot names the new id, so fn runs inside the
// snapshot and must not ask this manager anything.
func (s *Manager) OnMoved(fn func(from, to string)) {
	s.movesMu.Lock()
	s.moved = fn
	s.movesMu.Unlock()
}

func (s *Manager) announceMoves(running []Running) []lateMove {
	if _, ok := s.coder.SessionRepository().(LateSessionRecords); !ok {
		return nil
	}
	s.movesMu.Lock()
	defer s.movesMu.Unlock()
	var moves []lateMove
	moves, s.moves = lateMoves(s.moves, running)
	if s.moved != nil {
		for _, m := range moves {
			s.moved(m.from, m.to)
		}
	}
	return moves
}

type lateMove struct {
	pane, from, to string
	carried        []string
}

// lateMoves answers the panes whose session is another one than announced,
// each from the id announced before, and what is announced after them. A
// pane this process has not announced yet moves from the last session the
// pane carries, else from its own name, so a restart in between still moves
// what was arranged under the id before, and one whose process went back to
// the session it is named after moves back.
func lateMoves(announced map[string]string, running []Running) ([]lateMove, map[string]string) {
	next := make(map[string]string, len(running))
	var moves []lateMove
	for _, r := range running {
		next[r.TmuxSession] = r.Identifier
		from, ok := announced[r.TmuxSession]
		if !ok {
			from = r.TmuxSession
			if n := len(r.Carried); n > 0 {
				from = r.Carried[n-1]
			}
		}
		if from != r.Identifier {
			moves = append(moves, lateMove{pane: r.TmuxSession, from: from, to: r.Identifier, carried: r.Carried})
		}
	}
	return moves, next
}

// maxCarried bounds the sessions a pane remembers, a page that still holds
// an older one has missed that many switches.
const maxCarried = 16

// carry keeps every session a pane moved to on the pane itself, so a page
// that holds one reaches the pane after the next move and after a restart of
// the cockpit, see Addressed. The pane lives exactly as long as these
// addresses mean anything. A pane named after a stored session carries that
// one first, so no later session counts as the one it was started as, see
// startedAs. Best effort: a pane that went away needs none.
func (s *Manager) carry(moves []lateMove, stored []Session) {
	for _, m := range moves {
		carried := m.carried
		if len(carried) == 0 && m.from == m.pane && slices.ContainsFunc(stored, func(st Session) bool { return st.SessionID == m.pane }) {
			carried = []string{m.pane}
		}
		_ = s.tmux.SetOption(m.pane, coderIDsOption, strings.Join(carriedAfter(carried, m.to), " "))
	}
}

// startedAs reports whether id is the session a pane started without one
// took first, the one its launch name belongs to.
func startedAs(p tmux.Pane, id string) bool {
	carried := carriedIDs(p)
	return len(carried) == 0 || carried[0] == id
}

// carriedAfter is what a pane carries once it moved to id: id last, once.
func carriedAfter(carried []string, id string) []string {
	next := slices.DeleteFunc(slices.Clone(carried), func(c string) bool { return c == id })
	next = append(next, id)
	if len(next) > maxCarried {
		next = next[len(next)-maxCarried:]
	}
	return next
}

// carriedIDs reads the sessions a pane carries. Only the cockpit writes the
// option, a value that is no identifier is dropped all the same.
func carriedIDs(p tmux.Pane) []string {
	var ids []string
	for _, id := range strings.Fields(p.CoderIDs) {
		if _, err := terminal.ValidateIdentifier(id); err == nil {
			ids = append(ids, id)
		}
	}
	return ids
}
