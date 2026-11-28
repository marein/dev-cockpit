package pluginhost

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/statefile"
	"github.com/marein/dev-cockpit/plugin"
)

// The retention of the outbox: an event goes once it is older than
// outboxAge or no longer among the newest outboxEvents. A segment takes
// outboxSegmentEvents events or what comes in one outboxSegmentAge, and it
// goes whole once none of its events is kept any more.
const (
	outboxAge           = 7 * 24 * time.Hour
	outboxEvents        = 10000
	outboxSegmentEvents = 1000
	outboxSegmentAge    = 24 * time.Hour
)

// outboxBatch is how many events one read of the outbox answers at most.
const outboxBatch = 64

// OutboxDir is where the plugins' outbox of a state directory lies.
func OutboxDir(stateDir string) string { return filepath.Join(stateDir, "plugin-outbox") }

// Outbox is the record of every event the plugins are handed, on disk, in
// the order the events came, each under a Seq one more than the one before
// and an ID that names it apart from every other. It is append only: an
// event is one line at the end of the newest segment, written in one write
// before anyone else hears of it, and a segment is a file of its own that
// the retention removes whole. Nothing is read and written back whole.
//
// The same event comes more than once, a source hands it again after a
// crash and every start reads the ends of the jobs out of their store, and
// it is added once, by its names. The names of what it holds are kept in
// memory, they are read once when it opens, and so is where each event
// stands in its segment, so a plugin that reads behind reads its lines alone.
type Outbox struct {
	dir string
	now func() time.Time

	mu sync.Mutex
	// floor is where the events read out of a store begin to be the
	// outbox's: when it was made, raised to the newest event the retention
	// let go. A start after the release before, which kept none, finds the
	// ends of every job it ever closed in the store.
	floor    time.Time
	head     int64
	segments []*outboxSegment
	names    map[string]bool
	// wake is closed by the next event added, the readers that wait at the
	// head wait on it.
	wake chan struct{}
}

// outboxSegment is one file of the outbox, named by the Seq of its first
// event. last is the Seq of its newest, first-1 while it holds none.
// began and ended are when its first and its newest event were added,
// newest the latest Time of its events, lines where each of them stands.
type outboxSegment struct {
	first, last  int64
	began, ended time.Time
	newest       time.Time
	size         int64
	names        []string
	lines        []outboxLine
}

// outboxLine is one event of a segment: its Seq, when the outbox took it and
// the offset of its line.
type outboxLine struct {
	seq    int64
	at     time.Time
	offset int64
}

// outboxEntry is one line of a segment: the event as the plugins get it,
// when the outbox took it, and the other names it is known by beside its
// ID.
type outboxEntry struct {
	Event plugin.Event `json:"event"`
	At    time.Time    `json:"at"`
	Also  []string     `json:"also,omitempty"`
}

type outboxState struct {
	Floor time.Time `json:"floor"`
}

const outboxSuffix = ".jsonl"

// OpenOutbox opens the outbox in dir, made where there is none. now is its
// clock, nil for the wall clock.
func OpenOutbox(dir string, now func() time.Time) (*Outbox, error) {
	if now == nil {
		now = time.Now
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("plugin outbox: %w", err)
	}
	o := &Outbox{dir: dir, now: now, names: map[string]bool{}, wake: make(chan struct{})}
	var state outboxState
	if err := statefile.Read(o.statePath(), &state); err != nil {
		return nil, fmt.Errorf("plugin outbox: %w", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("plugin outbox: %w", err)
	}
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), outboxSuffix)
		first, err := strconv.ParseInt(name, 10, 64)
		if !ok || err != nil || first < 1 || entry.IsDir() {
			continue
		}
		seg, err := o.load(first)
		if err != nil {
			return nil, fmt.Errorf("plugin outbox: %w", err)
		}
		o.segments = append(o.segments, seg)
	}
	slices.SortFunc(o.segments, func(a, b *outboxSegment) int { return cmp.Compare(a.first, b.first) })
	if n := len(o.segments); n > 0 {
		o.head = o.segments[n-1].last
	}
	for _, seg := range o.segments {
		for _, id := range seg.names {
			o.names[id] = true
		}
	}
	if state.Floor.IsZero() {
		state.Floor = now().UTC()
		if err := statefile.Write(o.statePath(), 0o600, state); err != nil {
			return nil, fmt.Errorf("plugin outbox: %w", err)
		}
	}
	o.floor = state.Floor
	o.retain(now().UTC())
	return o, nil
}

func (o *Outbox) statePath() string { return filepath.Join(o.dir, "outbox.json") }

func (o *Outbox) segmentPath(first int64) string {
	return filepath.Join(o.dir, fmt.Sprintf("%020d%s", first, outboxSuffix))
}

