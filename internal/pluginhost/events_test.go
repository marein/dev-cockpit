package pluginhost

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/statefile"
	"github.com/marein/dev-cockpit/plugin"
)

// cockpit is the plugins of one cockpit process over a state directory:
// the compiled pairs configured, the outbox opened and the host started.
// kill ends it the way a kill -9 does for the cursors, no cursor moves once
// it returned, and the next cockpit over the same directory is the restart.
type cockpit struct {
	*Host
	box   *Outbox
	skips chan skipped
}

type skipped struct {
	id      string
	ev      plugin.Event
	failure string
}

func startCockpit(t *testing.T, stateDir string, clock *outboxClock, pairs ...plugin.Named[plugin.ServePlugin]) *cockpit {
	t.Helper()
	box := openTestOutbox(t, OutboxDir(stateDir), clock)
	serves, err := ConfigureServe(pairs, "", stateDir, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &cockpit{Host: NewHost(HostConfig{StateDir: stateDir, ProjectsDir: t.TempDir(), Compiled: serves, Wiring: pairs, Outbox: box}), box: box, skips: make(chan skipped, 16)}
	c.Scan()
	c.Start(Hooks{Skipped: func(id string, ev plugin.Event, failure string) { c.skips <- skipped{id, ev, failure} }})
	t.Cleanup(c.Close)
	return c
}

func (c *cockpit) kill() { c.Close() }

func (c *cockpit) add(t *testing.T, clock *outboxClock, source, headline string) plugin.Event {
	t.Helper()
	clock.advance(time.Second)
	ev, ok := c.box.Add(plugin.Event{Source: source, Kind: "done", Time: clock.now(), Headline: headline}, []string{source + " " + headline}, false)
	if !ok {
		t.Fatalf("the outbox took no %s", headline)
	}
	return ev
}

// listener is a compiled plugin that hands every event its handler gets to
// heard, and holds each one until the test lets it go where hold is set.
type listener struct {
	sources []string
	heard   chan plugin.Event
	hold    chan struct{}
}

func newListener(hold bool, sources ...string) *listener {
	l := &listener{sources: sources, heard: make(chan plugin.Event, 64)}
	if hold {
		l.hold = make(chan struct{})
	}
	return l
}

func (l *listener) ConfigureServe(s plugin.Serve) error {
	s.AddEventHandler(l.sources, func(ev plugin.Event) {
		l.heard <- ev
		if l.hold != nil {
			<-l.hold
		}
	})
	return nil
}

func (l *listener) next(t *testing.T) plugin.Event {
	t.Helper()
	select {
	case ev := <-l.heard:
		return ev
	case <-time.After(5 * time.Second):
		t.Fatal("the plugin heard nothing")
	}
	return plugin.Event{}
}

func (l *listener) silent(t *testing.T) {
	t.Helper()
	select {
	case ev := <-l.heard:
		t.Fatalf("the plugin heard %s %d", ev.Headline, ev.Seq)
	case <-time.After(150 * time.Millisecond):
	}
}

func cursorOf(t *testing.T, c *cockpit, id string) int64 {
	t.Helper()
	var cursor *cursorState
	if err := statefile.Read(c.cursors.path(id), &cursor); err != nil || cursor == nil {
		t.Fatalf("the cursor of %s is not there: %v", id, err)
	}
	return cursor.Seq
}

func waitCursor(t *testing.T, c *cockpit, id string, want int64) {
	t.Helper()
	var cursor *cursorState
	waitFor(t, fmt.Sprintf("the cursor of %s at %d", id, want), func() bool {
		cursor = nil
		return statefile.Read(c.cursors.path(id), &cursor) == nil && cursor != nil && cursor.Seq == want
	})
}

func named(id string, p plugin.ServePlugin) plugin.Named[plugin.ServePlugin] {
	return plugin.Named[plugin.ServePlugin]{ID: id, Plugin: p}
}

// Must 1: a compiled plugin reads the outbox in order, its sources alone,
// and its cursor moves only once the handler returned. A restart goes on
// from the cursor with what came while no cockpit ran, nothing it handled
// comes again. Over events of other sources the cursor moves too, so a
// quiet plugin does not fall behind the retention.
func TestACompiledPluginReadsTheOutboxFromItsCursor(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	l := newListener(true, plugin.EventCoder, plugin.EventJob)
	c := startCockpit(t, dir, clock, named("tally", l))
	waitCursor(t, c, "tally", 0)
	c.add(t, clock, plugin.EventCoder, "one")
	c.add(t, clock, plugin.EventCompose, "not taken")
	c.add(t, clock, plugin.EventJob, "three")
	if ev := l.next(t); ev.Headline != "one" || ev.Seq != 1 || ev.ID == "" {
		t.Fatalf("the plugin heard %+v first", ev)
	}
	time.Sleep(50 * time.Millisecond)
	if got := cursorOf(t, c, "tally"); got != 0 {
		t.Fatalf("the cursor moved to %d while the handler ran", got)
	}
	l.hold <- struct{}{}
	if ev := l.next(t); ev.Headline != "three" || ev.Seq != 3 {
		t.Fatalf("the plugin heard %+v second", ev)
	}
	waitFor(t, "the cursor behind one", func() bool { return cursorOf(t, c, "tally") >= 1 })
	time.Sleep(50 * time.Millisecond)
	if got := cursorOf(t, c, "tally"); got == 3 {
		t.Fatal("the cursor moved past three while its handler ran")
	}
	l.hold <- struct{}{}
	waitCursor(t, c, "tally", 3)
	c.kill()

	box := openTestOutbox(t, OutboxDir(dir), clock)
	clock.advance(time.Second)
	box.Add(plugin.Event{Source: plugin.EventJob, Time: clock.now(), Headline: "while down"}, []string{"job down"}, false)
	l = &listener{sources: l.sources, heard: l.heard}
	c = startCockpit(t, dir, clock, named("tally", l))
	c.add(t, clock, plugin.EventCoder, "five")
	for _, want := range []string{"while down", "five"} {
		if ev := l.next(t); ev.Headline != want {
			t.Fatalf("after the restart the plugin heard %+v, want %s", ev, want)
		}
	}
	waitCursor(t, c, "tally", 5)
	c.add(t, clock, plugin.EventCompose, "quiet")
	c.add(t, clock, plugin.EventCompose, "quiet again")
	waitCursor(t, c, "tally", 7)
	l.silent(t)
}

// Must 1 and 8: a kill at every point of a delivery loses no event, and only
// what a kill cut short comes again, under the same ID. A plugin new to the
// outbox has its start on disk before it hears anything.
func TestAKillAtAnyPointOfADeliveryLosesNoEvent(t *testing.T) {
	for _, point := range []string{"while the handler runs", "behind the handler", "behind the cursor", "before a new plugin's first event"} {
		t.Run(point, func(t *testing.T) {
			dir, clock := t.TempDir(), newOutboxClock()
			box := openTestOutbox(t, OutboxDir(dir), clock)
			box.Add(plugin.Event{Source: plugin.EventJob, Time: clock.now(), Headline: "before the plugin"}, []string{"job before"}, false)
			var c *cockpit
			var armed atomic.Bool
			armed.Store(point != "before a new plugin's first event")
			cut := map[string]string{"while the handler runs": "first", "behind the handler": "first", "behind the cursor": "second"}[point]
			heard := make(chan plugin.Event, 8)
			p := serveFunc(func(s plugin.Serve) error {
				s.AddEventHandler([]string{plugin.EventJob}, func(ev plugin.Event) {
					heard <- ev
					if ev.Headline != cut || !armed.CompareAndSwap(true, false) {
						return
					}
					if point == "behind the handler" {
						c.kill()
						return
					}
					go c.kill()
					<-s.Context().Done()
				})
				return nil
			})
			c = startCockpit(t, dir, clock, named("tally", p))
			var first plugin.Event
			if point == "before a new plugin's first event" {
				c.kill()
				box := openTestOutbox(t, OutboxDir(dir), clock)
				first, _ = box.Add(plugin.Event{Source: plugin.EventJob, Time: clock.now(), Headline: "first"}, []string{"job first"}, false)
				box.Add(plugin.Event{Source: plugin.EventJob, Time: clock.now(), Headline: "second"}, []string{"job second"}, false)
			} else {
				first = c.add(t, clock, plugin.EventJob, "first")
				c.add(t, clock, plugin.EventJob, "second")
			}
			waitFor(t, "the kill", func() bool { return c.cfg.Compiled[0].ctx.Err() != nil })
			var before []string
			for len(heard) > 0 {
				before = append(before, (<-heard).Headline)
			}
			c = startCockpit(t, dir, clock, named("tally", p))
			want := map[string][]string{
				"while the handler runs":            {"first", "second"},
				"behind the handler":                {"first", "second"},
				"behind the cursor":                 {"second"},
				"before a new plugin's first event": {"first", "second"},
			}[point]
			var after []string
			for range want {
				var ev plugin.Event
				select {
				case ev = <-heard:
				case <-time.After(5 * time.Second):
					t.Fatalf("after the kill the plugin heard only %v, want %v", after, want)
				}
				after = append(after, ev.Headline)
				if ev.Headline == "first" && ev.ID != first.ID {
					t.Fatalf("the event came again under %s, it was %s", ev.ID, first.ID)
				}
			}
			if !slices.Equal(after, want) || slices.Contains(before, "before the plugin") {
				t.Fatalf("before the kill the plugin heard %v, after it %v, want %v", before, after, want)
			}
			select {
			case ev := <-heard:
				t.Fatalf("the plugin heard %s once more", ev.Headline)
			case <-time.After(150 * time.Millisecond):
			}
		})
	}
}

// Must 2: a handler that panics three times on one event skips it, the
// cursor moves on, and the skip is reported with plugin, event and error,
// in the journal and to the hook. One that panics twice gets the event the
// third time. A restart does not try the skipped event again.
func TestAHandlerThatPanicsThreeTimesSkipsTheEvent(t *testing.T) {
	var journal bytes.Buffer
	var journalMu sync.Mutex
	log.SetOutput(lockedWriter{&journal, &journalMu})
	defer log.SetOutput(os.Stderr)
	dir, clock := t.TempDir(), newOutboxClock()
	var mu sync.Mutex
	tries := map[string]int{}
	heard := make(chan string, 8)
	p := serveFunc(func(s plugin.Serve) error {
		s.AddEventHandler([]string{plugin.EventCoder}, func(ev plugin.Event) {
			mu.Lock()
			tries[ev.Headline]++
			n := tries[ev.Headline]
			mu.Unlock()
			if ev.Headline == "doomed" || ev.Headline == "flaky" && n < 3 {
				panic("the handler broke on " + ev.Headline)
			}
			heard <- ev.Headline
		})
		return nil
	})
	c := startCockpit(t, dir, clock, named("brittle", p))
	doomed := c.add(t, clock, plugin.EventCoder, "doomed")
	c.add(t, clock, plugin.EventCoder, "flaky")
	c.add(t, clock, plugin.EventCoder, "fine")
	next := func() string {
		t.Helper()
		select {
		case got := <-heard:
			return got
		case <-time.After(5 * time.Second):
			t.Fatal("the plugin heard nothing")
		}
		return ""
	}
	for _, want := range []string{"flaky", "fine"} {
		if got := next(); got != want {
			t.Fatalf("the plugin heard %s, want %s", got, want)
		}
	}
	select {
	case skip := <-c.skips:
		if skip.id != "brittle" || skip.ev.ID != doomed.ID || skip.failure != "the handler broke on doomed" {
			t.Fatalf("the skip was reported as %+v", skip)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the skip was not reported")
	}
	waitCursor(t, c, "brittle", 3)
	mu.Lock()
	if tries["doomed"] != 3 || tries["flaky"] != 3 || tries["fine"] != 1 {
		t.Fatalf("the handler was tried %v", tries)
	}
	mu.Unlock()
	journalMu.Lock()
	line := fmt.Sprintf("plugin brittle: skipped the event %s after 3 panics of its handler: the handler broke on doomed", doomed.ID)
	if !strings.Contains(journal.String(), line) {
		t.Fatalf("the journal does not say %q:\n%s", line, journal.String())
	}
	journalMu.Unlock()
	c.kill()
	c = startCockpit(t, dir, clock, named("brittle", p))
	c.add(t, clock, plugin.EventCoder, "later")
	if got := next(); got != "later" {
		t.Fatalf("after the restart the plugin heard %s", got)
	}
	select {
	case skip := <-c.skips:
		t.Fatalf("the restart skipped %+v again", skip)
	default:
	}
}

type lockedWriter struct {
	buf *bytes.Buffer
	mu  *sync.Mutex
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

// Must 4: a cursor behind the retention gets one gap event that says how
// many events it missed, then what the outbox still holds. With nothing
// left the gap is all it gets, never silence.
func TestACursorBehindTheRetentionGetsOneGap(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	l := newListener(false, plugin.EventCompose)
	c := startCockpit(t, dir, clock, named("late", l))
	waitCursor(t, c, "late", 0)
	c.kill()
	box := openTestOutbox(t, OutboxDir(dir), clock)
	for n := range 5 {
		clock.advance(time.Second)
		box.Add(plugin.Event{Source: plugin.EventJob, Time: clock.now(), Headline: fmt.Sprint("old ", n)}, nil, false)
	}
	clock.advance(8 * 24 * time.Hour)
	for n := range 2 {
		clock.advance(time.Second)
		box.Add(plugin.Event{Source: plugin.EventCompose, Time: clock.now(), Headline: fmt.Sprint("new ", n)}, nil, false)
	}
	c = startCockpit(t, dir, clock, named("late", l))
	gap := l.next(t)
	if gap.Source != plugin.EventGap || gap.Missed != 5 || gap.Seq != 5 || gap.ID == "" || !strings.Contains(gap.Headline, "Missed 5 events") {
		t.Fatalf("the plugin heard %+v first, want one gap of 5", gap)
	}
	for _, want := range []string{"new 0", "new 1"} {
		if ev := l.next(t); ev.Headline != want {
			t.Fatalf("the plugin heard %+v, want %s", ev, want)
		}
	}
	l.silent(t)

	clock.advance(8 * 24 * time.Hour)
	events, more, err := c.box.Pending(2)
	if err != nil || more || len(events) != 1 || events[0].Source != plugin.EventGap || events[0].Missed != 5 || events[0].Seq != 7 {
		t.Fatalf("a reader at 2 with nothing kept reads %+v, %v, %v", events, more, err)
	}
	if events, _, _ := c.box.Pending(7); len(events) != 0 {
		t.Fatalf("a reader at the head reads %+v", events)
	}
}

// Must 5: a plugin the build dropped loses its cursor at the next start, a
// new one starts at the newest event and hears nothing from before, the
// others go on from their cursors.
func TestAPluginTheBuildDroppedLosesItsCursorAndANewOneStartsAtTheHead(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	kept, dropped := newListener(false, plugin.EventJob), newListener(false, plugin.EventJob)
	c := startCockpit(t, dir, clock, named("kept", kept), named("dropped", dropped))
	c.add(t, clock, plugin.EventJob, "one")
	kept.next(t)
	dropped.next(t)
	waitCursor(t, c, "dropped", 1)
	waitCursor(t, c, "kept", 1)
	c.kill()
	box := openTestOutbox(t, OutboxDir(dir), clock)
	clock.advance(time.Second)
	box.Add(plugin.Event{Source: plugin.EventJob, Time: clock.now(), Headline: "while down"}, nil, false)
	added := newListener(false, plugin.EventJob)
	c = startCockpit(t, dir, clock, named("kept", kept), named("added", added))
	if _, err := os.Stat(c.cursors.path("dropped")); !os.IsNotExist(err) {
		t.Fatalf("the cursor of the dropped plugin is still there: %v", err)
	}
	waitCursor(t, c, "added", 2)
	c.add(t, clock, plugin.EventJob, "three")
	if ev := kept.next(t); ev.Headline != "while down" {
		t.Fatalf("the kept plugin heard %+v", ev)
	}
	for _, l := range []*listener{kept, added} {
		if ev := l.next(t); ev.Headline != "three" {
			t.Fatalf("a plugin heard %+v, want three", ev)
		}
	}
	added.silent(t)
}

// Must 6: a plugin whose handler never returns and a stream nobody reads
// hold up neither the cockpit's writes nor another plugin, and the cockpit
// still stops.
func TestASlowOrDeadPluginBlocksNobody(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	dead, live := newListener(true, plugin.EventJob), newListener(false, plugin.EventJob)
	defer close(dead.hold)
	c := startCockpit(t, dir, clock, named("dead", dead), named("live", live))
	stream := serveStream(t, c.Host, plugin.EventJob)
	res := stream.get(t, nil)
	defer res.Body.Close()
	began := time.Now()
	const events = 300
	for n := range events {
		c.add(t, clock, plugin.EventJob, fmt.Sprint("event ", n))
	}
	if took := time.Since(began); took > 3*time.Second {
		t.Fatalf("%d writes took %s", events, took)
	}
	for n := range events {
		if ev := live.next(t); ev.Headline != fmt.Sprint("event ", n) {
			t.Fatalf("the live plugin heard %+v at %d", ev, n)
		}
	}
	stopped := make(chan struct{})
	go func() { c.kill(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the cockpit does not stop while a handler hangs")
	}
}

// eventStream serves one external plugin's callback socket over the outbox
// of host, the plugin subscribed to sources.
type eventStream struct {
	server *httptest.Server
	sup    *supervisor
}

func serveStream(t *testing.T, host *Host, sources ...string) *eventStream {
	t.Helper()
	sup := &supervisor{host: host, id: "demo", token: "secret", sources: map[string]bool{}}
	for _, source := range sources {
		sup.sources[source] = true
	}
	server := httptest.NewServer(sup.callbackHandler(t.TempDir()))
	t.Cleanup(server.Close)
	return &eventStream{server: server, sup: sup}
}

func (s *eventStream) get(t *testing.T, header map[string]string, query ...string) *http.Response {
	t.Helper()
	path := s.server.URL + "/v1/events"
	if len(query) > 0 {
		path += "?" + strings.Join(query, "&")
	}
	req, _ := http.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer secret")
	for key, value := range header {
		req.Header.Set(key, value)
	}
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// frame is one server sent event as it stands on the stream, an id line
// without data among them.
type frame struct{ id, data string }

func readFrame(t *testing.T, r *bufio.Reader) frame {
	t.Helper()
	var f frame
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("the stream ended: %v", err)
		}
		switch line = strings.TrimSuffix(line, "\n"); {
		case strings.HasPrefix(line, "id: "):
			f.id = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "data: "):
			f.data = strings.TrimPrefix(line, "data: ")
		case line == "" && f != frame{}:
			return f
		}
	}
}

// message is one server sent event as a plugin reads it.
type message struct {
	id string
	ev plugin.Event
}

// readMessages reads the next n events, a frame without data only moves
// the id a plugin keeps.
func readMessages(t *testing.T, r *bufio.Reader, n int) []message {
	t.Helper()
	var messages []message
	for len(messages) < n {
		f := readFrame(t, r)
		if f.data == "" {
			continue
		}
		m := message{id: f.id}
		if err := json.Unmarshal([]byte(f.data), &m.ev); err != nil {
			t.Fatal(err)
		}
		messages = append(messages, m)
	}
	return messages
}

func headlines(messages []message) []string {
	var lines []string
	for _, m := range messages {
		if m.id != strconv.FormatInt(m.ev.Seq, 10) {
			lines = append(lines, "id "+m.id+" for "+strconv.FormatInt(m.ev.Seq, 10))
		}
		lines = append(lines, m.ev.Headline)
	}
	return lines
}

// Must 3: every message of an external plugin's stream carries the Seq as
// its id. A stream without a position begins at the newest event, one with
// a Last-Event-ID or ?after= right after it, the header before the query,
// and a stream that nobody reads for a while reads behind and loses
// nothing. A position that is no Seq is refused.
func TestAnExternalStreamResumesAfterItsLastEventID(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	c := startCockpit(t, dir, clock)
	c.add(t, clock, plugin.EventCoder, "before")
	stream := serveStream(t, c.Host, plugin.EventCoder)
	res := stream.get(t, nil)
	c.add(t, clock, plugin.EventCompose, "not taken")
	c.add(t, clock, plugin.EventCoder, "three")
	if got := headlines(readMessages(t, bufio.NewReader(res.Body), 1)); !slices.Equal(got, []string{"three"}) {
		t.Fatalf("a stream without a position read %v", got)
	}
	res.Body.Close()
	c.add(t, clock, plugin.EventCoder, "four")
	for _, resume := range []struct {
		header map[string]string
		query  []string
	}{
		{header: map[string]string{"Last-Event-ID": "1"}},
		{query: []string{"after=1"}},
		{header: map[string]string{"Last-Event-ID": "1"}, query: []string{"after=3"}},
	} {
		res := stream.get(t, resume.header, resume.query...)
		got := headlines(readMessages(t, bufio.NewReader(res.Body), 2))
		res.Body.Close()
		if !slices.Equal(got, []string{"three", "four"}) {
			t.Fatalf("a stream resumed with %v %v read %v", resume.header, resume.query, got)
		}
	}
	for _, bad := range []struct {
		header map[string]string
		query  []string
	}{
		{header: map[string]string{"Last-Event-ID": "four"}},
		{query: []string{"after=-1"}},
		{query: []string{"after=1", "after=2"}},
	} {
		res := stream.get(t, bad.header, bad.query...)
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("a stream resumed with %v %v answered %d", bad.header, bad.query, res.StatusCode)
		}
	}

	res = stream.get(t, map[string]string{"Last-Event-ID": "4"})
	defer res.Body.Close()
	const behind = 500
	for n := range behind {
		c.add(t, clock, plugin.EventCoder, fmt.Sprint("burst ", n))
	}
	got := readMessages(t, bufio.NewReader(res.Body), behind)
	for n, m := range got {
		if m.ev.Headline != fmt.Sprint("burst ", n) || m.id != strconv.Itoa(5+n) {
			t.Fatalf("a stream that read behind read %s under %s at %d", m.ev.Headline, m.id, n)
		}
	}
}

// Must 4: an external stream whose Last-Event-ID lies behind the retention
// gets one gap under the id of the last event it missed.
func TestAStreamBehindTheRetentionGetsOneGap(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	c := startCockpit(t, dir, clock)
	for n := range 4 {
		c.add(t, clock, plugin.EventCoder, fmt.Sprint("old ", n))
	}
	clock.advance(8 * 24 * time.Hour)
	c.add(t, clock, plugin.EventCoder, "new")
	res := serveStream(t, c.Host, plugin.EventCoder).get(t, map[string]string{"Last-Event-ID": "1"})
	defer res.Body.Close()
	got := readMessages(t, bufio.NewReader(res.Body), 2)
	if gap := got[0]; gap.id != "4" || gap.ev.Source != plugin.EventGap || gap.ev.Missed != 3 || got[1].id != "5" || got[1].ev.Headline != "new" {
		t.Fatalf("a stream behind the retention read %+v", got)
	}
}

// Must 3 and 4: at the head a stream tells its plugin with an id line
// without data where it read up to, past the events of sources the plugin
// does not take, and a stream without a position begins with one. A plugin
// of a rare source that keeps the last id resumes after the outbox let the
// other events go and gets no gap, it missed none of its own.
func TestAStreamOfARareSourceResumesWithoutAFalseGap(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	c := startCockpit(t, dir, clock)
	c.add(t, clock, plugin.EventForge, "one")
	stream := serveStream(t, c.Host, plugin.EventForge)
	res := stream.get(t, nil)
	reader := bufio.NewReader(res.Body)
	if got := readFrame(t, reader); got != (frame{id: "1"}) {
		t.Fatalf("a stream without a position began with %+v", got)
	}
	for n := range 3 {
		c.add(t, clock, plugin.EventCoder, fmt.Sprint("not taken ", n))
	}
	last := "1"
	for last != "4" {
		f := readFrame(t, reader)
		if f.data != "" {
			t.Fatalf("a stream of the forge sent %s", f.data)
		}
		last = f.id
	}
	res.Body.Close()
	clock.advance(8 * 24 * time.Hour)
	c.add(t, clock, plugin.EventCoder, "not taken either")
	c.add(t, clock, plugin.EventForge, "two")
	res = stream.get(t, map[string]string{"Last-Event-ID": last})
	defer res.Body.Close()
	if got := readMessages(t, bufio.NewReader(res.Body), 1)[0]; got.id != "6" || got.ev.Source != plugin.EventForge || got.ev.Headline != "two" {
		t.Fatalf("a stream of the forge resumed after %s read %+v under %s", last, got.ev, got.id)
	}
}

// Must 5a: the outbox is not part of a backup, so it may start over below
// a compiled plugin's cursor, lost or replaced while the cursor beside it
// stayed. The plugin gets one gap at the new head and goes on from there,
// never silence and never a resume in the new outbox's middle. The next
// start hears no gap again.
func TestACursorPastAnOutboxThatStartedOverGetsOneGap(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	l := newListener(false, plugin.EventJob)
	c := startCockpit(t, dir, clock, named("tally", l))
	for n := range 3 {
		c.add(t, clock, plugin.EventJob, fmt.Sprint("old ", n))
		l.next(t)
	}
	waitCursor(t, c, "tally", 3)
	c.kill()
	if err := os.RemoveAll(OutboxDir(dir)); err != nil {
		t.Fatal(err)
	}
	box := openTestOutbox(t, OutboxDir(dir), clock)
	box.Add(plugin.Event{Source: plugin.EventJob, Time: clock.now(), Headline: "in the new outbox"}, nil, false)
	c = startCockpit(t, dir, clock, named("tally", l))
	gap := l.next(t)
	if gap.Source != plugin.EventGap || gap.Kind != "started-over" || gap.Seq != 1 || gap.Missed != 1 || gap.ID == "" {
		t.Fatalf("the plugin heard %+v first, want one gap at the new head", gap)
	}
	waitCursor(t, c, "tally", 1)
	c.add(t, clock, plugin.EventJob, "next")
	if ev := l.next(t); ev.Headline != "next" || ev.Seq != 2 {
		t.Fatalf("the plugin heard %+v after the gap", ev)
	}
	waitCursor(t, c, "tally", 2)
	c.kill()
	c = startCockpit(t, dir, clock, named("tally", l))
	l.silent(t)
}

// Must 5a: an external stream whose Last-Event-ID or ?after= lies past the
// head of an outbox that started over gets one gap under the id of the new
// head and goes on from there.
func TestAStreamPastAnOutboxThatStartedOverGetsOneGap(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	c := startCockpit(t, dir, clock)
	c.add(t, clock, plugin.EventCoder, "one")
	c.add(t, clock, plugin.EventCoder, "two")
	stream := serveStream(t, c.Host, plugin.EventCoder)
	for n, resume := range []struct {
		header map[string]string
		query  []string
	}{
		{header: map[string]string{"Last-Event-ID": "10"}},
		{query: []string{"after=10"}},
	} {
		head := c.box.Head()
		res := stream.get(t, resume.header, resume.query...)
		reader := bufio.NewReader(res.Body)
		gap := readMessages(t, reader, 1)[0]
		if gap.id != strconv.FormatInt(head, 10) || gap.ev.Source != plugin.EventGap || gap.ev.Kind != "started-over" || gap.ev.Missed != head {
			t.Fatalf("a stream resumed with %v %v past the head read %+v", resume.header, resume.query, gap)
		}
		next := c.add(t, clock, plugin.EventCoder, fmt.Sprint("after the gap ", n))
		if got := readMessages(t, reader, 1)[0]; got.id != strconv.FormatInt(next.Seq, 10) || got.ev.Headline != next.Headline {
			t.Fatalf("after the gap the stream read %+v", got)
		}
		res.Body.Close()
	}
}

// An external plugin streams the events of its manifest's sources on its
// callback socket, from its own process.
func TestAnExternalPluginStreamsItsEvents(t *testing.T) {
	h := newTestHost(t)
	writePlugin(t, h.Dir(), "demo", "ok", func(m map[string]any) { m["events"] = []string{plugin.EventCoder} })
	h.start()
	waitState(t, h, "demo", StateRunning)
	set := NewSet(nil, h.Host)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- proxied(t, set.Lookup("demo"), httptest.NewRequest(http.MethodGet, "/plugins/demo/listen", nil))
	}()
	for {
		h.box.Add(plugin.Event{Source: plugin.EventCompose, Headline: "not subscribed"}, nil, false)
		ev, _ := h.box.Add(plugin.Event{Source: plugin.EventCoder, Kind: "asks", Headline: "Coder asks a question: fix"}, nil, false)
		select {
		case rec := <-done:
			body := rec.Body.String()
			if rec.Code != http.StatusOK || !strings.Contains(body, `"headline":"Coder asks a question: fix"`) || !strings.HasPrefix(body, "id: ") || strings.Contains(body, "not subscribed") {
				t.Fatalf("the stream answered %d %s, the last event was %d", rec.Code, body, ev.Seq)
			}
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Must 4 of the outbox: the forge is a source a plugin subscribes to, a
// compiled one and an external one alike, a schedule's tick is none. What
// the outbox adds reaches the handlers with its ID and its Seq, and an
// external stream carries both.
func TestTheForgeIsAPluginSource(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	l := newListener(false, plugin.EventForge)
	c := startCockpit(t, dir, clock, named("ci", l))
	res := serveStream(t, c.Host, plugin.EventForge).get(t, nil)
	defer res.Body.Close()
	c.box.Add(plugin.Event{Source: plugin.EventCoder, Kind: "ended", Time: clock.now(), Headline: "not subscribed"}, nil, false)
	c.box.Add(plugin.Event{Source: plugin.EventForge, Kind: "forge-pipeline-failed", Time: clock.now(), Headline: "Pipeline failed: main in shop", Project: "shop", Branch: "main"}, []string{"pipeline forge-pipeline-failed #7 github.com/team/shop shop"}, false)
	if ev := l.next(t); ev.Seq != 2 || ev.ID == "" || ev.Branch != "main" || ev.Project != "shop" {
		t.Fatalf("the handler saw %+v", ev)
	}
	if got := readMessages(t, bufio.NewReader(res.Body), 1)[0]; got.id != "2" || got.ev.ID == "" || got.ev.Seq != 2 || got.ev.Branch != "main" {
		t.Fatalf("the stream carried %+v", got)
	}
	forge := strings.Replace(goodManifest, `"dir": "memory"}`, `"dir": "memory"}, "events": ["forge"]`, 1)
	if _, err := ParseManifest(strings.NewReader(forge)); err != nil {
		t.Fatalf("a manifest on the forge is refused: %v", err)
	}
	for _, source := range []string{"cron", plugin.EventGap} {
		odd := strings.Replace(goodManifest, `"dir": "memory"}`, `"dir": "memory"}, "events": ["`+source+`"]`, 1)
		if _, err := ParseManifest(strings.NewReader(odd)); err == nil {
			t.Fatalf("a manifest on %s is taken", source)
		}
	}
	defer func() {
		if recover() == nil {
			t.Fatal("an unknown source was taken")
		}
	}()
	configured(t, named("odd", serveFunc(func(s plugin.Serve) error {
		s.AddEventHandler([]string{"weather"}, func(plugin.Event) {})
		return nil
	})))
}

// The bell keeps the entries of a plugin while it is installed: compiled
// into the build, on or off, or in the plugins folder.
func TestAPluginIsInstalledWhileTheBuildOrTheFolderHoldsIt(t *testing.T) {
	oh := newOptionalHost(t, t.TempDir(), &lampPlugin{})
	writePlugin(t, oh.Dir(), "demo", "ok", nil)
	oh.start()
	for id, want := range map[string]bool{"lamp": true, "fixed": true, "demo": true, "gone": false} {
		if got := oh.Installed(id); got != want {
			t.Fatalf("%s is installed: %v, want %v", id, got, want)
		}
	}
}
