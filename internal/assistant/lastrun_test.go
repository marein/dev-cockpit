package assistant

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// lastRunsRead are the values of lastRun in what a condition appended to seen,
// a dash for an input without the field.
func lastRunsRead(t *testing.T, seen string) string {
	t.Helper()
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(seen), "\n") {
		var input map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &input); err != nil {
			t.Fatalf("%v in %s", err, line)
		}
		value, ok := input["lastRun"]
		if !ok {
			value = json.RawMessage("-")
		}
		out = append(out, strings.Trim(string(value), `"`))
	}
	return strings.Join(out, " ")
}

func lastRunLine(prompt string) string {
	for _, line := range strings.Split(prompt, "\n") {
		if strings.HasPrefix(line, "The last successful run") {
			return line
		}
	}
	return ""
}

// The time is the one before the condition was asked, and only a task that
// came through moves it.
func TestLastRunIsTheBeginOfTheLastRunThatCameThrough(t *testing.T) {
	const slow = "cat >> seen\necho x > asked\nwhile [ ! -e go ]; do sleep 0.02; done\nrm -f go asked\n"
	f := newEventFixture(t)
	f.create(t)
	f.clock.advance(900 * time.Millisecond)
	trigger := f.conditioned(t, TriggerSpec{}, slow+"echo found")
	turn := func(during time.Duration) Trigger {
		t.Helper()
		f.clock.advance(time.Minute)
		f.reactor.Publish(coderNews("term-a"))
		waitFile(t, f.workspace(t, "asked"))
		f.clock.advance(during)
		touch(t, f.workspace(t, "go"))
		var now Trigger
		waitFor(t, "the turn to end", func() bool {
			now, _ = f.reactor.Get(trigger.ID)
			return !now.busy()
		})
		return now
	}
	if after := turn(20 * time.Second); after.lastRun() != "2026-09-18T10:00:59Z" || !after.LastFiredAt.After(after.LastRun) {
		t.Errorf("the first run left %v, fired at %v", after.LastRun, after.LastFiredAt)
	}

	f.runner.mu.Lock()
	f.runner.unfinished = true
	f.runner.mu.Unlock()
	if after := turn(0); after.lastRun() != "2026-09-18T10:00:59Z" || !after.Broke {
		t.Errorf("a task that broke off left %v, broke %v", after.LastRun, after.Broke)
	}
	f.runner.mu.Lock()
	f.runner.unfinished, f.runner.commandErr = false, errors.New("no coder")
	f.runner.mu.Unlock()
	if after := turn(0); after.lastRun() != "2026-09-18T10:00:59Z" {
		t.Errorf("a task that never started left %v", after.LastRun)
	}
	f.runner.mu.Lock()
	f.runner.commandErr = nil
	f.runner.mu.Unlock()

	for _, body := range []string{"true", "exit 3"} {
		f.edit(t, trigger.ID, TriggerSpec{Condition: scripted(slow + body), ConditionSet: true})
		if after := turn(0); after.lastRun() != "2026-09-18T10:00:59Z" {
			t.Errorf("the condition %q left %v", body, after.LastRun)
		}
	}
	f.edit(t, trigger.ID, TriggerSpec{Condition: scripted(slow + "echo found"), ConditionSet: true, Task: "SAY_NOTHING", Name: "Other", NameSet: true})
	if after := turn(0); after.lastRun() != "2026-09-18T10:06:19Z" {
		t.Errorf("a task that said NOTHING left %v", after.LastRun)
	}

	const first = " 2026-09-18T10:00:59Z"
	if got := lastRunsRead(t, waitFile(t, f.workspace(t, "seen"))); got != "-"+strings.Repeat(first, 5) {
		t.Errorf("the conditions read %s", got)
	}
	turns := f.reactionTurns()
	if line := lastRunLine(turns[0].Prompt); line != "" {
		t.Errorf("the first task reads %q", line)
	}
	if line := lastRunLine(turns[len(turns)-1].Prompt); line != "The last successful run of this trigger began at 2026-09-18T10:00:59Z." {
		t.Errorf("the last task reads %q", line)
	}
}

