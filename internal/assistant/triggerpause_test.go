package assistant

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func (f *eventFixture) setPaused(t *testing.T, id string, paused bool) Trigger {
	t.Helper()
	trigger, changed, err := f.reactor.SetPaused(id, "", paused)
	if err != nil || !changed || trigger.Paused() != paused {
		t.Fatalf("paused %v: changed %v, %v, %+v", paused, changed, err, trigger)
	}
	return trigger
}

// The events that wait at the pause and those during it are lost, for every
// source and both kinds of trigger, also over a restart during the pause and
// one after it.
func TestWhatHappensInAPauseIsLost(t *testing.T) {
	job := eventSource{"job", TriggerSpec{Event: "job-done"}, func(f *eventFixture, n int) string {
		f.report(t, f.endJob(t, fmt.Sprint(n), JobDone))
		return fmt.Sprintf("Job done: %d in demo", n)
	}}
	for _, source := range append([]eventSource{job}, eventSources...) {
		for _, global := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s global %v", source.name, global), func(t *testing.T) {
				f := newEventFixture(t)
				f.create(t)
				spec := source.spec
				spec.Task, spec.Batch, spec.BatchSet = "SAY_NOTHING", time.Hour, true
				add := f.trigger
				if global {
					add = f.global
				}
				trigger := add(t, spec)
				f.wantPending(t, trigger.ID, f.handed(source, 1))
				f.setPaused(t, trigger.ID, true)
				f.wantPending(t, trigger.ID)
				f.handed(source, 2)
				f = f.restart(t)
				f.reactor.Recover()
				f.handed(source, 3)
				f.setPaused(t, trigger.ID, false)
				f = f.restart(t)
				f.reactor.Recover()
				f.wantPending(t, trigger.ID)
				f.clock.advance(time.Second)
				f.wantPending(t, trigger.ID, f.handed(source, 4))
			})
		}
	}
}

// A resumed trigger still gets the end of a job that closed while the cockpit
// was down. A report that a crash held up does not bring back an end from the
// pause.
func TestARestartAfterAPauseHandsTheEndsSince(t *testing.T) {
	f := newEventFixture(t)
	f.create(t)
	trigger := f.trigger(t, TriggerSpec{Event: "job-done", Task: "SAY_NOTHING", Batch: time.Hour, BatchSet: true})
	f.setPaused(t, trigger.ID, true)
	slept := f.endJob(t, "slept", JobDone)
	f.setPaused(t, trigger.ID, false)
	f.endJob(t, "down", JobDone)
	f = f.restart(t)
	f.reactor.PruneTerminals(nil)
	f.reactor.Recover()
	f.report(t, slept)
	f.wantPending(t, trigger.ID, "Job done: down in demo")
}

func TestAPausedScheduleGoesOnAtItsNextTime(t *testing.T) {
	f := newEventFixture(t)
	f.create(t)
	trigger := f.trigger(t, TriggerSpec{Event: "cron", Spec: "*/10 * * * *", Timezone: "UTC", Task: "SAY_NOTHING", Once: true})
	f.setPaused(t, trigger.ID, true)
	f.clock.advance(25 * time.Minute)
	f.reactor.Tick()
	f = f.restart(t)
	f.reactor.Recover()
	resumed := f.setPaused(t, trigger.ID, false)
	f.reactor.Tick()
	if want := time.Date(2026, 9, 18, 10, 30, 0, 0, time.UTC); !resumed.NextAt.Equal(want) {
		t.Fatalf("the next tick is %v, want %v", resumed.NextAt, want)
	}
	if fresh, _ := f.reactor.Get(trigger.ID); fresh.Fired != 0 || !fresh.Standing() {
		t.Fatalf("a slept tick fired: %+v", fresh)
	}
	f.clock.advance(5 * time.Minute)
	f.reactor.Tick()
	f.waitQuiet(t)
	if fresh, _ := f.reactor.Get(trigger.ID); fresh.Fired != 1 || fresh.State != TriggerDone {
		t.Fatalf("the next tick left %+v", fresh)
	}
}

