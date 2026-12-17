package assistant

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/pluginhost"
	"github.com/marein/dev-cockpit/plugin"
)

// jobEvents are the job events an outbox holds, of one kind or of all.
func jobEvents(t *testing.T, o *pluginhost.Outbox, kind string) []plugin.Event {
	t.Helper()
	events, err := outboxEvents(o, 0)
	if err != nil {
		t.Fatalf("read the outbox: %v", err)
	}
	var out []plugin.Event
	for _, ev := range events {
		if ev.Source == EventJob && (kind == "" || ev.Kind == kind) {
			out = append(out, ev)
		}
	}
	return out
}

// Every job event names the assistant that steers the job and its project, a
// closing one the report in that assistant's thread, whatever closed it, and
// a terminal steered again after its job closed is steered anew.
func TestEveryJobEventNamesItsAssistantAndAClosingOneItsReport(t *testing.T) {
	closes := []struct {
		verdict Verdict
		close   func(f *reportFixture, job Job)
	}{
		{VerdictDone, func(f *reportFixture, job Job) {
			f.watcher.conclude(job, checkContext{MessageID: "the-check-s-own-id", JobCreatedAt: job.CreatedAt}, wakeOutcome{Verdict: VerdictDone, Text: reportWhole}, nil)
		}},
		{VerdictBlocked, func(f *reportFixture, job Job) {
			f.watcher.conclude(job, checkContext{JobCreatedAt: job.CreatedAt}, wakeOutcome{Verdict: VerdictBlocked, Text: "it needs a decision"}, nil)
		}},
		{VerdictExpired, func(f *reportFixture, job Job) {
			job.Wakes = job.MaxWakes
			f.reactor.jobs.Of(f.owner.ID).Save(job)
			f.watcher.SweepExpired()
		}},
	}
	for _, c := range closes {
		t.Run(string(c.verdict), func(t *testing.T) {
			f := newReportFixture(t, t.TempDir(), Instance{}, time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC), 0)
			f.create(t)
			o := f.outbox(t, nil)
			first := f.steered(t)
			f.clock.advance(time.Minute)
			c.close(f, first)
			f.clock.advance(time.Minute)
			again := f.steered(t)

			events := jobEvents(t, o, "")
			if len(events) != 3 {
				t.Fatalf("want steered, %s and steered again, got %+v", c.verdict, events)
			}
			reports := f.reports(t)
			if len(reports) != 1 {
				t.Fatalf("want one report in the thread, got %+v", reports)
			}
			want := []plugin.Event{
				{Kind: JobKindSteered, Time: first.CreatedAt, Headline: "Job steered: readme-task in demo"},
				{Kind: string(c.verdict), Headline: "Job " + string(c.verdict) + ": readme-task in demo", Message: reports[0].ID},
				{Kind: JobKindSteered, Time: again.CreatedAt, Headline: "Job steered: readme-task in demo"},
			}
			for i, ev := range events {
				w := want[i]
				if ev.Kind != w.Kind || ev.Headline != w.Headline || ev.Message != w.Message || ev.Target != "term-1" || ev.Project != "demo" || ev.Assistant != f.owner.ID || ev.ID == "" {
					t.Fatalf("event %d is %+v, want %+v of term-1 in demo by %s", i, ev, w, f.owner.ID)
				}
				if !w.Time.IsZero() && !ev.Time.Equal(w.Time) {
					t.Fatalf("event %d happened at %s, want when it was steered, %s", i, ev.Time, w.Time)
				}
			}
			if events[0].ID == events[2].ID {
				t.Fatal("the second job on the coder came under the id of the first")
			}
			if c.verdict == VerdictDone && reports[0].ID != "the-check-s-own-id" {
				t.Fatalf("the report took %q, not the check's own id", reports[0].ID)
			}
		})
	}
}

