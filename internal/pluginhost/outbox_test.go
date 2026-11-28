package pluginhost

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/statefile"
	"github.com/marein/dev-cockpit/plugin"
)

type outboxClock struct {
	mu sync.Mutex
	at time.Time
}

func newOutboxClock() *outboxClock {
	return &outboxClock{at: time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)}
}

func (c *outboxClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *outboxClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

func openTestOutbox(t *testing.T, dir string, clock *outboxClock) *Outbox {
	t.Helper()
	o, err := OpenOutbox(dir, clock.now)
	if err != nil {
		t.Fatalf("open the outbox: %v", err)
	}
	return o
}

func coderEvent(clock *outboxClock, headline string) plugin.Event {
	return plugin.Event{Source: plugin.EventCoder, Kind: "ended", Target: "term-1", Time: clock.now(), Headline: headline}
}

// mustEvents reads every event after after the way a plugin reads them,
// without the gaps.
func mustEvents(t *testing.T, o *Outbox, after int64) []plugin.Event {
	t.Helper()
	var events []plugin.Event
	for {
		pending, more, err := o.Pending(after)
		if err != nil {
			t.Fatalf("read the outbox: %v", err)
		}
		for _, ev := range pending {
			if after = ev.Seq; ev.Source != plugin.EventGap {
				events = append(events, ev)
			}
		}
		if !more {
			return events
		}
	}
}

func seqsOf(events []plugin.Event) []int64 {
	var seqs []int64
	for _, ev := range events {
		seqs = append(seqs, ev.Seq)
	}
	return seqs
}

func segmentNames(t *testing.T, dir string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "*"+outboxSuffix))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range matches {
		names = append(names, filepath.Base(m))
	}
	return names
}

func segmentName(first int64) string { return fmt.Sprintf("%020d%s", first, outboxSuffix) }

// Must 1 and 3: every event lands once, under the Seq one more than the one
// before and an ID its first name derives, the same after a restart; one
// without a name gets an id of its own.
func TestTheOutboxAddsAnEventOnce(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	o := openTestOutbox(t, dir, clock)
	var seen []plugin.Event
	add := func(headline string, names ...string) (plugin.Event, bool) {
		clock.advance(time.Second)
		ev, ok := o.Add(coderEvent(clock, headline), names, false)
		if ok {
			seen = append(seen, ev)
		}
		return ev, ok
	}
	first, ok := add("a", "coder claude/1")
	if !ok || first.Seq != 1 || first.ID != statefile.DerivedID(nil, "coder claude/1") {
		t.Fatalf("the first event came out as %+v, %v", first, ok)
	}
	add("b", "coder claude/2")
	if _, ok := add("a again", "coder claude/1"); ok {
		t.Fatal("an event handed again was added twice")
	}
	bell1, _ := add("bell")
	bell2, _ := add("bell")
	add("moved", "job new 1", "job old 1")
	if _, ok := add("moved, under its old key", "job old 1"); ok {
		t.Fatal("an end under the key its terminal had was added twice")
	}
	if bell1.ID == "" || bell1.ID == bell2.ID {
		t.Fatalf("two bells came out under %q and %q", bell1.ID, bell2.ID)
	}
	if got := seqsOf(seen); !slices.Equal(got, []int64{1, 2, 3, 4, 5}) {
		t.Fatalf("the plugins were handed %v", got)
	}

	o = openTestOutbox(t, dir, clock)
	again := mustEvents(t, o, 0)
	if len(again) != 5 || again[0].ID != first.ID || again[0].Headline != "a" || again[3].ID != bell2.ID || again[4].Headline != "moved" {
		t.Fatalf("a restart read %+v", again)
	}
	if _, ok := add("b once more", "coder claude/2"); ok {
		t.Fatal("a restart forgot what the outbox holds")
	}
	if next, ok := add("c", "coder claude/3"); !ok || next.Seq != 6 {
		t.Fatalf("a restart went on at %d, %v", next.Seq, ok)
	}
	if got := seqsOf(mustEvents(t, o, 4)); !slices.Equal(got, []int64{5, 6}) {
		t.Fatalf("the events after 4 are %v", got)
	}
}

