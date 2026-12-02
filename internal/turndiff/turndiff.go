// Package turndiff keeps what one steered coder changed in its project
// between the start of a leg of its job and the report that ends it. A leg
// starts when the job is steered or, after a report, when its assistant
// writes to the coder again; the report ends it. Both ends are snapshots of
// the working copy (git.Repo.Snapshot), so what was dirty before the leg
// does not count, untracked files and commits made during it do, and the
// user's repository keeps its index, HEAD and refs.
//
// What is kept is derived and bounded: the open legs, and per assistant the
// newest turns, each cut per file and as a whole. It stays out of the
// backup.
package turndiff

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/git"
	"github.com/marein/dev-cockpit/internal/statefile"
)

const (
	maxTurns      = 100
	maxFiles      = 300
	maxFilePatch  = 64 << 10
	maxTurnPatch  = 512 << 10
	legsFileName  = "legs.json"
	indexFileName = "index.json"
	staleLeg      = 24 * time.Hour
	snapshotLimit = time.Minute
)

// SettingKey is the settings store key that switches the turns on (value
// "on"). Off by default, as every snapshot is a walk of the whole working
// copy. Off, turns kept earlier stay on disk and show again once it is on.
const SettingKey = "assistant-turn-changes"

var idPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// Snapshot is the working copy of a project at one moment. Tree is empty
// where the project has no repository or could not be read, which ends in
// no turn.
type Snapshot struct {
	Project string    `json:"project"`
	Tree    string    `json:"tree,omitempty"`
	At      time.Time `json:"at"`
}

// Leg names one job: its assistant, its coder and when it was steered, so
// a leg of a job steered again on the same coder is not taken for the old
// one's.
type Leg struct {
	Owner    string
	Terminal string
	Job      time.Time
}

type openLeg struct {
	Owner string    `json:"owner"`
	Job   time.Time `json:"job"`
	Start Snapshot  `json:"start"`
}

