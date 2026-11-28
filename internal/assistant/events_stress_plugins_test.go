package assistant

import (
	"fmt"
	"math/rand"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/pluginhost"
	"github.com/marein/dev-cockpit/plugin"
)

// The plugins of the stress test read the outbox of every world the way
// runServe wires them: a host with compiled plugins, one that does its work
// at once, one that is slow, one whose handler panics, now and then three
// times on one event, and an optional one the rounds switch on and off,
// beside a follower that reads like an external plugin's stream, resumes
// after the last id the stream sent and drops its stream at random.
// What a plugin heard lies outside the state directory, a plugin's own
// account survives a kill of the cockpit. A kill in a plugin's handler comes
// right before it does its work or right behind it.

var stressPlugSources = []string{plugin.EventJob, plugin.EventCoder, plugin.EventCompose, plugin.EventForge}

// stressPlugBook is what one plugin heard while the outbox of its epoch
// stood. It hears nothing at or before low and everything of its sources
// after high, the Seqs between are where its start lies. heard is in the
// order it heard them, seen what it heard by ID and skipped what its handler
// skipped. again counts by world what it heard a second time, last is the
// follower's Last-Event-ID. An optional plugin's book belongs to one switch
// on, session, and on and pending say whether it is on and whether a switch
// of it is still on its way.
type stressPlugBook struct {
	sources   map[string]bool
	low, high int64
	heard     []plugin.Event
	seen      map[string]bool
	skipped   map[string]bool
	again     map[int]int
	last      int64
	session   int
	on        bool
	pending   bool
}

func (b *stressPlugBook) reset(at int64) {
	b.low, b.high, b.last = at, at, at
	b.heard, b.seen, b.skipped, b.again = nil, map[string]bool{}, map[string]bool{}, map[int]int{}
}

// stressPlugs are the books of every plugin and what the run did to them:
// kills in a handler before and behind its work, events heard a second
// time, skips, reconnects of the follower and switches.
type stressPlugs struct {
	mu                                               sync.Mutex
	books                                            map[string]*stressPlugBook
	cuts, behind, again, skips, reconnects, switches int
	heard                                            int
}

func newStressPlugs() *stressPlugs {
	p := &stressPlugs{books: map[string]*stressPlugBook{}}
	for id, sources := range map[string][]string{
		"steady": stressPlugSources, "slow": stressPlugSources, "crashy": stressPlugSources,
		"switch":   {plugin.EventJob, plugin.EventCoder},
		"follower": {plugin.EventCoder, plugin.EventCompose, plugin.EventForge},
	} {
		b := &stressPlugBook{sources: map[string]bool{}}
		for _, source := range sources {
			b.sources[source] = true
		}
		b.reset(0)
		p.books[id] = b
	}
	return p
}

// newOutbox is a new outbox under every plugin, the update from the
// release before: each starts at its head, and the switch is off.
func (p *stressPlugs) newOutbox() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, b := range p.books {
		b.reset(0)
	}
	b := p.books["switch"]
	b.session++
	b.on, b.pending = false, false
}

type stressServe func(plugin.Serve) error

func (f stressServe) ConfigureServe(s plugin.Serve) error { return f(s) }

// stressDoomed says whether the handler of crashy panics on an event every
// time, and stressFlaky how often it panics before it gets through.
func stressDoomed(ev plugin.Event) bool { return ev.ID != "" && ev.ID[len(ev.ID)-1] == '0' }

func stressFlaky(ev plugin.Event) int {
	if ev.ID == "" {
		return 0
	}
	n, _ := strconv.ParseInt(ev.ID[:1], 16, 64)
	return int(n % 3)
}

