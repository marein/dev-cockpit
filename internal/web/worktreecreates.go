package web

import (
	"context"
	"errors"
	"sync"
	"time"
)

// worktreeStopTimeout bounds how long a stopping cockpit waits for its running
// worktree creates. A copy that is told to end needs a moment, a checkout may
// need longer.
const worktreeStopTimeout = 10 * time.Second

// worktreeCreates holds the running worktree creates, so a stop of this process
// leaves no half copied file and no missing file without news.
type worktreeCreates struct {
	mu       sync.Mutex
	stopping bool
	running  map[chan struct{}]context.CancelFunc
}

// begin registers a create until done is called. The context it answers ends
// when the cockpit stops. Once it stops, no new create begins.
func (w *worktreeCreates) begin(parent context.Context) (ctx context.Context, done func(), err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopping {
		return nil, nil, errors.New("The cockpit is stopping. Try again when it is back.")
	}
	ctx, cancel := context.WithCancel(parent)
	ended := make(chan struct{})
	if w.running == nil {
		w.running = map[chan struct{}]context.CancelFunc{}
	}
	w.running[ended] = cancel
	return ctx, func() {
		cancel()
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.running, ended)
		close(ended)
	}, nil
}

// SettleWorktrees ends the copying into new worktrees and waits, for up to
// worktreeStopTimeout, until each create removed its half files and told what is
// missing. No create begins until release. It runs before this process ends.
func (s *Server) SettleWorktrees() (release func()) {
	w := &s.worktreeCreates
	w.mu.Lock()
	w.stopping = true
	var running []chan struct{}
	for ended, cancel := range w.running {
		cancel()
		running = append(running, ended)
	}
	w.mu.Unlock()
	release = func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.stopping = false
	}
	late := time.After(worktreeStopTimeout)
	for _, ended := range running {
		select {
		case <-ended:
		case <-late:
			return release
		}
	}
	return release
}