// load reads one segment. A line the process died in the middle of is the
// last one and is cut off, the next line would run into it.
func (o *Outbox) load(first int64) (*outboxSegment, error) {
	path := o.segmentPath(first)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	seg := &outboxSegment{first: first, last: first - 1}
	for seg.size < int64(len(data)) {
		at := bytes.IndexByte(data[seg.size:], '\n')
		if at < 0 {
			break
		}
		offset := seg.size
		line := data[offset : offset+int64(at)]
		seg.size += int64(at) + 1
		var entry outboxEntry
		if err := json.Unmarshal(line, &entry); err != nil || entry.Event.Seq <= seg.last {
			log.Printf("plugins: a line of the outbox segment %s is unreadable, it is passed over", path)
			continue
		}
		seg.add(entry, offset)
	}
	if seg.size < int64(len(data)) {
		if err := os.Truncate(path, seg.size); err != nil {
			return nil, err
		}
	}
	return seg, nil
}

func (seg *outboxSegment) add(entry outboxEntry, offset int64) {
	seg.last = entry.Event.Seq
	if seg.began.IsZero() {
		seg.began = entry.At
	}
	seg.ended = entry.At
	if entry.Event.Time.After(seg.newest) {
		seg.newest = entry.Event.Time
	}
	seg.names = append(append(seg.names, entry.Event.ID), entry.Also...)
	seg.lines = append(seg.lines, outboxLine{seq: entry.Event.Seq, at: entry.At, offset: offset})
}

// Add writes one event and answers it the way the plugins get it, or false
// where the outbox holds it already. The readers hear of it once it is
// written. names are what tell it from every other
// event, its ID derives from the first; one without any gets an ID of its
// own, its source never hands it twice. stored says it was read out of a
// store rather than heard as it happened, and such an event is only added
// when it happened after the floor and within the retention, so a store that
// holds old ends floods nothing in.
func (o *Outbox) Add(ev plugin.Event, names []string, stored bool) (plugin.Event, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	now := o.now().UTC()
	ids := make([]string, 0, len(names))
	for _, name := range names {
		ids = append(ids, statefile.DerivedID(nil, name))
	}
	if slices.ContainsFunc(ids, func(id string) bool { return o.names[id] }) {
		return plugin.Event{}, false
	}
	if stored && (!ev.Time.After(o.floor) || ev.Time.Before(now.Add(-outboxAge))) {
		return plugin.Event{}, false
	}
	if len(ids) == 0 {
		ids = append(ids, statefile.NewID())
	}
	ev.ID, ev.Seq = ids[0], o.head+1
	entry := outboxEntry{Event: ev, At: now, Also: ids[1:]}
	var line bytes.Buffer
	enc := json.NewEncoder(&line)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(entry); err != nil {
		log.Printf("plugins: an event of %s could not be written to the outbox: %v", ev.Source, err)
		return plugin.Event{}, false
	}
	seg := o.newest(now)
	if err := o.write(seg, line.Bytes()); err != nil {
		log.Printf("plugins: an event of %s could not be written to the outbox: %v", ev.Source, err)
		return plugin.Event{}, false
	}
	seg.add(entry, seg.size)
	seg.size += int64(line.Len())
	o.head = ev.Seq
	for _, id := range ids {
		o.names[id] = true
	}
	o.retain(now)
	close(o.wake)
	o.wake = make(chan struct{})
	return ev, true
}

// newest answers the segment the next event goes into, a new one where the
// newest is full or began a day ago.
func (o *Outbox) newest(now time.Time) *outboxSegment {
	if n := len(o.segments); n > 0 {
		seg := o.segments[n-1]
		held := seg.last - seg.first + 1
		if held == 0 || held < outboxSegmentEvents && now.Sub(seg.began) < outboxSegmentAge {
			return seg
		}
	}
	seg := &outboxSegment{first: o.head + 1, last: o.head}
	o.segments = append(o.segments, seg)
	return seg
}

// write appends one line to a segment, the file made with its first line. A
// write that fails leaves the file as it was, a line half written would run
// into the next.
func (o *Outbox) write(seg *outboxSegment, line []byte) error {
	f, err := os.OpenFile(o.segmentPath(seg.first), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(line); err != nil {
		_ = f.Truncate(seg.size)
		return err
	}
	return nil
}

// retain removes the segments none of whose events the retention keeps, the
// newest never: its name carries the Seq the next event takes. The floor is
// raised before a file goes, so an end of a job the store still holds is
// not added again once its segment is gone.
func (o *Outbox) retain(now time.Time) {
	gone := 0
	for gone < len(o.segments)-1 && o.past(o.segments[gone], now) {
		gone++
	}
	if gone == 0 {
		return
	}
	floor := o.floor
	for _, seg := range o.segments[:gone] {
		if seg.newest.After(floor) {
			floor = seg.newest
		}
	}
	if floor.After(o.floor) {
		if err := statefile.Write(o.statePath(), 0o600, outboxState{Floor: floor}); err != nil {
			log.Printf("plugins: the outbox keeps its old segments: %v", err)
			return
		}
		o.floor = floor
	}
	for _, seg := range o.segments[:gone] {
		if err := os.Remove(o.segmentPath(seg.first)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("plugins: an old outbox segment stays: %v", err)
		}
		for _, id := range seg.names {
			delete(o.names, id)
		}
	}
	o.segments = slices.Delete(o.segments, 0, gone)
}

// past reports whether the retention keeps none of a segment's events.
func (o *Outbox) past(seg *outboxSegment, now time.Time) bool {
	return seg.last <= o.head-outboxEvents || seg.ended.Before(now.Add(-outboxAge))
}

// kept reports whether the retention keeps one event, which a segment that
// stays for its newer events may still hold past it.
func (o *Outbox) kept(line outboxLine, now time.Time) bool {
	return line.seq > o.head-outboxEvents && !line.at.Before(now.Add(-outboxAge))
}

// Head answers the Seq of the newest event, 0 before the first.
func (o *Outbox) Head() int64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.head
}

