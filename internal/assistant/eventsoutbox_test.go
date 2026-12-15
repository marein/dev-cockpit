package assistant

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/pluginhost"
	"github.com/marein/dev-cockpit/plugin"
)

// killed is the panic a hook of these tests dies with: the process ends
// right there, and what it did not write before is not on disk.
type killed struct{}

// outbox wires the plugins' outbox over the fixture's state directory the
// way runServe does and answers it. die names the moment the process dies
// at the next event: "before" the outbox writes it, "behind" it, before any
// trigger took it, and "" for never.
func (f *eventFixture) outbox(t *testing.T, die *string) *pluginhost.Outbox {
	t.Helper()
	o, err := pluginhost.OpenOutbox(pluginhost.OutboxDir(f.dir), f.clock.now)
	if err != nil {
		t.Fatalf("open the outbox: %v", err)
	}
	f.reactor.OnPublish(func(ev CockpitEvent, stored bool) {
		if die != nil && *die == "before" {
			panic(killed{})
		}
		o.Add(plugin.Event{Source: ev.Source, Kind: ev.Kind, Target: ev.Target, Time: ev.Time, Headline: ev.Headline, Body: ev.Body, Project: ev.Project, Branch: ev.Branch, Assistant: ev.Owner, Message: ev.Message}, ev.Names(), stored)
		if die != nil && *die == "behind" {
			panic(killed{})
		}
	})
	return o
}

// dying runs a source's hand over in a process that dies in it.
func dying(fn func()) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(killed); !ok {
				panic(r)
			}
		}
	}()
	fn()
}

// outboxEvents reads what an outbox holds after a Seq the way a plugin
// reads it.
func outboxEvents(o *pluginhost.Outbox, after int64) ([]plugin.Event, error) {
	var events []plugin.Event
	for {
		pending, more, err := o.Pending(after)
		if err != nil {
			return nil, err
		}
		for _, ev := range pending {
			events, after = append(events, ev), ev.Seq
		}
		if !more {
			return events, nil
		}
	}
}

func headlines(t *testing.T, o *pluginhost.Outbox) []string {
	t.Helper()
	events, err := outboxEvents(o, 0)
	if err != nil {
		t.Fatalf("read the outbox: %v", err)
	}
	var out []string
	for i, ev := range events {
		if ev.Seq != int64(i+1) || ev.ID == "" {
			t.Fatalf("the outbox holds %q as %d under %q at %d", ev.Headline, ev.Seq, ev.ID, i)
		}
		out = append(out, ev.Headline)
	}
	return out
}

// Must 1 and 6, a kill at every point of a hand over: right before the
// outbox writes the event, right behind it before any trigger took it, and
// behind the triggers before the source let it go. What the kill leaves has
// the event in the outbox wherever a trigger holds it, the source hands it
// again at the next start, and the outbox and the trigger hold it once.
func TestAKillAtTheOutboxLosesNoEventAndAddsNoneTwice(t *testing.T) {
	for _, source := range eventSources {
		for _, at := range []string{"before", "behind", "after"} {
			t.Run(source.name+" "+at, func(t *testing.T) {
				f := newEventFixture(t)
				f.create(t)
				spec := source.spec
				spec.Task, spec.Batch, spec.BatchSet = "SAY_NOTHING", time.Hour, true
				trigger := f.trigger(t, spec)
				die := at
				o := f.outbox(t, &die)
				dying(func() { f.handed(source, 7) })
				if f.mustGet(t, trigger.ID).Held() > len(headlines(t, o)) {
					t.Fatal("the kill left the event with the trigger and not in the outbox")
				}

				f = f.restart(t)
				o = f.outbox(t, nil)
				line := f.handed(source, 7)
				if got := headlines(t, o); !slices.Equal(got, []string{line}) {
					t.Fatalf("the outbox holds %q, want %q once", got, line)
				}
				f.wantPending(t, trigger.ID, line)
			})
		}
	}
}

// Must 1: a job whose close reached the disk while its report, which
// publishes the end, died with the process. The start after hands the end
// to the trigger out of the store and into the outbox first, once however
// often it starts, and the end of a job no trigger takes too.
func TestARestartAddsTheEndsAReportLostToTheOutbox(t *testing.T) {
	f := newEventFixture(t)
	f.create(t)
	done := f.trigger(t, TriggerSpec{Event: "job-done", Task: "SAY_NOTHING", Batch: time.Hour, BatchSet: true})
	f.outbox(t, nil)
	f.report(t, f.endJob(t, "reported", JobDone))
	f.endJob(t, "lost", JobDone)
	f.endJob(t, "untaken", JobBlocked)
	want := []string{"Job done: reported in demo", "Job done: lost in demo", "Job blocked: untaken in demo"}
	for round := 1; round <= 3; round++ {
		f = f.restart(t)
		o := f.outbox(t, nil)
		f.reactor.Recover()
		if got := headlines(t, o); !slices.Equal(got, want) {
			t.Fatalf("start %d: the outbox holds %q, want %q", round, got, want)
		}
		f.wantPending(t, done.ID, "Job done: reported in demo", "Job done: lost in demo")
	}
	o, _ := pluginhost.OpenOutbox(pluginhost.OutboxDir(f.dir), f.clock.now)
	read, _ := outboxEvents(o, 1)
	if read[0].Body != "the report of lost" || read[0].Target != "term-lost" || read[0].Source != plugin.EventJob || read[0].Kind != "done" {
		t.Fatalf("the end out of the store reads %+v", read[0])
	}
}

