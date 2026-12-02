package web

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/git"
	"github.com/marein/dev-cockpit/internal/project"
)

// projectGitRead is what the aside reads of one working copy: the status
// glance with its fingerprint, and the pair the editor's compare opens on. ok
// false is a status git did not answer.
type projectGitRead struct {
	ok     bool
	glance git.Glance
	since  git.Since
	err    error
}

// projectGitKept is how long a working copy's read stays without a request
// asking for it. The pair of a large repository holds thousands of files.
const projectGitKept = 30 * time.Minute

// projectGitCache keeps the last read of every working copy the aside showed,
// under the fingerprint it was read at, for every tab and every request. A
// working copy whose fingerprint did not move answers from here, and the pair
// is what makes that worth it: a status of a large repository takes a tenth
// of a second, the pair seconds.
//
// While the git poller watches a project, its last round's fingerprint is the
// key, and a read answers without one git call. Without a poller a read takes
// the status itself and skips the pair when the fingerprint held. The poller
// publishes one signal per round in which a working copy moved, every open
// tab pulls on it, and the reads of one working copy run one at a time, so a
// round costs one read however many tabs ask: a read waiting behind another
// finds the round's read made. A write of the cockpit itself signals at once,
// before the poller saw it, so it drops the poller's fingerprint until its
// next round.
//
// The zero value is ready.
type projectGitCache struct {
	mu      sync.Mutex
	entries map[string]*projectGitEntry
	polls   map[string]projectGitPoll
	runs    uint64
	swept   time.Time
}

// projectGitEntry is one working copy's read. Its lock is held through a read,
// which is what makes a second request wait for the first instead of reading
// the same working copy again.
type projectGitEntry struct {
	mu    sync.Mutex
	read  *projectGitRead
	key   git.Fingerprint
	asked git.Fingerprint
	used  time.Time
}

// projectGitPoll is the fingerprint the poller of a project read last, by the
// poller's run, so a run that ended cannot take a newer run's fingerprint
// along.
type projectGitPoll struct {
	run   uint64
	path  string
	print git.Fingerprint
}

// read answers p's working copy from the cache where the key held, and reads
// it where it moved or was never read.
func (c *projectGitCache) read(ctx context.Context, p project.Project) projectGitRead {
	path := filepath.Clean(p.Path)
	entry := c.entry(path)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	entry.used = time.Now()
	print, polled := c.polled(p.Name, path)
	if entry.read != nil && polled && (entry.key == print || entry.asked == print) {
		return *entry.read
	}
	repo := git.New(path)
	glance, ok := repo.Glance(ctx)
	if !ok {
		return projectGitRead{}
	}
	read := projectGitRead{ok: true, glance: glance}
	switch {
	case !glance.Repo:
	case entry.read != nil && entry.key == glance.Print:
		read.since, read.err = entry.read.since, entry.read.err
	default:
		read.since, read.err = repo.Since(ctx)
	}
	// A read nobody answered says nothing about the working copy, the next
	// request asks again.
	if errors.Is(read.err, git.ErrNoAnswer) {
		return read
	}
	entry.read, entry.key, entry.asked = &read, glance.Print, git.Fingerprint{}
	if polled {
		entry.asked = print
	}
	return read
}

func (c *projectGitCache) entry(path string) *projectGitEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]*projectGitEntry{}
	}
	now := time.Now()
	if now.Sub(c.swept) > time.Minute {
		c.swept = now
		for key, entry := range c.entries {
			if entry.mu.TryLock() {
				if now.Sub(entry.used) > projectGitKept {
					delete(c.entries, key)
				}
				entry.mu.Unlock()
			}
		}
	}
	entry := c.entries[path]
	if entry == nil {
		entry = &projectGitEntry{}
		c.entries[path] = entry
	}
	return entry
}

func (c *projectGitCache) polled(name, path string) (git.Fingerprint, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	poll, ok := c.polls[name]
	if !ok || poll.path != path {
		return git.Fingerprint{}, false
	}
	return poll.print, true
}

// startPoll numbers a poller's run.
func (c *projectGitCache) startPoll() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.runs++
	return c.runs
}

// poll takes the fingerprint a round of the poller run read.
func (c *projectGitCache) poll(run uint64, p project.Project, print git.Fingerprint) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.polls == nil {
		c.polls = map[string]projectGitPoll{}
	}
	c.polls[p.Name] = projectGitPoll{run: run, path: filepath.Clean(p.Path), print: print}
}

// endPoll drops the fingerprint of run, which no round renews any more.
func (c *projectGitCache) endPoll(run uint64, name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if poll, ok := c.polls[name]; ok && poll.run == run {
		delete(c.polls, name)
	}
}

// moved drops the poller's fingerprint of a project the cockpit just wrote,
// whatever run read it.
func (c *projectGitCache) moved(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.polls, name)
}
