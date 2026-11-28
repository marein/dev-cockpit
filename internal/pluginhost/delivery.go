package pluginhost

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/statefile"
	"github.com/marein/dev-cockpit/plugin"
)

// handlerTries is how often a handler gets one event before it is skipped
// for that handler.
const handlerTries = 3

// readPause is the wait before a reader tries again after the outbox could
// not be read.
const readPause = time.Second

// CursorsDir is where the compiled plugins' cursors of a state directory
// lie. It stands beside the outbox, not in it, so a cursor outlives an
// outbox that starts over and its plugin hears of that.
func CursorsDir(stateDir string) string { return filepath.Join(stateDir, "plugin-cursors") }

// cursors are the compiled plugins' cursors, one file per plugin with the
// Seq of the last event its handlers returned from.
type cursors struct {
	dir string
	mu  sync.Mutex
}

type cursorState struct {
	Seq int64 `json:"seq"`
}

func (c *cursors) path(id string) string { return filepath.Join(c.dir, id+".json") }

// start answers the Seq a compiled plugin reads after: its cursor, or the
// head for a plugin without one, which is written before the plugin hears
// anything, so a kill before its first event cannot move its start past
// what came since. A cursor that cannot be read starts at the oldest event
// the outbox keeps, a repeat is better than a loss.
func (c *cursors) start(ctx context.Context, id string, head int64) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	var cursor *cursorState
	if err := statefile.Read(c.path(id), &cursor); err != nil {
		log.Printf("plugin %s: its cursor could not be read, it reads the outbox from the oldest event: %v", id, err)
		return 0
	}
	if cursor != nil {
		return cursor.Seq
	}
	c.write(ctx, id, head)
	return head
}

// move writes a compiled plugin's cursor, unless its Serve ended: a switch
// off drops the cursor, and a handler that returns behind it moves nothing.
func (c *cursors) move(ctx context.Context, id string, seq int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.write(ctx, id, seq)
}

func (c *cursors) write(ctx context.Context, id string, seq int64) {
	if ctx.Err() != nil {
		return
	}
	if err := statefile.Write(c.path(id), 0o600, cursorState{Seq: seq}); err != nil {
		log.Printf("plugin %s: its cursor could not be written: %v", id, err)
	}
}

// drop removes the cursor of a plugin switched off, whose Serve ended, so
// the next switch on starts at the head.
func (c *cursors) drop(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.Remove(c.path(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("plugin %s: its cursor could not be removed: %v", id, err)
	}
}

// keep removes at the start the cursors of every plugin keep does not name:
// one the build dropped, or an optional one switched off.
func (c *cursors) keep(keep map[string]bool) {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if id, ok := strings.CutSuffix(entry.Name(), ".json"); ok && !keep[id] {
			c.drop(id)
		}
	}
}

// deliver hands the outbox to one compiled plugin's handlers from after on,
// until ctx ends. Every event of a handler's sources runs that handler, a
// gap runs every handler, and the cursor moves once they returned. The
// cursor also moves where the plugin read up to the head over events of
// sources it does not take, so a quiet plugin's cursor does not fall behind
// the retention.
func deliver(ctx context.Context, box *Outbox, marks *cursors, id string, handlers []eventHandler, after int64, skipped func(plugin.Event, string)) {
	written := after
	for ctx.Err() == nil {
		wake := box.Wait()
		events, more, err := box.Pending(after)
		if err != nil {
			log.Printf("plugin %s: %v", id, err)
			select {
			case <-ctx.Done():
			case <-time.After(readPause):
			}
			continue
		}
		for _, ev := range events {
			ran := false
			for _, h := range handlers {
				if ev.Source == plugin.EventGap || h.sources[ev.Source] {
					ran = true
					handle(ctx, id, h, ev, skipped)
				}
			}
			if ctx.Err() != nil {
				return
			}
			after = ev.Seq
			if ran {
				marks.move(ctx, id, after)
				written = after
			}
		}
		if more {
			continue
		}
		if written != after {
			marks.move(ctx, id, after)
			written = after
		}
		select {
		case <-ctx.Done():
		case <-wake:
		}
	}
}

// handle runs one handler on one event and runs it again where it panics,
// up to handlerTries times, then the event is skipped for this handler: a
// journal line and skipped report it.
func handle(ctx context.Context, id string, h eventHandler, ev plugin.Event, skipped func(plugin.Event, string)) {
	for try := 1; ctx.Err() == nil; try++ {
		failure := call(h, ev)
		if failure == "" {
			return
		}
		if try == handlerTries {
			log.Printf("plugin %s: skipped the event %s after %d panics of its handler: %s", id, ev.ID, try, failure)
			skipped(ev, failure)
			return
		}
		log.Printf("plugin %s: its event handler panicked on the event %s: %s", id, ev.ID, failure)
	}
}

// call runs a handler once and answers what it panicked with, "" for none.
func call(h eventHandler, ev plugin.Event) (failure string) {
	defer func() {
		if r := recover(); r != nil {
			failure = fmt.Sprint(r)
			if failure == "" {
				failure = "a panic without a message"
			}
		}
	}()
	h.handle(ev)
	return ""
}

// deliverCompiled has every compiled plugin that runs read its events, under
// ops at the start. Before, it drops the cursors of the ones this start does
// not run: a plugin the build dropped and an optional one switched off. An
// optional one whose switches cannot be read keeps its cursor.
func (h *Host) deliverCompiled() {
	box := h.cfg.Outbox
	if box == nil {
		return
	}
	keep := map[string]bool{}
	for _, s := range h.cfg.Compiled {
		keep[s.ID()] = true
	}
	var st hostState
	err := statefile.Read(enabledPath(h.cfg.StateDir), &st)
	for _, o := range h.optional {
		keep[o.id] = err != nil || slices.Contains(st.On, o.id)
	}
	h.cursors.keep(keep)
	for _, s := range h.cfg.Compiled {
		h.deliver(s)
	}
	for _, s := range h.Optional() {
		h.deliver(s)
	}
}

// deliver has one compiled plugin's handlers read the outbox from its cursor
// until its Serve ends.
func (h *Host) deliver(s *Serve) {
	box := h.cfg.Outbox
	if box == nil || len(s.handlers) == 0 {
		return
	}
	after := h.cursors.start(s.ctx, s.id, box.Head())
	go deliver(s.ctx, box, h.cursors, s.id, s.handlers, after, func(ev plugin.Event, failure string) {
		h.mu.Lock()
		skipped := h.hooks.Skipped
		h.mu.Unlock()
		if skipped != nil {
			skipped(s.id, ev, failure)
		}
	})
}

// dropCursor drops the cursor of an optional plugin switched off.
func (h *Host) dropCursor(id string) { h.cursors.drop(id) }

// Installed answers whether a plugin of the id is installed: compiled into
// the build, switched on or off, or a directory of the plugins folder.
func (h *Host) Installed(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.compiled[id] || h.entries[id] != nil
}