func TestAPausedTriggerExpiresAndIsPausedNoMore(t *testing.T) {
	f := newEventFixture(t)
	f.create(t)
	trigger := f.trigger(t, TriggerSpec{Event: "coder-news", Task: "x", Until: time.Hour})
	f.setPaused(t, trigger.ID, true)
	if fresh, changed, err := f.reactor.SetPaused(trigger.ID, "", true); changed || err != nil || !fresh.Paused() {
		t.Fatalf("a second pause: %v %v %+v", changed, err, fresh)
	}
	if next, _ := f.edit(t, trigger.ID, TriggerSpec{Task: "y"}); !next.Paused() || next.Task != "y" {
		t.Fatalf("the edit left %+v", next)
	}
	f.clock.advance(2 * time.Hour)
	f.reactor.Tick()
	for _, paused := range []bool{true, false} {
		if fresh, _, err := f.reactor.SetPaused(trigger.ID, "", paused); err == nil || !strings.HasPrefix(err.Error(), "That trigger is expired and cannot be ") {
			t.Fatalf("paused %v of an expired one: %v %+v", paused, err, fresh)
		}
	}
	if _, _, err := f.reactor.SetPaused(f.trigger(t, TriggerSpec{Event: "coder-news", Task: "x"}).ID, "somebody", true); err == nil {
		t.Fatal("another assistant pauses it")
	}
}

// A turn that has begun runs to its end, its condition included. The events
// that wait behind it are dropped.
func TestAPauseLeavesTheTurnOnItsWay(t *testing.T) {
	f := newEventFixture(t)
	f.create(t)
	trigger := f.conditioned(t, TriggerSpec{}, "echo x > asked\nwhile [ ! -e go ]; do sleep 0.02; done\necho yes")
	f.reactor.Publish(coderNews("term-1"))
	waitFile(t, f.workspace(t, "asked"))
	f.reactor.Publish(coderNews("term-2"))
	if paused := f.setPaused(t, trigger.ID, true); !paused.Checking() || len(paused.Pending) != 0 {
		t.Fatalf("the pause left %+v", paused)
	}
	touch(t, f.workspace(t, "go"))
	f.waitPushed(t, 1)
	f.waitQuiet(t)
	if fresh := f.waitAnswered(t, trigger.ID); fresh.Fired != 1 || !fresh.Paused() {
		t.Fatalf("the turn left %+v", fresh)
	}
}

// An edit after the pause does not bring back the end of a barrier's target
// from the pause. A paused barrier refuses a closed job, whose end would never
// come.
func TestAnEditBringsNoEndOfAPauseBack(t *testing.T) {
	f := newEventFixture(t)
	f.create(t)
	a, b := f.steerJob(t, "a"), f.steerJob(t, "b")
	trigger := f.trigger(t, TriggerSpec{Event: "job-closed", Task: "x", Targets: targets(a, b), All: true})
	f.setPaused(t, trigger.ID, true)
	f.endJob(t, "a", JobDone)
	f.endJob(t, "c", JobDone)
	spec := TriggerSpec{Targets: targets(a, b, "term-c"), TargetsSet: true}
	if _, _, err := f.reactor.Edit(trigger.ID, "", spec); err == nil {
		t.Fatal("a paused barrier took a closed job")
	}
	f.setPaused(t, trigger.ID, false)
	f.edit(t, trigger.ID, TriggerSpec{Task: "y"})
	f.wantPending(t, trigger.ID)
	f.edit(t, trigger.ID, spec)
	f.wantPending(t, trigger.ID, "Job done: c in demo")
}

// When a pause and a fire meet, the turn runs to its end or does not begin.
func TestAPauseMeetsAFire(t *testing.T) {
	f := newEventFixture(t)
	f.create(t)
	trigger := f.trigger(t, TriggerSpec{Event: "coder-news", BatchSet: true, Task: "SAY_NOTHING"})
	for range 40 {
		before, _ := f.reactor.Get(trigger.ID)
		var both sync.WaitGroup
		both.Add(2)
		go func() { defer both.Done(); f.reactor.Publish(coderNews("term-1")) }()
		go func() { defer both.Done(); _, _, _ = f.reactor.SetPaused(trigger.ID, "", true) }()
		both.Wait()
		var after Trigger
		waitFor(t, "the turn to end", func() bool { after, _ = f.reactor.Get(trigger.ID); return !after.busy() })
		if !after.Paused() || len(after.Pending) != 0 || after.Turn != nil || after.Fired-before.Fired > 1 {
			t.Fatalf("the pause left %+v", after)
		}
		if ran := len(f.reactionTurns()); ran != after.Fired {
			t.Fatalf("%d turns ran, %d fired", ran, after.Fired)
		}
		f.setPaused(t, trigger.ID, false)
		f.clock.advance(time.Second)
	}
}