// A report the process died over is written again after the restart, or found
// in the thread already, and its end reaches the plugins once, under the id
// the process that lived gave it and naming the same message. An assistant
// without triggers is no exception, and the start of the job is never handed
// again.
func TestAReportWrittenAgainKeepsItsEventAndItsMessage(t *testing.T) {
	for _, withTrigger := range []bool{false, true} {
		name := "without a trigger"
		if withTrigger {
			name = "with a trigger"
		}
		t.Run(name, func(t *testing.T) {
			at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
			f := newReportFixture(t, t.TempDir(), Instance{}, at, 0)
			f.create(t)
			if withTrigger {
				f.trigger(t, TriggerSpec{Event: "job-closed", Task: "SAY_NOTHING", Batch: time.Hour, BatchSet: true})
			}
			o := f.outbox(t, nil)
			job := f.steered(t)
			f.clock.advance(time.Minute)

			var deaths []reportDeath
			die := func(at string) {
				dir := t.TempDir()
				if err := os.CopyFS(dir, os.DirFS(f.dir)); err != nil {
					t.Fatalf("copy the state: %v", err)
				}
				deaths = append(deaths, reportDeath{at: at, dir: dir, rang: *f.rang})
			}
			f.watcher.now = func() time.Time { die("before the close"); return f.clock.now() }
			f.svc.now = func() time.Time { die("before the report"); return f.clock.now() }
			f.reactor.now = func() time.Time { die("before a trigger took"); return f.clock.now() }
			f.beforeRing = func() { die("before the ring") }
			f.watcher.conclude(job, checkContext{MessageID: "the-check-s-own-id", JobCreatedAt: job.CreatedAt}, wakeOutcome{Verdict: VerdictDone, Text: reportWhole}, nil)

			lived := jobEvents(t, o, string(VerdictDone))
			if len(lived) != 1 || lived[0].Message != "the-check-s-own-id" || lived[0].Body != reportWhole {
				t.Fatalf("the process that lived handed %+v", lived)
			}
			restarted := 0
			for i, death := range deaths {
				next := newReportFixture(t, death.dir, f.owner, f.clock.now(), death.rang)
				box := next.outbox(t, nil)
				if left, ok := next.reactor.jobs.Find("term-1"); ok && left.State.Open() {
					continue
				}
				restarted++
				for start := range 2 {
					next.start()
					ends := jobEvents(t, box, string(VerdictDone))
					if len(ends) != 1 || ends[0].ID != lived[0].ID || ends[0].Message != "the-check-s-own-id" || ends[0].Assistant != f.owner.ID || ends[0].Project != "demo" {
						t.Fatalf("death %d, %s, start %d: want the end once as %+v, got %+v", i, death.at, start, lived[0], ends)
					}
					if steered := jobEvents(t, box, JobKindSteered); len(steered) != 1 {
						t.Fatalf("death %d, %s, start %d: the start was handed %d times", i, death.at, start, len(steered))
					}
					if got := next.reports(t); len(got) != 1 || got[0].ID != "the-check-s-own-id" {
						t.Fatalf("death %d, %s: the thread holds %+v", i, death.at, got)
					}
				}
			}
			if restarted < 2 {
				t.Fatalf("want a death between the close and the report and one before the ring, got %+v", deaths)
			}
		})
	}
}

// The start of a job reaches the plugins and nothing else: no trigger of any
// job kind takes it, a barrier counts no target as arrived, no reaction runs,
// the thread stays empty, nobody is rung, no trigger may name it, and a
// restart does not hand it again.
func TestASteeredJobReachesThePluginsAlone(t *testing.T) {
	f := newReportFixture(t, t.TempDir(), Instance{}, time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC), 0)
	f.create(t)
	o := f.outbox(t, nil)
	steer := func(terminal string) {
		if _, err := f.watcher.Steer(Job{Owner: f.owner.ID, Terminal: terminal, Name: terminal, Project: "demo", DoneWhen: "it is done"}); err != nil {
			t.Fatalf("steer %s: %v", terminal, err)
		}
	}
	steer("term-1")
	steer("term-2")
	var triggers []Trigger
	for _, opt := range EventOptions {
		if opt.Source != EventJob {
			continue
		}
		triggers = append(triggers,
			f.trigger(t, TriggerSpec{Event: opt.Name(), Task: "SAY_NOTHING", Batch: 0, BatchSet: true}),
			f.trigger(t, TriggerSpec{Event: opt.Name(), Task: "SAY_NOTHING", Targets: targets("term-1"), Batch: 0, BatchSet: true}),
		)
	}
	triggers = append(triggers, f.trigger(t, TriggerSpec{Event: "job-closed", All: true, Task: "SAY_NOTHING", Targets: targets("term-1", "term-2")}))
	f.clock.advance(time.Minute)
	steer("term-1")
	f.clock.advance(time.Minute)
	steer("term-2")

	for _, trigger := range triggers {
		got := f.mustGet(t, trigger.ID)
		if got.Held() != 0 || got.Fired != 0 || got.Reacting() || slices.ContainsFunc(got.Targets, func(target TriggerTarget) bool { return target.Met }) {
			t.Fatalf("trigger %s on %s took a start: %+v", trigger.ID, trigger.Kind, got)
		}
	}
	if turns := f.reactionTurns(); len(turns) != 0 {
		t.Fatalf("a start ran %d reactions", len(turns))
	}
	if notes := f.notes(t); len(notes) != 0 || *f.rang != 0 {
		t.Fatalf("a start wrote %+v into the thread and rang %d times", notes, *f.rang)
	}
	steered := jobEvents(t, o, JobKindSteered)
	if len(steered) != 4 || len(jobEvents(t, o, "")) != 4 {
		t.Fatalf("want four starts and no other job event, got %+v", jobEvents(t, o, ""))
	}
	ids := map[string]bool{}
	for _, ev := range steered {
		ids[ev.ID] = true
		if strings.Contains(ev.Body, "it is done") {
			t.Fatalf("the start carries the criterion: %q", ev.Body)
		}
	}
	if len(ids) != 4 {
		t.Fatalf("four starts came under %d ids", len(ids))
	}
	if _, err := f.reactor.Add(TriggerSpec{Owner: f.owner.ID, Event: EventJob + "-" + JobKindSteered, Task: "SAY_NOTHING"}); err == nil {
		t.Fatal("a trigger on the start of a job was taken")
	}
	if slices.ContainsFunc(EventOptions, func(opt EventOption) bool { return opt.Kind == JobKindSteered }) {
		t.Fatal("the start of a job is offered as a trigger event")
	}

	next := newReportFixture(t, f.dir, f.owner, f.clock.now(), 0)
	box := next.outbox(t, nil)
	next.start()
	if got := jobEvents(t, box, ""); len(got) != 4 {
		t.Fatalf("a restart handed the starts again: %+v", got)
	}
}