// plugBoot starts the plugins of a world over its outbox, before any event
// can come, and settles a switch a kill cut short: whether the switch is on
// is what the disk says, and one that came on without its start written
// starts at the head of this start.
func (s *stress) plugBoot(w *stressWorld) {
	tries := map[string]int{}
	handler := func(id string, session int) func(plugin.Event) {
		return func(ev plugin.Event) {
			if w.dead.Load() {
				// A killed cockpit moves no cursor: the handler of a dead
				// world returns once its state moved away.
				<-w.gone
				return
			}
			switch id {
			case "slow":
				time.Sleep(time.Duration(ev.Seq%3) * 200 * time.Microsecond)
			case "crashy":
				tries[ev.ID]++
				if stressDoomed(ev) || tries[ev.ID] <= stressFlaky(ev) {
					panic("crashy broke on " + ev.ID)
				}
			}
			fuse := w.plugFuse.Load() > 0 && w.plugFuse.Add(-1) == 0
			behind := fuse && w.plugBehind.Load()
			if fuse && !behind {
				s.plugs.mu.Lock()
				s.plugs.cuts++
				s.plugs.mu.Unlock()
				s.kill(w)
				return
			}
			s.plugHeard(w, id, session, ev)
			if behind {
				s.plugs.mu.Lock()
				s.plugs.behind++
				s.plugs.mu.Unlock()
				s.kill(w)
			}
		}
	}
	compiled := func(id string) stressServe {
		return func(sv plugin.Serve) error {
			s.plugs.mu.Lock()
			b := s.plugs.books[id]
			sources := slices.DeleteFunc(slices.Clone(stressPlugSources), func(source string) bool { return !b.sources[source] })
			session := b.session
			s.plugs.mu.Unlock()
			sv.AddEventHandler(sources, handler(id, session))
			return nil
		}
	}
	pairs := []plugin.Named[plugin.ServePlugin]{
		{ID: "steady", Plugin: compiled("steady")},
		{ID: "slow", Plugin: compiled("slow")},
		{ID: "crashy", Plugin: compiled("crashy")},
		{ID: "switch", Plugin: compiled("switch"), Optional: true},
	}
	projects := filepath.Join(w.dir, "projects")
	serves, err := pluginhost.ConfigureServe(pairs, projects, w.dir, nil, nil, nil)
	if err != nil {
		s.t.Fatalf("configure the plugins: %v", err)
	}
	host := pluginhost.NewHost(pluginhost.HostConfig{StateDir: w.dir, ProjectsDir: projects, Compiled: serves, Wiring: pairs, Outbox: w.outbox})
	host.Scan()
	host.Start(pluginhost.Hooks{Skipped: func(id string, ev plugin.Event, _ string) { s.plugSkipped(id, ev) }})
	w.plugins.Store(host)
	st, _ := host.Status("switch")
	s.plugs.mu.Lock()
	b := s.plugs.books["switch"]
	running := st.State == pluginhost.StateRunning
	if b.pending && running && b.high < 0 {
		b.high = w.outbox.Head()
	}
	b.on, b.pending = running, false
	s.plugs.mu.Unlock()
	go s.follow(w, rand.New(rand.NewSource(s.rng.Int63())))
}

// plugHeard books one event a plugin heard.
func (s *stress) plugHeard(w *stressWorld, id string, session int, ev plugin.Event) {
	p := s.plugs
	p.mu.Lock()
	defer p.mu.Unlock()
	b := p.books[id]
	if id == "switch" && (session != b.session || !b.on) {
		return
	}
	p.heard++
	b.heard = append(b.heard, ev)
	if b.seen[ev.ID] {
		p.again++
		b.again[w.gen]++
	}
	b.seen[ev.ID] = true
	if ev.Source == plugin.EventGap {
		s.failLocked("plugin %s heard a gap of %d before %d, the outbox let nothing go", id, ev.Missed, ev.Seq)
	}
	if ev.Seq <= b.low {
		s.failLocked("plugin %s heard %s at %d, at or before its start after %d", id, ev.ID, ev.Seq, b.low)
	}
	limit := 1
	if id == "follower" {
		limit = 0
	}
	if b.again[w.gen] > limit {
		s.failLocked("plugin %s heard %d events again in world %d, a kill leaves at most %d in flight", id, b.again[w.gen], w.gen, limit)
	}
}

// failLocked is fail for a caller that holds the plugins' lock.
func (s *stress) failLocked(format string, args ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail(format, args...)
}

func (s *stress) plugSkipped(id string, ev plugin.Event) {
	p := s.plugs
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.books[id].skipped[ev.ID] {
		p.skips++
	}
	p.books[id].skipped[ev.ID] = true
	if id != "crashy" || !stressDoomed(ev) {
		s.failLocked("plugin %s skipped %s, whose handler got through within three tries", id, ev.ID)
	}
}

// follow reads the outbox of a world like an external plugin's stream:
// right after the last id the stream sent, an event of its sources or at
// the head the Seq it read up to, one stream after another, each of a few
// events, now and then slow, until the world dies.
func (s *stress) follow(w *stressWorld, rng *rand.Rand) {
	p := s.plugs
	for !w.dead.Load() {
		p.mu.Lock()
		b := p.books["follower"]
		after := b.last
		p.mu.Unlock()
		slow, left := rng.Intn(4) == 0, 1+rng.Intn(40)
		for left > 0 {
			wake := w.outbox.Wait()
			events, more, err := w.outbox.Pending(after)
			if err != nil || w.dead.Load() {
				break
			}
			for _, ev := range events {
				if slow {
					time.Sleep(100 * time.Microsecond)
				}
				if !b.sources[ev.Source] && ev.Source != plugin.EventGap {
					after = ev.Seq
					continue
				}
				p.mu.Lock()
				if w.dead.Load() {
					p.mu.Unlock()
					return
				}
				b.last = ev.Seq
				p.mu.Unlock()
				s.plugHeard(w, "follower", 0, ev)
				after = ev.Seq
				left--
			}
			if more {
				continue
			}
			p.mu.Lock()
			if w.dead.Load() {
				p.mu.Unlock()
				return
			}
			b.last = after
			p.mu.Unlock()
			select {
			case <-wake:
			case <-w.gone:
				return
			}
		}
		p.mu.Lock()
		p.reconnects++
		p.mu.Unlock()
	}
}

