package chatbot

import (
	"time"

	"github.com/marein/dev-cockpit/internal/statefile"
)

// longestWait bounds how long one refusal holds a thread back.
const longestWait = time.Hour

const waits = "waits.json"

// WaitOf is the wait a platform named in seconds, one second where it named
// none.
func WaitOf(seconds int) time.Duration {
	return time.Duration(min(max(seconds, 1), int(longestWait/time.Second))) * time.Second
}

// pause is how long a platform asked a thread to wait: until Posts it gets no
// new post, until Edits no change of a post either. Only a refused change sets
// Edits, so what a member clicked still shows while the thread's posts wait.
type pause struct {
	Posts time.Time `json:"posts"`
	Edits time.Time `json:"edits,omitzero"`
}

// readPauses answers the pauses by thread, read from the file once. A time
// further away than any wait comes from a clock that was set back since. The
// caller holds mu.
func (c *Core) readPauses() map[string]pause {
	if c.pauses != nil {
		return c.pauses
	}
	var stored map[string]pause
	statefile.Load(c.path(waits), &stored)
	c.pauses = map[string]pause{}
	now := time.Now()
	for key, p := range stored {
		posts, edits := p.Posts.Sub(now), p.Edits.Sub(now)
		if posts <= 0 || posts > longestWait {
			continue
		}
		p = pause{Posts: now.Add(posts)}
		if edits > 0 {
			p.Edits = now.Add(min(edits, posts))
		}
		c.pauses[key] = p
	}
	return c.pauses
}

// pause holds the thread key back for wait, a later end stays.
func (c *Core) pause(key string, wait time.Duration, edit bool) {
	until := time.Now().Add(wait)
	c.mu.Lock()
	defer c.mu.Unlock()
	all := c.readPauses()
	p := all[key]
	if until.After(p.Posts) {
		p.Posts = until
	}
	if edit && until.After(p.Edits) {
		p.Edits = until
	}
	all[key] = p
	if err := statefile.Write(c.path(waits), 0o600, all); err != nil {
		c.logf("a wait could not be stored: %v", err)
	}
}

// paused says the thread key waits with its posts, or with its edits. A pause
// stands until endPauses takes it, so none ends unseen between two scans.
func (c *Core) paused(key string, edit bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.readPauses()[key]
	if edit {
		return !p.Edits.IsZero()
	}
	return !p.Posts.IsZero()
}

// endPauses takes the pauses that are over and says whether what was held back
// may go on: one was over, or a message a last note waited for was heard.
func (c *Core) endPauses() (ended bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ended, c.heard = c.heard, false
	now := time.Now()
	for key, p := range c.readPauses() {
		if !p.Posts.After(now) {
			delete(c.pauses, key)
			ended = true
		} else if !p.Edits.IsZero() && !p.Edits.After(now) {
			c.pauses[key] = pause{Posts: p.Posts}
			ended = true
		}
	}
	return ended
}

// nextEnd fires when the next pause is over, never while there is none.
func (c *Core) nextEnd() <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	var next time.Time
	for _, p := range c.readPauses() {
		for _, at := range []time.Time{p.Posts, p.Edits} {
			if !at.IsZero() && (next.IsZero() || at.Before(next)) {
				next = at
			}
		}
	}
	if next.IsZero() {
		return nil
	}
	return time.After(time.Until(next))
}

// over says the platform refused a call for good, no later try mends it. Any
// other failure may name a wait, which holds the thread of t back, after a
// failed edit its other edits too.
func (b *Bot) over(t Tie, err error, edit bool) bool {
	fault, wait := b.p.Judge(err)
	if wait > 0 {
		b.c.pause(t.key(), wait, edit)
	}
	return fault == FaultLost || fault == FaultRefused
}

// Failed takes the wait a post the platform made on its own was refused with.
func (b *Bot) Failed(channel, thread string, err error) {
	b.over(Tie{Team: b.p.Team(), Channel: channel, Thread: thread}, err, false)
}