// File is one changed path of a turn. Patch holds its hunks, empty for a
// binary file and for a change without lines; Cut says a bound cut it or
// left it out.
type File struct {
	Path    string `json:"path"`
	From    string `json:"from,omitempty"`
	Status  string `json:"status"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Binary  bool   `json:"binary,omitempty"`
	Patch   string `json:"patch,omitempty"`
	Cut     bool   `json:"cut,omitempty"`
}

// Summary is the line a turn is read by. Cut says git's output cap cut the
// list, so there are more files than counted.
type Summary struct {
	Files   int  `json:"files"`
	Added   int  `json:"added"`
	Removed int  `json:"removed"`
	Cut     bool `json:"cut,omitempty"`
}

// Turn is what one leg changed. Summary counts every file, Files holds the
// first maxFiles of them. Summary stands under its own key, embedded flat its
// files count would share the key of the list and be dropped.
type Turn struct {
	Summary `json:"summary"`
	Project string    `json:"project"`
	At      time.Time `json:"at"`
	Files   []File    `json:"files"`
}

type indexEntry struct {
	MessageID string `json:"messageId"`
	Summary
}

// Service owns the folder of the turns.
type Service struct {
	root    string
	resolve func(project string) (string, bool)
	on      func() bool
	now     func() time.Time
	mu      sync.Mutex
}

// New keeps its state under root. resolve answers the folder of a project,
// on whether the turns are switched on, asked on every call.
func New(root string, resolve func(project string) (string, bool), on func() bool) *Service {
	return &Service{root: root, resolve: resolve, on: on, now: time.Now}
}

func (s *Service) enabled() bool { return s != nil && s.on() }

// Take snapshots the project now.
func (s *Service) Take(project string) Snapshot {
	if !s.enabled() {
		return Snapshot{Project: project}
	}
	snap := Snapshot{Project: project, At: s.now().UTC()}
	dir, ok := s.resolve(project)
	if !ok {
		return snap
	}
	ctx, cancel := context.WithTimeout(context.Background(), snapshotLimit)
	defer cancel()
	tree, ok, err := git.New(dir).Snapshot(ctx)
	if err != nil {
		log.Printf("turndiff: snapshot of %s: %v", project, err)
	}
	if ok && err == nil {
		snap.Tree = tree
	}
	return snap
}

// Begin starts a leg at start, in place of any leg its coder had.
func (s *Service) Begin(leg Leg, start Snapshot) {
	if !s.enabled() || !idPattern.MatchString(leg.Owner) || leg.Terminal == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	legs, ok := s.legs()
	if !ok {
		return
	}
	now := s.now()
	for terminal, open := range legs {
		if now.Sub(open.Start.At) > staleLeg {
			delete(legs, terminal)
		}
	}
	legs[leg.Terminal] = openLeg{Owner: leg.Owner, Job: leg.Job.UTC(), Start: start}
	statefile.Save(s.legsPath(), 0o600, legs)
}

// Started answers whether the job has a leg open.
func (s *Service) Started(leg Leg) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	legs, _ := s.legs()
	_, ok := find(legs, leg)
	return ok
}

// Finish ends the job's open leg with the report messageID and keeps what it
// changed under that id. A leg it finds is taken off, also when nothing
// changed; terminals lists the keys the coder may stand under.
func (s *Service) Finish(leg Leg, messageID string, terminals ...string) {
	if s == nil || !idPattern.MatchString(leg.Owner) || !idPattern.MatchString(messageID) {
		return
	}
	if _, err := os.Stat(s.turnPath(leg.Owner, messageID)); err == nil {
		return
	}
	s.mu.Lock()
	legs, _ := s.legs()
	var open openLeg
	var key string
	for _, terminal := range append([]string{leg.Terminal}, terminals...) {
		if found, ok := find(legs, Leg{Owner: leg.Owner, Terminal: terminal, Job: leg.Job}); ok {
			open, key = found, terminal
			break
		}
	}
	if key != "" {
		delete(legs, key)
		statefile.Save(s.legsPath(), 0o600, legs)
	}
	s.mu.Unlock()
	if key == "" || open.Start.Tree == "" || !s.enabled() {
		return
	}
	end := s.Take(open.Start.Project)
	if end.Tree == "" || end.Tree == open.Start.Tree {
		return
	}
	dir, ok := s.resolve(open.Start.Project)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), snapshotLimit)
	defer cancel()
	diff, err := git.New(dir).DiffTrees(ctx, open.Start.Tree, end.Tree)
	if err != nil {
		log.Printf("turndiff: diff of %s: %v", open.Start.Project, err)
		return
	}
	turn := bound(diff, open.Start.Project, end.At)
	if turn.Files == nil {
		return
	}
	s.keep(leg.Owner, messageID, turn)
}

func find(legs map[string]openLeg, leg Leg) (openLeg, bool) {
	open, ok := legs[leg.Terminal]
	if !ok || open.Owner != leg.Owner || !open.Job.Equal(leg.Job) {
		return openLeg{}, false
	}
	return open, true
}

func (s *Service) keep(owner, messageID string, turn Turn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var index []indexEntry
	if err := statefile.Read(s.indexPath(owner), &index); err != nil {
		log.Printf("turndiff: %v", err)
		return
	}
	if err := statefile.Write(s.turnPath(owner, messageID), 0o600, turn); err != nil {
		log.Printf("turndiff: %v", err)
		return
	}
	index = slices.DeleteFunc(index, func(e indexEntry) bool { return e.MessageID == messageID })
	index = append(index, indexEntry{MessageID: messageID, Summary: turn.Summary})
	if over := len(index) - maxTurns; over > 0 {
		for _, gone := range index[:over] {
			if idPattern.MatchString(gone.MessageID) {
				os.Remove(s.turnPath(owner, gone.MessageID))
			}
		}
		index = slices.Clone(index[over:])
	}
	statefile.Save(s.indexPath(owner), 0o600, index)
}

// Summaries answers the line of every turn an assistant keeps, by report.
func (s *Service) Summaries(owner string) map[string]Summary {
	if !s.enabled() || !idPattern.MatchString(owner) {
		return nil
	}
	var index []indexEntry
	statefile.Load(s.indexPath(owner), &index)
	out := make(map[string]Summary, len(index))
	for _, e := range index {
		out[e.MessageID] = e.Summary
	}
	return out
}

// ErrNotFound says an assistant keeps no turn under that report.
var ErrNotFound = errors.New("There are no changes kept for this report.")

// Get answers the turn of one report of an assistant.
func (s *Service) Get(owner, messageID string) (Turn, error) {
	if s == nil || !idPattern.MatchString(owner) || !idPattern.MatchString(messageID) {
		return Turn{}, ErrNotFound
	}
	if _, ok := s.Summaries(owner)[messageID]; !ok {
		return Turn{}, ErrNotFound
	}
	var turn Turn
	statefile.Load(s.turnPath(owner, messageID), &turn)
	if turn.Files == nil {
		return Turn{}, ErrNotFound
	}
	return turn, nil
}

// Forget drops everything kept for an assistant that is gone.
func (s *Service) Forget(owner string) {
	if s == nil || !idPattern.MatchString(owner) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.RemoveAll(filepath.Join(s.root, owner)); err != nil {
		log.Printf("turndiff: %v", err)
	}
	legs, ok := s.legs()
	if !ok {
		return
	}
	for terminal, open := range legs {
		if open.Owner == owner {
			delete(legs, terminal)
		}
	}
	statefile.Save(s.legsPath(), 0o600, legs)
}

func (s *Service) legs() (map[string]openLeg, bool) {
	legs := map[string]openLeg{}
	if err := statefile.Read(s.legsPath(), &legs); err != nil {
		log.Printf("turndiff: %v", err)
		return legs, false
	}
	return legs, true
}

func (s *Service) legsPath() string { return filepath.Join(s.root, legsFileName) }

func (s *Service) indexPath(owner string) string {
	return filepath.Join(s.root, owner, indexFileName)
}

func (s *Service) turnPath(owner, messageID string) string {
	return filepath.Join(s.root, owner, "turn-"+messageID+".json")
}