// Must 2: a write appends one line to the newest segment and changes no
// byte before it, a segment is full at a thousand events or a day.
func TestTheOutboxOnlyAppends(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	o := openTestOutbox(t, dir, clock)
	for n := range outboxSegmentEvents {
		o.Add(coderEvent(clock, fmt.Sprintf("event %d", n)), nil, false)
	}
	full, err := os.ReadFile(filepath.Join(dir, segmentName(1)))
	if err != nil {
		t.Fatal(err)
	}
	read := func(first int64) []byte {
		data, err := os.ReadFile(filepath.Join(dir, segmentName(first)))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var before []byte
	for n := range 3 {
		o.Add(coderEvent(clock, fmt.Sprintf("next %d", n)), nil, false)
		after := read(outboxSegmentEvents + 1)
		if !bytes.HasPrefix(after, before) || bytes.Count(after, []byte("\n")) != n+1 {
			t.Fatalf("a write changed what the segment held:\n%s\nthen\n%s", before, after)
		}
		before = after
		if !bytes.Equal(read(1), full) {
			t.Fatal("a write touched the full segment")
		}
	}
	clock.advance(outboxSegmentAge)
	o.Add(coderEvent(clock, "a day later"), nil, false)
	if got, want := segmentNames(t, dir), []string{segmentName(1), segmentName(outboxSegmentEvents + 1), segmentName(outboxSegmentEvents + 4)}; !slices.Equal(got, want) {
		t.Fatalf("the segments are %v, want %v", got, want)
	}
}

// Must 1, a kill in the middle of a write: the half line is cut off at the
// next start and the next event lands whole behind the last one.
func TestTheOutboxCutsTheLineAKillLeftHalfWritten(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	o := openTestOutbox(t, dir, clock)
	for n := range 3 {
		o.Add(coderEvent(clock, fmt.Sprintf("event %d", n)), []string{fmt.Sprintf("coder %d", n)}, false)
	}
	path := filepath.Join(dir, segmentName(1))
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"event":{"source":"coder","kind":"ended","headline":"cut sh`)
	f.Close()

	o = openTestOutbox(t, dir, clock)
	if got := seqsOf(mustEvents(t, o, 0)); !slices.Equal(got, []int64{1, 2, 3}) {
		t.Fatalf("after the kill the outbox reads %v", got)
	}
	if ev, ok := o.Add(coderEvent(clock, "after the kill"), []string{"coder 3"}, false); !ok || ev.Seq != 4 {
		t.Fatalf("the next event came out as %d, %v", ev.Seq, ok)
	}
	o = openTestOutbox(t, dir, clock)
	events := mustEvents(t, o, 0)
	data, _ := os.ReadFile(path)
	if got := seqsOf(events); !slices.Equal(got, []int64{1, 2, 3, 4}) || events[3].Headline != "after the kill" || bytes.Count(data, []byte("\n")) != 4 || !bytes.HasSuffix(data, []byte("\n")) {
		t.Fatalf("the segment reads %v:\n%s", got, data)
	}
}

// Must 2: an event goes once it is no longer among the newest ten thousand,
// its segment with its last one. The floor rises to the newest of what went,
// so an end out of a store that the outbox let go is not added again.
func TestTheOutboxKeepsTheNewestTenThousandEvents(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	o := openTestOutbox(t, dir, clock)
	const added = outboxEvents + outboxSegmentEvents + 500
	var newestGone time.Time
	for n := range added {
		clock.advance(time.Millisecond)
		o.Add(coderEvent(clock, fmt.Sprintf("event %d", n)), []string{fmt.Sprintf("coder %d", n)}, false)
		if n == outboxSegmentEvents-1 {
			newestGone = clock.now()
		}
	}
	check := func(o *Outbox) {
		t.Helper()
		events := mustEvents(t, o, 0)
		if len(events) != outboxEvents || events[0].Seq != added-outboxEvents+1 || events[len(events)-1].Seq != added {
			t.Fatalf("the outbox keeps %d events, %d to %d", len(events), events[0].Seq, events[len(events)-1].Seq)
		}
		names := segmentNames(t, dir)
		if len(names) != outboxEvents/outboxSegmentEvents+1 || names[0] != segmentName(outboxSegmentEvents+1) {
			t.Fatalf("the segments on disk are %v", names)
		}
	}
	check(o)
	o = openTestOutbox(t, dir, clock)
	check(o)
	if _, ok := o.Add(plugin.Event{Source: plugin.EventJob, Time: newestGone}, []string{"job gone"}, true); ok {
		t.Fatal("an end out of the store as old as what the outbox let go was added")
	}
	if _, ok := o.Add(plugin.Event{Source: plugin.EventJob, Time: newestGone.Add(time.Nanosecond)}, []string{"job kept"}, true); !ok {
		t.Fatal("an end out of the store newer than what the outbox let go was refused")
	}
}

// Must 2: an event goes once it is seven days old. Its segment goes with its
// last event, the newest one never, so the Seq goes on after everything went.
func TestTheOutboxLetsGoOfWhatIsAWeekOld(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	o := openTestOutbox(t, dir, clock)
	for n := range 5 {
		o.Add(coderEvent(clock, fmt.Sprintf("old %d", n)), nil, false)
	}
	clock.advance(3 * 24 * time.Hour)
	for n := range 5 {
		o.Add(coderEvent(clock, fmt.Sprintf("newer %d", n)), nil, false)
	}
	clock.advance(4*24*time.Hour + time.Minute)
	if got := seqsOf(mustEvents(t, o, 0)); !slices.Equal(got, []int64{6, 7, 8, 9, 10}) {
		t.Fatalf("a week later the outbox reads %v", got)
	}
	o.Add(coderEvent(clock, "today"), nil, false)
	if got, want := segmentNames(t, dir), []string{segmentName(6), segmentName(11)}; !slices.Equal(got, want) {
		t.Fatalf("the segments are %v, want %v", got, want)
	}
	clock.advance(8 * 24 * time.Hour)
	o = openTestOutbox(t, dir, clock)
	if events := mustEvents(t, o, 0); len(events) != 0 {
		t.Fatalf("after eight days the outbox still reads %v", seqsOf(events))
	}
	if ev, ok := o.Add(coderEvent(clock, "much later"), nil, false); !ok || ev.Seq != 12 {
		t.Fatalf("the Seq began again at %d, %v", ev.Seq, ok)
	}
	if got, want := segmentNames(t, dir), []string{segmentName(12)}; !slices.Equal(got, want) {
		t.Fatalf("the segments are %v, want %v", got, want)
	}
}

// Must 5: an end the store holds from before the outbox was made, which the
// release before closed, or one older than a week, is not added; an event
// heard as it happens is added whatever its time says.
func TestTheOutboxTakesAnEndOutOfTheStoreOnlyAfterItsFloor(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	made := clock.now()
	o := openTestOutbox(t, dir, clock)
	end := func(at time.Time, name string) plugin.Event {
		return plugin.Event{Source: plugin.EventJob, Kind: "done", Target: name, Time: at, Headline: "Job done: " + name}
	}
	clock.advance(time.Minute)
	if _, ok := o.Add(end(made.Add(-time.Hour), "before"), []string{"job before"}, true); ok {
		t.Fatal("an end the release before closed was added")
	}
	if _, ok := o.Add(end(made, "at"), []string{"job at"}, true); ok {
		t.Fatal("an end closed as the outbox was made was added")
	}
	if _, ok := o.Add(end(made.Add(time.Second), "after"), []string{"job after"}, true); !ok {
		t.Fatal("an end closed after the outbox was made was refused")
	}
	if _, ok := o.Add(end(made.Add(-time.Hour), "live"), []string{"job live"}, false); !ok {
		t.Fatal("an end heard as it happened was refused by its time")
	}
	o = openTestOutbox(t, dir, clock)
	if _, ok := o.Add(end(made.Add(-time.Hour), "before"), []string{"job before"}, true); ok {
		t.Fatal("a restart moved the floor")
	}
	clock.advance(outboxAge + time.Second)
	if _, ok := o.Add(end(made.Add(2*time.Second), "week"), []string{"job week"}, true); ok {
		t.Fatal("an end older than a week was added")
	}
	if got := len(mustEvents(t, o, 0)); got != 0 {
		t.Fatalf("a week later the outbox reads %d events", got)
	}
}

// Must 2: the size on disk of ten thousand events with the body every event
// is cut at, 4000 runes, and that the retention bounds it.
func TestTheOutboxSizeOfTenThousandFullEvents(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	o := openTestOutbox(t, dir, clock)
	line := "A report of the job, with a few words of what it did and \"quotes\" <and> marks.\n"
	body := strings.Repeat(line, 4000/len(line)+1)[:4000]
	size := func() int64 {
		var total int64
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			info, _ := entry.Info()
			total += info.Size()
		}
		return total
	}
	add := func(n int) {
		clock.advance(time.Second)
		o.Add(plugin.Event{
			Source: plugin.EventJob, Kind: "done", Target: fmt.Sprintf("0b8f9d3e-6f1a-4c5e-9a7b-%012d", n), Time: clock.now(),
			Headline: fmt.Sprintf("Job done: po-s1-build-%d in dev-cockpit-plugin-outbox", n), Body: body, Project: "dev-cockpit-plugin-outbox",
		}, []string{fmt.Sprintf("job %d", n)}, false)
	}
	for n := range outboxEvents {
		add(n)
	}
	full := size()
	t.Logf("10,000 events with a body of 4000 runes take %d bytes, %.1f MB, on disk", full, float64(full)/1e6)
	if full > 50e6 {
		t.Fatalf("10,000 full events take %d bytes", full)
	}
	for n := range 2 * outboxSegmentEvents {
		add(outboxEvents + n)
	}
	if bounded := size(); bounded > full*(outboxEvents+outboxSegmentEvents)/outboxEvents+4096 {
		t.Fatalf("12,000 full events take %d bytes, the retention keeps more than 11,000", bounded)
	}
}