// A script compares the times as text. What appeared once the run began is
// newer than lastRun, in whole seconds as GitHub writes them and in the
// milliseconds of GitLab.
func TestWhatAppearedSinceTheLastRunIsNewerAsText(t *testing.T) {
	second := time.Date(2026, time.December, 25, 10, 0, 0, 0, time.UTC)
	for forge, layout := range map[string]string{"GitHub": "2006-01-02T15:04:05Z", "GitLab": "2006-01-02T15:04:05.000Z"} {
		for _, began := range []time.Duration{0, time.Millisecond, 900 * time.Millisecond, 999 * time.Millisecond} {
			since := Trigger{LastRun: second.Add(began)}.lastRun()
			for _, later := range []time.Duration{0, time.Millisecond, 50 * time.Millisecond, time.Second, time.Hour} {
				if appeared := second.Add(began + later).Format(layout); !(appeared > since) {
					t.Errorf("%s: %s, %v after the run began, is not newer than %s", forge, appeared, later, since)
				}
			}
			if before := second.Add(-2 * time.Second).Format(layout); before > since {
				t.Errorf("%s: %s is newer than %s", forge, before, since)
			}
		}
	}
}

func TestATaskThatIsStoppedLeavesLastRun(t *testing.T) {
	f := newEventFixture(t)
	f.create(t)
	f.runner.block = make(chan struct{})
	trigger := f.trigger(t, TriggerSpec{Event: "coder-news", BatchSet: true, Task: "x"})
	f.reactor.Publish(coderNews("term-a"))
	var run *activeRun
	waitFor(t, "the task to run", func() bool {
		f.svc.mu.Lock()
		defer f.svc.mu.Unlock()
		for _, a := range f.svc.running {
			if a.launched {
				run = a
			}
		}
		return run != nil
	})
	f.svc.kill(run)
	if after := f.waitCalm(t, trigger.ID); !after.LastRun.IsZero() || !after.Broke {
		t.Errorf("a stopped task left %v, broke %v", after.LastRun, after.Broke)
	}
}

func TestEveryKindOfTriggerReadsLastRun(t *testing.T) {
	const want = "The last successful run of this trigger began at 2026-09-18T10:00:00Z."
	for _, global := range []bool{false, true} {
		f := newEventFixture(t)
		f.create(t)
		spec := TriggerSpec{Event: "coder-news", BatchSet: true}
		if global {
			spec.Owner = GlobalOwner
		}
		asked := f.questioned(t, spec, func(TurnRequest) []Event { return says("found") })
		f.ask(t, asked.ID)
		f.ask(t, asked.ID)
		questions, tasks := f.questions()
		if len(questions) != 2 || strings.Contains(questions[0].Prompt, "lastRun") || !strings.Contains(questions[1].Prompt, "\n{\"lastRun\":\"2026-09-18T10:00:00Z\",\"events\":[") {
			t.Errorf("global %v: the AI was asked %+v", global, questions)
		}
		if len(tasks) != 2 || lastRunLine(tasks[0].Prompt) != "" || lastRunLine(tasks[1].Prompt) != want {
			t.Errorf("global %v: the tasks are %+v", global, tasks)
		}
	}

	f := newEventFixture(t)
	f.create(t)
	plain := f.trigger(t, TriggerSpec{Event: "coder-news", BatchSet: true, Task: "x"})
	for i := range 2 {
		f.clock.advance(time.Second)
		f.reactor.Publish(coderNews("term-a"))
		f.waitPushed(t, i+1)
		f.waitCalm(t, plain.ID)
	}
	if turns := f.reactionTurns(); len(turns) != 2 || lastRunLine(turns[0].Prompt) != "" || lastRunLine(turns[1].Prompt) != want {
		t.Errorf("without a condition the tasks are %+v", turns)
	}
}