// plugSwitch switches the optional plugin of a world. A switch on starts a
// book of its own at the head, a switch off ends it once it went through;
// one a kill cut short is settled by the next start.
func (s *stress) plugSwitch(w *stressWorld, on bool) {
	host := w.plugins.Load()
	p := s.plugs
	p.mu.Lock()
	b := p.books["switch"]
	b.pending = true
	if on {
		b.session++
		b.reset(w.outbox.Head())
		b.high, b.on = -1, true
	}
	p.mu.Unlock()
	err := host.SetEnabled("switch", on)
	p.mu.Lock()
	defer p.mu.Unlock()
	if w.dead.Load() {
		return
	}
	if err != nil {
		s.failLocked("switching the plugin to %v: %v", on, err)
	}
	if on {
		b.high = w.outbox.Head()
	}
	b.on, b.pending = on, false
	p.switches++
}

// plugCheck holds what every plugin heard against the books of the outbox at
// a quiet moment of a world, once each caught up with what the outbox held
// when the check began: every event of its sources after its start at least
// once and in order, none from before its start, none a second time but
// where a kill cut it short, and the handler that panics skipped exactly the
// events it panics on every time.
func (s *stress) plugCheck(w *stressWorld) {
	if s.failed() {
		return
	}
	s.boxMu.Lock()
	box := slices.Clone(s.box)
	s.boxMu.Unlock()
	p := s.plugs
	missing := func() (string, int) {
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, id := range []string{"steady", "slow", "crashy", "switch", "follower"} {
			b := p.books[id]
			if id == "switch" && (!b.on || b.pending) {
				continue
			}
			n := 0
			for _, e := range box {
				if e.seq > b.high && b.sources[e.source] && !b.seen[e.id] && !b.skipped[e.id] {
					n++
				}
			}
			if n > 0 {
				return id, n
			}
		}
		return "", 0
	}
	deadline := time.Now().Add(60 * time.Second)
	for id, n := missing(); n > 0; id, n = missing() {
		if w.dead.Load() {
			return
		}
		if time.Now().After(deadline) {
			s.mu.Lock()
			s.fail("plugin %s never heard %d events the outbox holds", id, n)
			s.mu.Unlock()
			return
		}
		time.Sleep(time.Millisecond)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	seqs := map[string]int64{}
	for _, e := range box {
		seqs[e.id] = e.seq
	}
	for id, b := range p.books {
		if id == "switch" && (!b.on || b.pending) {
			continue
		}
		last, order := int64(-1), map[string]bool{}
		for _, ev := range b.heard {
			if order[ev.ID] {
				continue
			}
			order[ev.ID] = true
			if want, ok := seqs[ev.ID]; !ok || want != ev.Seq {
				s.failLocked("plugin %s heard %s at %d, the outbox holds it at %d", id, ev.ID, ev.Seq, want)
			}
			if ev.Seq <= last {
				s.failLocked("plugin %s heard %d after %d", id, ev.Seq, last)
			}
			last = ev.Seq
		}
		for _, e := range box {
			doomed := stressDoomed(plugin.Event{ID: e.id})
			switch {
			case id == "crashy" && doomed && b.seen[e.id]:
				s.failLocked("plugin crashy got through %s, on which it panics every time", e.id)
			case id == "crashy" && doomed && e.seq > b.high && b.sources[e.source] && !b.skipped[e.id]:
				s.failLocked("plugin crashy never skipped %s, on which it panics every time", e.id)
			}
		}
	}
}

func (p *stressPlugs) summary() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return fmt.Sprintf("%d events heard by the plugins, %d kills in a handler before its work and %d behind it, %d events heard again, %d skipped, %d streams resumed, %d switches", p.heard, p.cuts, p.behind, p.again, p.skips, p.reconnects, p.switches)
}

func (p *stressPlugs) stressed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.heard > 0 && p.cuts > 0 && p.behind > 0 && p.again > 0 && p.skips > 0 && p.reconnects > 0 && p.switches > 0
}