// Wait answers a channel that the next event added closes. A reader takes
// it before it reads, so an event added between the read and the wait
// still wakes it.
func (o *Outbox) Wait() <-chan struct{} {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.wake
}

// Pending answers what a plugin that read up to after reads next, oldest
// first, at most outboxBatch events, and whether more stand behind them. A
// run of Seqs the outbox no longer holds, let go by the retention or found
// unreadable, comes as one gap event in their place, so a plugin never
// misses events in silence. A plugin that read past the head read an
// outbox that started over since, it gets one gap at the head and goes on
// from there. The lines are read without the lock, so a reader far behind
// holds up no write.
func (o *Outbox) Pending(after int64) ([]plugin.Event, bool, error) {
	o.mu.Lock()
	now, head := o.now().UTC(), o.head
	if after > head {
		o.mu.Unlock()
		return []plugin.Event{overEvent(after, head, now)}, false, nil
	}
	path, from, to, taken := "", int64(0), int64(0), map[int64]bool{}
	last := head
	for _, seg := range o.segments {
		if seg.last <= after {
			continue
		}
		i, _ := slices.BinarySearchFunc(seg.lines, after+1, func(line outboxLine, seq int64) int { return cmp.Compare(line.seq, seq) })
		for j := i; j < len(seg.lines) && len(taken) < outboxBatch; j++ {
			if line := seg.lines[j]; o.kept(line, now) {
				if len(taken) == 0 {
					path, from = o.segmentPath(seg.first), line.offset
				}
				taken[line.seq], last, to = true, line.seq, seg.size
				if j+1 < len(seg.lines) {
					to = seg.lines[j+1].offset
				}
			}
		}
		if len(taken) > 0 {
			break
		}
	}
	o.mu.Unlock()
	var events []plugin.Event
	if len(taken) > 0 {
		var err error
		if events, err = readLines(path, from, to, taken); err != nil {
			return nil, false, fmt.Errorf("plugin outbox: %w", err)
		}
	}
	var pending []plugin.Event
	pos := after
	for _, ev := range events {
		if ev.Seq > pos+1 {
			pending = append(pending, gapEvent(pos, ev.Seq-1, now))
		}
		pending = append(pending, ev)
		pos = ev.Seq
	}
	if last > pos {
		pending = append(pending, gapEvent(pos, last, now))
		pos = last
	}
	return pending, pos < head, nil
}

// readLines reads the events of the Seqs taken from the lines between from
// and to of one segment. A segment the retention removed since holds none
// of them any more.
func readLines(path string, from, to int64, taken map[int64]bool) ([]plugin.Event, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data := make([]byte, to-from)
	n, err := f.ReadAt(data, from)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	var events []plugin.Event
	for line := range bytes.Lines(data[:n]) {
		var entry outboxEntry
		if json.Unmarshal(line, &entry) == nil && taken[entry.Event.Seq] {
			events = append(events, entry.Event)
		}
	}
	return events, nil
}

// overEvent stands in for what a plugin that read up to after misses of an
// outbox that started over since and holds events up to head: what the
// old one held past after, which nobody knows any more, and the events of
// the new one, which it passes over.
func overEvent(after, head int64, now time.Time) plugin.Event {
	return plugin.Event{
		Source: plugin.EventGap, Kind: "started-over", Time: now,
		Headline: fmt.Sprintf("The outbox started over, events after %d may be missed.", after),
		ID:       statefile.DerivedID(nil, "started over", strconv.FormatInt(after, 10), strconv.FormatInt(head, 10)),
		Seq:      head, Missed: head,
	}
}

// gapEvent stands in for the events after after up to last, which the
// outbox no longer holds.
func gapEvent(after, last int64, now time.Time) plugin.Event {
	missed := last - after
	noun := "events"
	if missed == 1 {
		noun = "event"
	}
	return plugin.Event{
		Source: plugin.EventGap, Kind: "missed", Time: now,
		Headline: fmt.Sprintf("Missed %d %s, the outbox let go of them before they were read.", missed, noun),
		ID:       statefile.DerivedID(nil, "gap", strconv.FormatInt(after, 10), strconv.FormatInt(last, 10)),
		Seq:      last, Missed: missed,
	}
}