// crashInTurn is crash in the middle of a coder's turn. The process before
// lives on here and deletes the output of the turn once it read it, so the next
// one reads it under a name of its own.
func (f *eventFixture) crashInTurn(t *testing.T) *eventFixture {
	t.Helper()
	next := f.crash(t)
	for _, rec := range next.svc.runs.List() {
		output := filepath.Join(t.TempDir(), "output")
		if err := os.Link(rec.Output, output); err != nil {
			t.Fatal(err)
		}
		next.svc.runs.Update(rec.ID, func(r *RunRecord) { r.Output = output })
	}
	return next
}

// A restart takes the turn over with the time it began, wherever it stood.
func TestARestartKeepsWhenTheTurnBegan(t *testing.T) {
	const began = "2026-09-18T09:59:59Z"
	settled := func(t *testing.T, next *eventFixture, id string) {
		t.Helper()
		next.svc.Recover()
		next.reactor.Recover()
		next.waitPushed(t, 1)
		if after := next.waitCalm(t, id); after.lastRun() != began {
			t.Errorf("the restart left %v", after.LastRun)
		}
	}
	t.Run("in a script", func(t *testing.T) {
		f := newEventFixture(t)
		f.create(t)
		trigger := f.conditioned(t, TriggerSpec{}, "echo x > runs\nwhile [ ! -e go ]; do sleep 0.02; done\necho found")
		f.reactor.Publish(coderNews("term-1"))
		waitFile(t, f.workspace(t, "runs"))
		next := f.crash(t)
		next.clock.advance(time.Hour)
		touch(t, next.workspace(t, "go"))
		settled(t, next, trigger.ID)
		touch(t, f.workspace(t, "go"))
		f.waitPushed(t, 1)
	})
	t.Run("in an AI", func(t *testing.T) {
		f := newEventFixture(t)
		f.create(t)
		gate := f.holdQuestions()
		trigger := f.questioned(t, TriggerSpec{}, func(TurnRequest) []Event { return says("found") })
		f.reactor.Publish(coderNews("term-1"))
		f.waitAsking(t)
		next := f.crashInTurn(t)
		next.clock.advance(time.Hour)
		close(gate)
		settled(t, next, trigger.ID)
		f.waitPushed(t, 1)
	})
	t.Run("in the task", func(t *testing.T) {
		f := newEventFixture(t)
		f.create(t)
		gate := make(chan struct{})
		f.runner.block = gate
		trigger := f.trigger(t, TriggerSpec{Event: "coder-news", BatchSet: true, Task: "x"})
		f.reactor.Publish(coderNews("term-1"))
		waitFor(t, "the task to run", func() bool {
			now, _ := f.reactor.Get(trigger.ID)
			return now.Turn != nil && now.Turn.Started
		})
		next := f.crashInTurn(t)
		next.clock.advance(time.Hour)
		close(gate)
		settled(t, next, trigger.ID)
		f.waitPushed(t, 1)
	})
}

// A turn the release before left on a trigger has no begin, so its end sets no
// date, and a trigger without one stores none.
func TestATurnOfTheReleaseBeforeSetsNoLastRun(t *testing.T) {
	f := newEventFixture(t)
	f.create(t)
	trigger := f.trigger(t, TriggerSpec{Event: "coder-news", BatchSet: true, Task: "x"})
	f.reactor.triggers.Of(f.owner.ID).Update(trigger.ID, func(s *Trigger) bool {
		s.Turn = &TriggerTurn{MessageID: "0123456789abcdef0123456789abcdef", Events: []CockpitEvent{coderNews("term-a")}}
		s.begin(f.clock.now())
		return true
	})
	next := f.crash(t)
	_ = f.reactor.Remove(trigger.ID, "")
	next.svc.Recover()
	next.waitPushed(t, 1)
	if after := next.waitCalm(t, trigger.ID); !after.LastRun.IsZero() {
		t.Errorf("it left %v", after.LastRun)
	}
	data, err := os.ReadFile(next.reactor.triggers.Of(f.owner.ID).path)
	if err != nil || strings.Contains(string(data), "lastRun") || strings.Contains(string(data), "began") {
		t.Errorf("the file holds %s, %v", data, err)
	}
}
