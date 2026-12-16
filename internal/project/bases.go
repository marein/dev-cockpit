package project

import (
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/statefile"
)

// A base is the name of a branch, a tag or a commit, far shorter than the
// bound, which refuses a pasted text. A project keeps the picks of at most
// maxBasePicks branches, the oldest pick goes first.
const (
	maxBaseBytes = 512
	maxBasePicks = 100
)

var (
	ErrBaseTooLong  = fmt.Errorf("A base is a branch, tag or commit name of at most %d bytes.", maxBaseBytes)
	errBasesUnread  = errors.New("The picked bases could not be read, nothing was changed.")
	errBasesUnsaved = errors.New("The base could not be saved.")
)

// Bases keeps the base each branch of a project is measured against where
// somebody picked one in place of the suggestion, by project name and branch,
// "" for a detached HEAD, in one file under the state directory. Reads go
// through the file on every call, the lock only orders this process's read,
// modify and write.
type Bases struct {
	mu   sync.Mutex
	path string
}

type baseFile struct {
	Projects map[string]map[string]basePick `json:"projects,omitempty"`
}

type basePick struct {
	Base string    `json:"base"`
	At   time.Time `json:"at"`
}

// NewBases keeps the picks in <state-dir>/compare-bases.json.
func NewBases(stateDir string) *Bases {
	return &Bases{path: filepath.Join(stateDir, "compare-bases.json")}
}

// CheckBase refuses a base over the bound a pick is kept with.
func CheckBase(base string) error {
	if len(base) > maxBaseBytes {
		return ErrBaseTooLong
	}
	return nil
}

// all answers every project's picks by branch. A file that cannot be read
// answers none, which measures against the suggestion for one read.
func (b *Bases) all() map[string]map[string]string {
	var f baseFile
	statefile.Load(b.path, &f)
	out := make(map[string]map[string]string, len(f.Projects))
	for name, picks := range f.Projects {
		out[name] = make(map[string]string, len(picks))
		for branch, pick := range picks {
			out[name][branch] = pick.Base
		}
	}
	return out
}

// set keeps base for the branch of project, an empty one takes the pick away.
func (b *Bases) set(project, branch, base string) error {
	if err := CheckBase(base); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var f baseFile
	if err := statefile.Read(b.path, &f); err != nil {
		log.Printf("compare bases: %v", err)
		return errBasesUnread
	}
	picks := f.Projects[project]
	if base == "" {
		if _, ok := picks[branch]; !ok {
			return nil
		}
		delete(picks, branch)
	} else {
		if picks == nil {
			picks = map[string]basePick{}
		}
		picks[branch] = basePick{Base: base, At: time.Now().UTC()}
		for len(picks) > maxBasePicks {
			delete(picks, oldestPick(picks))
		}
	}
	if f.Projects == nil {
		f.Projects = map[string]map[string]basePick{}
	}
	f.Projects[project] = picks
	if len(picks) == 0 {
		delete(f.Projects, project)
	}
	if err := statefile.Write(b.path, 0o644, f); err != nil {
		log.Printf("compare bases: %v", err)
		return errBasesUnsaved
	}
	return nil
}

func oldestPick(picks map[string]basePick) string {
	oldest, first := "", true
	for branch, pick := range picks {
		if first || pick.At.Before(picks[oldest].At) {
			oldest, first = branch, false
		}
	}
	return oldest
}

// forget drops the picks of a project that is gone. A read that fails cannot
// tell whether there is anything to drop, so it leaves the file alone.
func (b *Bases) forget(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var f baseFile
	if err := statefile.Read(b.path, &f); err != nil {
		log.Printf("compare bases: %v, the picks of %s stay", err, name)
		return
	}
	if _, ok := f.Projects[name]; !ok {
		return
	}
	delete(f.Projects, name)
	statefile.Save(b.path, 0o644, f)
}