// Must 1: a barrier made after a job closed takes the end out of the store,
// and the outbox has it first, before the report that publishes it.
func TestABarrierHandsTheEndItTakesOutOfTheStoreToTheOutbox(t *testing.T) {
	f := newEventFixture(t)
	f.create(t)
	o := f.outbox(t, nil)
	f.steerJob(t, "second")
	f.endJob(t, "first", JobDone)
	barrier := f.trigger(t, TriggerSpec{Event: "job-closed", All: true, Task: "SAY_NOTHING", Targets: targets("term-first", "term-second"), Batch: time.Hour, BatchSet: true})
	f.wantPending(t, barrier.ID, "Job done: first in demo")
	if got := headlines(t, o); !slices.Equal(got, []string{"Job done: first in demo"}) {
		t.Fatalf("the barrier took an end the outbox holds as %q", got)
	}
}

// releaseBeforeState writes what the release before left of an assistant:
// a trigger on job-done whose watermark stands at minute 20, a job it
// delivered and one that closed in its crash window behind the watermark.
func (f *eventFixture) releaseBeforeState(t *testing.T) {
	t.Helper()
	at := func(minute int) string {
		return f.clock.now().Add(time.Duration(minute) * time.Minute).Format(time.RFC3339Nano)
	}
	job := func(name string, closed int) map[string]any {
		return map[string]any{
			"terminal": "term-" + name, "name": name, "project": "demo", "state": JobDone,
			"note": "the report of " + name, "createdAt": at(0), "noteAt": at(closed), "updatedAt": at(closed),
		}
	}
	f.oldRelease(t,
		[]map[string]any{{
			"id": "on-done", "source": EventJob, "kind": "done", "task": "SAY_NOTHING", "batchSeconds": 30,
			"state": TriggerStanding, "createdAt": at(0), "updatedAt": at(20), "seenAt": at(20),
		}},
		[]map[string]any{job("delivered", 10), job("missed", 30)})
	f.clock.advance(time.Hour)
}

// Must 5, the update: the first start with an outbox over what the release
// before left takes none of its ends into the outbox, and its triggers end
// up byte for byte where they end up without one. The next end lands as the
// first event of the outbox.
func TestTheUpdateFromTheReleaseBeforeFloodsTheOutboxWithNothing(t *testing.T) {
	triggers := map[bool][]byte{}
	for _, boxed := range []bool{false, true} {
		f := newEventFixture(t)
		f.create(t)
		f.releaseBeforeState(t)
		f = f.restart(t)
		var o *pluginhost.Outbox
		if boxed {
			o = f.outbox(t, nil)
		}
		f.reactor.Recover()
		f.wantPending(t, "on-done", "Job done: missed in demo")
		raw, err := os.ReadFile(filepath.Join(f.store.InstanceDir(f.owner.ID), triggersFileName))
		if err != nil {
			t.Fatal(err)
		}
		triggers[boxed] = bytes.ReplaceAll(raw, []byte(f.owner.ID), []byte("owner"))
		if !boxed {
			continue
		}
		if got := headlines(t, o); len(got) != 0 {
			t.Fatalf("the update flooded the outbox with %q", got)
		}
		f.report(t, f.endJob(t, "after", JobDone))
		if got := headlines(t, o); !slices.Equal(got, []string{"Job done: after in demo"}) {
			t.Fatalf("after the update the outbox holds %q", got)
		}
	}
	if !bytes.Equal(triggers[false], triggers[true]) {
		t.Fatalf("the outbox moved the triggers:\n%s\nwithout it\n%s", triggers[true], triggers[false])
	}
}

// Must 5, the rollback: a binary of the release before runs over the state
// and never opens the outbox, its reports reach the triggers alone. The next
// update takes the ends it closed into the outbox once, behind what was
// there, and the triggers took every end once.
func TestARollbackAndTheNextUpdateFloodNothing(t *testing.T) {
	f := newEventFixture(t)
	f.create(t)
	done := f.trigger(t, TriggerSpec{Event: "job-done", Task: "SAY_NOTHING", Batch: time.Hour, BatchSet: true})
	f.outbox(t, nil)
	f.report(t, f.endJob(t, "before", JobDone))
	dir := pluginhost.OutboxDir(f.dir)
	snapshot := func() map[string][]byte {
		files := map[string][]byte{}
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			files[entry.Name()], _ = os.ReadFile(filepath.Join(dir, entry.Name()))
		}
		return files
	}
	kept := snapshot()

	f = f.restart(t)
	f.reactor.OnPublish(nil)
	f.reactor.Recover()
	f.report(t, f.endJob(t, "during", JobDone))
	if got := snapshot(); len(got) == 0 || !maps.EqualFunc(got, kept, bytes.Equal) {
		t.Fatal("the release before touched the outbox")
	}

	for round := 1; round <= 2; round++ {
		f = f.restart(t)
		o := f.outbox(t, nil)
		f.reactor.Recover()
		if got, want := headlines(t, o), []string{"Job done: before in demo", "Job done: during in demo"}; !slices.Equal(got, want) {
			t.Fatalf("update %d: the outbox holds %q, want %q", round, got, want)
		}
		f.wantPending(t, done.ID, "Job done: before in demo", "Job done: during in demo")
		if fresh := f.mustGet(t, done.ID); len(fresh.Ends) != 2 {
			t.Fatalf("update %d: the trigger took %d ends", round, len(fresh.Ends))
		}
	}
}
