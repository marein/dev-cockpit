package coder

import (
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/tmux"
)

// snapshotCache memoises Snapshot for a short TTL to soak up bursts of
// requests during page renders.
type snapshotCache struct {
	mu      sync.Mutex
	value   *Snapshot
	last    Snapshot
	expires time.Time
	ttl     time.Duration
	gen     uint64
}

func (c *snapshotCache) get() (Snapshot, uint64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.value != nil && time.Now().Before(c.expires) {
		return *c.value, c.gen, true
	}
	return Snapshot{}, c.gen, false
}

// newest answers the last snapshot taken, however old, for a caller that must
// not wait for a new one.
func (c *snapshotCache) newest() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

func (c *snapshotCache) advance() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	return c.gen
}

func (c *snapshotCache) put(s Snapshot) {
	c.mu.Lock()
	c.value, c.last = &s, s
	c.expires = time.Now().Add(c.ttl)
	c.gen++
	c.mu.Unlock()
}

func (c *snapshotCache) putIf(s Snapshot, gen uint64) {
	c.mu.Lock()
	if c.gen == gen {
		c.value, c.last = &s, s
		c.expires = time.Now().Add(c.ttl)
		c.gen++
	}
	c.mu.Unlock()
}

func (c *snapshotCache) invalidate() {
	c.mu.Lock()
	c.value = nil
	c.gen++
	c.mu.Unlock()
}

// scanRunning derives the verified Running list and the leftover Inactive
// resumables. Panes are attributed through the @dc_coder tmux options set at
// launch; the pane name doubles as the session id (for copilot after the
// promote rename), so a store hit needs no further verification. Panes without
// the options predate the option tagging and go through the legacy process
// scan.
func scanRunning(panes []tmux.Pane, resumable []Session, prov Coder) (running []Running, inactive []Session) {
	resumableByID := map[string]Session{}
	for _, r := range resumable {
		resumableByID[r.SessionID] = r
	}
	runningIDs := map[string]bool{}
	legacy := legacyScanner{prov: prov, resumable: resumable}
	switching := switchesSessions(prov)
	for _, p := range panes {
		if p.Coder != "" {
			if p.Coder != prov.ID() {
				continue
			}
			match, ok := resumableByID[p.Name]
			late := false
			if !ok || switching {
				held, tied := lateRecord(p, prov, resumableByID)
				if !tied && switching {
					held, tied = lastCarried(p, resumableByID)
				}
				if tied {
					match, late = held, !ok
					ok = true
				}
			}
			if ok {
				name := DisplayName(match.Name, match.SessionID)
				// A record that appeared late carries no name until the CLI
				// gives it one, the pane keeps the name it was started with.
				// That name is the first record's, a session the process
				// switched to later is another one.
				if late && p.CoderName != "" && name == DisplayName("", match.SessionID) && startedAs(p, match.SessionID) {
					name = p.CoderName
				}
				running = append(running, Running{
					Identifier:   match.SessionID,
					TmuxSession:  p.Name,
					PID:          p.PID,
					Name:         name,
					StartedAt:    p.StartTime(),
					CWD:          match.CWD,
					TabPos:       p.TabPosition(),
					TabGroup:     p.TabGroup,
					TabGroupPos:  p.TabGroupPosition(),
					TabGroupName: p.TabGName,
					TabGroupCol:  p.TabGroupColumn(),
					Carried:      carriedIDs(p),
				})
				runningIDs[match.SessionID] = true
				continue
			}
			// No store record yet (e.g. copilot before its session file
			// appears): fall back to the launch-time option values.
			running = append(running, Running{
				Identifier:   p.Name,
				TmuxSession:  p.Name,
				PID:          p.PID,
				Name:         DisplayName(p.CoderName, p.Name),
				StartedAt:    p.StartTime(),
				CWD:          p.CoderDir,
				TabPos:       p.TabPosition(),
				TabGroup:     p.TabGroup,
				TabGroupPos:  p.TabGroupPosition(),
				TabGroupName: p.TabGName,
				TabGroupCol:  p.TabGroupColumn(),
				Carried:      carriedIDs(p),
			})
			continue
		}
		if p.ShellName != "" {
			continue
		}
		if r, id, ok := legacy.match(p); ok {
			running = append(running, r)
			if id != "" {
				runningIDs[id] = true
			}
		}
	}
	for _, r := range resumable {
		if !runningIDs[r.SessionID] {
			inactive = append(inactive, r)
		}
	}
	return running, inactive
}

// listPanesBestEffort returns the current panes, treating a listing failure
// as "no panes".
func (s *Manager) listPanesBestEffort() []tmux.Pane {
	panes, _ := s.tmux.ListPanes()
	return panes
}
