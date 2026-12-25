package cost

import (
	"maps"
	"path/filepath"
	"time"

	"github.com/marein/dev-cockpit/internal/statefile"
)

// owner is who a session belongs to, as the cockpit last said. A known owner
// came from the cockpit's list or from the workspace of an assistant or a
// global trigger, a guess from the directory alone, and a better guess
// replaces it. Name is a coder's name, the others' live under their id. Seen is the day the list
// or a booking last named the session: an owner no row refers to stays
// while that day is within the months kept, so a session listed before it
// spent keeps its owner.
type owner struct {
	Kind      Kind      `json:"kind"`
	Project   string    `json:"project,omitempty"`
	Assistant string    `json:"assistant,omitempty"`
	Trigger   string    `json:"trigger,omitempty"`
	Name      string    `json:"name,omitempty"`
	Known     bool      `json:"known,omitempty"`
	Seen      time.Time `json:"seen"`
}

// lastName is the name of an assistant or a global trigger as it was last
// said, kept for its bookings after it is gone.
type lastName struct {
	Name string    `json:"name"`
	Seen time.Time `json:"seen"`
}

// directory is sessions.json: the owners of the sessions by coder/session
// and the names of the assistants and the global triggers by their id. The
// collector keeps it from what the cockpit lists, the pages only read it.
type directory struct {
	Sessions   map[string]owner    `json:"sessions"`
	Assistants map[string]lastName `json:"assistants"`
	Triggers   map[string]lastName `json:"triggers"`
}

func (d *directory) ensure() {
	if d.Sessions == nil {
		d.Sessions = map[string]owner{}
	}
	if d.Assistants == nil {
		d.Assistants = map[string]lastName{}
	}
	if d.Triggers == nil {
		d.Triggers = map[string]lastName{}
	}
}

func (d directory) clone() directory {
	return directory{Sessions: maps.Clone(d.Sessions), Assistants: maps.Clone(d.Assistants), Triggers: maps.Clone(d.Triggers)}
}

func (d directory) equal(o directory) bool {
	return maps.Equal(d.Sessions, o.Sessions) && maps.Equal(d.Assistants, o.Assistants) && maps.Equal(d.Triggers, o.Triggers)
}

// attribution is who spent a row of the session now. A session nobody
// named is other.
func (d directory) attribution(coder, session string) Attribution {
	o, ok := d.Sessions[coder+"/"+session]
	if !ok {
		return Attribution{Kind: KindOther}
	}
	switch o.Kind {
	case KindAssistant:
		return Attribution{Kind: KindAssistant, Assistant: o.Assistant, Name: d.Assistants[o.Assistant].Name}
	case KindTrigger:
		return Attribution{Kind: KindTrigger, Trigger: o.Trigger, Name: d.Triggers[o.Trigger].Name}
	}
	return Attribution{Kind: o.Kind, Project: o.Project, Name: o.Name}
}

// day is the stamp of Seen: a day is all the pruning reads, and a booking
// within the same day leaves the file as it is.
func day(now time.Time) time.Time { return now.UTC().Truncate(24 * time.Hour) }

func (s *Service) placeOf(cwd string) Place {
	if s.place == nil || cwd == "" {
		return Place{}
	}
	return s.place(cwd)
}

// booked notes that a session spent. A session without a known owner is
// placed by its directory: the workspace of an assistant or a global trigger
// names its owner for good, anything else is a guess of kind other in the project the
// directory lies in.
func (s *Service) booked(d *directory, key, cwd string, now time.Time) {
	o, ok := d.Sessions[key]
	if !ok || !o.Known {
		place := s.placeOf(cwd)
		own, workspace := place.owner()
		switch {
		case workspace:
			o = own
		case !ok:
			o = owner{Kind: KindOther, Project: place.Project}
		case o.Project == "":
			o.Project = place.Project
		}
	}
	o.Seen = day(now)
	d.Sessions[key] = o
}

// updateOwners changes sessions.json, writes it if anything moved and says
// whether it did. A file that cannot be read is not written: its owners are
// unknown, not none.
func (s *Service) updateOwners(change func(d *directory)) (bool, error) {
	s.owners.Lock()
	defer s.owners.Unlock()
	d, err := s.loadOwners()
	if err != nil {
		return false, err
	}
	before := d.clone()
	change(&d)
	if d.equal(before) {
		return false, nil
	}
	if err := statefile.Write(filepath.Join(s.dir, sessionsFile), 0o600, d); err != nil {
		return false, err
	}
	s.wrote()
	return true, nil
}

func (s *Service) loadOwners() (directory, error) {
	var d directory
	if err := readFile(filepath.Join(s.dir, sessionsFile), &d); err != nil {
		return directory{}, err
	}
	d.ensure()
	return d, nil
}

// Owners is what the cockpit runs right now: its coder sessions, running or
// stored, and the names of its assistants and its global triggers by id.
type Owners struct {
	Coders     []CoderSession
	Assistants map[string]string
	Triggers   map[string]string
}

// CoderSession is a coder session the cockpit lists, with its name and the
// directory it runs in.
type CoderSession struct {
	Coder, Session, Name, CWD string
}

// NoteOwners names every coder session, every assistant and every global
// trigger the cockpit runs now. A name stays for its bookings once its owner is gone.
func (s *Service) NoteOwners(o Owners) error {
	seen := day(s.now())
	changed, err := s.updateOwners(func(d *directory) {
		for _, c := range o.Coders {
			place := s.placeOf(c.CWD)
			own, workspace := place.owner()
			if !workspace {
				own = owner{Kind: KindCoder, Project: place.Project, Name: c.Name, Known: true}
			}
			own.Seen = seen
			d.Sessions[c.Coder+"/"+c.Session] = own
		}
		for id, name := range o.Assistants {
			d.Assistants[id] = lastName{Name: name, Seen: seen}
		}
		for id, name := range o.Triggers {
			d.Triggers[id] = lastName{Name: name, Seen: seen}
		}
	})
	if changed {
		s.announce()
	}
	return err
}

// noteSpent notes the sessions that spent, by coder/session with their
// directory, and drops the owners that neither the rows nor anybody since
// cut named.
func (s *Service) noteSpent(spent map[string]string, rows []Row, cut, now time.Time) (bool, error) {
	return s.updateOwners(func(d *directory) {
		for key, cwd := range spent {
			s.booked(d, key, cwd, now)
		}
		d.prune(rows, cut)
	})
}

// prune drops the owners no row refers to and nobody named since cut, and
// the names of assistants and global triggers no owner refers to and nobody
// named since cut.
func (d *directory) prune(rows []Row, cut time.Time) {
	used := map[string]bool{}
	for _, r := range rows {
		used[r.Coder+"/"+r.Session] = true
	}
	assistants, triggers := map[string]bool{}, map[string]bool{}
	for key, o := range d.Sessions {
		if !used[key] && o.Seen.Before(cut) {
			delete(d.Sessions, key)
			continue
		}
		assistants[o.Assistant], triggers[o.Trigger] = true, true
	}
	pruneNames(d.Assistants, assistants, cut)
	pruneNames(d.Triggers, triggers, cut)
}

func pruneNames(names map[string]lastName, used map[string]bool, cut time.Time) {
	maps.DeleteFunc(names, func(id string, n lastName) bool { return !used[id] && n.Seen.Before(cut) })
}
