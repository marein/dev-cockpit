package assistant

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/detach"
)

var regexpUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (f *eventFixture) global(t *testing.T, spec TriggerSpec) Trigger {
	t.Helper()
	spec.Owner = GlobalOwner
	if spec.Task == "" {
		spec.Task = "say so"
	}
	if spec.CoderID == "" && spec.By == "" {
		spec.CoderID, spec.CoderSet, spec.Model, spec.ModelSet = "claude", true, ModelCLI, true
	}
	trigger, err := f.reactor.Add(spec)
	if err != nil {
		t.Fatalf("global trigger: %v", err)
	}
	return trigger
}

func (f *eventFixture) waitHistory(t *testing.T, id string, want int) []Message {
	t.Helper()
	var kept []Message
	waitFor(t, "the answer in the history", func() bool {
		kept = f.reactor.History(id)
		trigger, _ := f.reactor.Get(id)
		return len(kept) >= want && !trigger.Reacting()
	})
	return kept
}

func (f *eventFixture) waitCalm(t *testing.T, id string) Trigger {
	t.Helper()
	var trigger Trigger
	waitFor(t, "the reaction to end", func() bool {
		trigger, _ = f.reactor.Get(id)
		return trigger.Fired > 0 && !trigger.Reacting()
	})
	return trigger
}

func coderNews(terminal string) CockpitEvent {
	return CockpitEvent{Source: EventCoder, Kind: CoderKindEnded, Target: terminal, Headline: "Coder ended its turn: " + terminal}
}

func TestAGlobalTriggerFiresOnTheJobsOfEveryAssistant(t *testing.T) {
	f := newEventFixture(t)
	rung := make(chan string, 8)
	f.svc.OnTriggerAnswer(func(trigger, message string) { rung <- trigger + " " + message })
	first, second := f.create(t), f.create(t)
	trigger := f.global(t, TriggerSpec{Event: "job-done", Name: "Watch jobs", NameSet: true, BatchSet: true})

	for i, owner := range []Instance{first, second} {
		ev := f.jobDone(fmt.Sprint("job", i))
		ev.Owner = owner.ID
		f.clock.advance(time.Second)
		f.reactor.Publish(ev)
		f.waitHistory(t, trigger.ID, i+1)
	}

	kept := f.reactor.History(trigger.ID)
	if len(kept) != 2 {
		t.Fatalf("the history holds %d answers, want 2", len(kept))
	}
	m := kept[0]
	if m.Content != "event answer" || m.State != StateComplete || !m.Auto || m.CreatedAt.IsZero() ||
		m.Origin == nil || m.Origin.Headline != "Watch jobs" || m.Origin.Event != "Job done: job0" {
		t.Errorf("the answer is kept as %+v with the origin %+v", m, m.Origin)
	}
	if got := <-rung; got != trigger.ID+" "+m.ID {
		t.Errorf("rang %q, want the trigger and its answer", got)
	}
	for _, owner := range []Instance{first, second} {
		if c, _ := f.svc.Get(owner.ID); len(c.Messages) != 0 {
			t.Errorf("a thread of an assistant holds %d messages, want none", len(c.Messages))
		}
	}
	select {
	case id := <-f.news:
		t.Errorf("the assistant %s rang for a global trigger", id)
	default:
	}
}

func TestAGlobalTriggerFiresWithoutAnyAssistant(t *testing.T) {
	f := newEventFixture(t)
	news := f.global(t, TriggerSpec{Event: "coder-news", BatchSet: true})
	cron := f.global(t, TriggerSpec{Event: "cron", Spec: "0 11 * * *", Timezone: "UTC"})
	forge := f.global(t, TriggerSpec{Event: "forge-pipeline-failed", Project: "demo", BatchSet: true})
	compose := f.global(t, TriggerSpec{Event: "compose-done", BatchSet: true})

	f.reactor.Publish(coderNews("term-a"))
	f.reactor.Publish(CockpitEvent{ID: "p1", Source: EventForge, Kind: PipelineKindFailed, Project: "demo", Branch: "x", Headline: "Pipeline failed"})
	f.reactor.Publish(CockpitEvent{ID: "c1", Source: EventCompose, Kind: ComposeKindDone, Owner: "somebody-else", Headline: "Compose done"})
	f.clock.advance(2 * time.Hour)
	f.reactor.Tick()
	for _, trigger := range []Trigger{news, cron, forge, compose} {
		if kept := f.waitHistory(t, trigger.ID, 1); len(kept) != 1 {
			t.Errorf("%s kept %d answers, want 1", trigger.Source, len(kept))
		}
	}
}

func TestAGlobalTriggersReactionRunsInItsOwnDirectory(t *testing.T) {
	f := newEventFixture(t)
	a := f.global(t, TriggerSpec{Event: "coder-news", BatchSet: true})
	b := f.global(t, TriggerSpec{Event: "coder-news", BatchSet: true})
	f.reactor.Publish(coderNews("term-a"))
	f.waitHistory(t, a.ID, 1)
	f.waitHistory(t, b.ID, 1)

	dirs := map[string]bool{}
	for _, req := range f.reactionTurns() {
		if !req.Global || (req.Instance != a.ID && req.Instance != b.ID) || !strings.Contains(req.Workdir, req.Instance) {
			t.Errorf("a reaction ran as %q in %s", req.Instance, req.Workdir)
		}
		if strings.Contains(req.Prompt, "your thread") || !strings.Contains(req.Prompt, "history") {
			t.Errorf("the prompt speaks of a thread:\n%s", req.Prompt)
		}
		if !strings.Contains(req.Prompt, "starts with the result. The first line is the result in one plain sentence, no heading and no table, unless the task sets another form. Do not announce") {
			t.Errorf("the prompt does not say what the first line is:\n%s", req.Prompt)
		}
		dirs[req.Workdir] = true
	}
	if len(dirs) != 2 {
		t.Errorf("two triggers ran in %d directories", len(dirs))
	}
	if !regexpUUID.MatchString(a.ID) {
		t.Errorf("the trigger's directory is named %q, want a UUID", a.ID)
	}
}

func TestAQuietReactionOfAGlobalTriggerKeepsAndRingsNothing(t *testing.T) {
	f := newEventFixture(t)
	rung := make(chan string, 8)
	f.svc.OnTriggerAnswer(func(trigger, _ string) { rung <- trigger })
	trigger := f.global(t, TriggerSpec{Event: "coder-news", Task: "SAY_NOTHING", BatchSet: true})
	f.reactor.Publish(coderNews("term-a"))
	after := f.waitCalm(t, trigger.ID)
	if kept := f.reactor.History(trigger.ID); len(kept) != 0 || len(rung) != 0 {
		t.Errorf("NOTHING kept %d answers and rang %d times", len(kept), len(rung))
	}
	if !strings.Contains(after.Note, "nothing to do") {
		t.Errorf("the note says %q", after.Note)
	}
}

func TestABrokenReactionOfAGlobalTriggerIsKeptWithItsReason(t *testing.T) {
	runner := &fakeRunner{answer: func(TurnRequest) []Event {
		return []Event{{Kind: EventDelta, Text: "half an answer"}, {Kind: EventError, Err: UnknownModel("nope")}}
	}}
	f := newEventFixtureIn(t, t.TempDir(), runner)
	trigger := f.global(t, TriggerSpec{Event: "coder-news", Model: "nope", ModelSet: true, BatchSet: true})
	f.reactor.Publish(coderNews("term-a"))
	m := f.waitHistory(t, trigger.ID, 1)[0]
	if m.State != StateFailed || m.Content != "half an answer" || !strings.Contains(m.Error, "on the trigger") {
		t.Errorf("kept %q in state %s with %q", m.Content, m.State, m.Error)
	}
	if after, _ := f.reactor.Get(trigger.ID); !after.Broke {
		t.Error("the trigger does not say its reaction broke off")
	}
}

func TestTheHistoryKeepsTheLastFiftyAnswers(t *testing.T) {
	f := newEventFixture(t)
	trigger := f.global(t, TriggerSpec{Event: "coder-news"})
	for i := range maxHistoryAnswers + 3 {
		if _, _, err := f.reactor.history.add(trigger.ID, Message{ID: fmt.Sprint("m", i)}); err != nil {
			t.Fatal(err)
		}
	}
	standing, fresh, _ := f.reactor.history.add(trigger.ID, Message{ID: "m10", Content: "twice"})
	kept := f.reactor.History(trigger.ID)
	if fresh || standing.Content != "" || len(kept) != 50 || kept[0].ID != "m3" || kept[49].ID != "m52" {
		t.Errorf("kept %d answers from %s to %s, a second copy was new: %v", len(kept), kept[0].ID, kept[len(kept)-1].ID, fresh)
	}
	for i := range maxHistoryAnswers + 2 {
		if _, _, err := f.reactor.history.add(trigger.ID, Message{ID: fmt.Sprint("n", i), Role: RoleCockpit, Note: &Note{}}); err != nil {
			t.Fatal(err)
		}
	}
	if kept = f.reactor.History(trigger.ID); len(kept) != 100 || kept[0].ID != "m3" || kept[50].ID != "n2" {
		t.Errorf("with notes it kept %d entries, the oldest %s and %s", len(kept), kept[0].ID, kept[50].ID)
	}
}

func TestEveryAssistantReachesAGlobalTriggerAndNoOthers(t *testing.T) {
	f := newEventFixture(t)
	mine := f.create(t)
	other := f.create(t)
	own, err := f.reactor.Add(TriggerSpec{Owner: other.ID, Event: "job-done", Task: "x"})
	if err != nil {
		t.Fatal(err)
	}
	trigger := f.global(t, TriggerSpec{Event: "coder-news"})

	if got := f.reactor.List(); len(got) != 1 || got[0].ID != own.ID {
		t.Errorf("the assistants' list holds %d triggers, want the one of an assistant", len(got))
	}
	if got := f.reactor.ListOf(other.ID); len(got) != 1 {
		t.Errorf("an assistant's list holds %d triggers", len(got))
	}
	if got := f.reactor.ListGlobal(); len(got) != 1 || got[0].ID != trigger.ID || !got[0].Global() {
		t.Errorf("the global list is %+v", got)
	}
	if _, _, err := f.reactor.Edit(own.ID, mine.ID, TriggerSpec{Task: "y"}); err == nil {
		t.Error("an assistant changed another one's trigger")
	}
	if err := f.reactor.Remove(own.ID, mine.ID); err == nil {
		t.Error("an assistant removed another one's trigger")
	}
	if next, changed, err := f.reactor.Edit(trigger.ID, mine.ID, TriggerSpec{Task: "y"}); err != nil || next.Task != "y" || changed != "task" {
		t.Errorf("the edit of a global trigger answered %q, %v", changed, err)
	}
	if err := f.reactor.Remove(trigger.ID, other.ID); err != nil {
		t.Errorf("the removal of a global trigger: %v", err)
	}
}

func TestDeletingAGlobalTriggerEndsItsReactionAndTakesItsDirectory(t *testing.T) {
	runner := &fakeRunner{answer: eventAnswer, block: make(chan struct{})}
	f := newEventFixtureIn(t, t.TempDir(), runner)
	trigger := f.global(t, TriggerSpec{Event: "coder-news", BatchSet: true})
	f.reactor.Publish(coderNews("term-a"))
	var run *activeRun
	waitFor(t, "the reaction to run", func() bool {
		f.svc.mu.Lock()
		defer f.svc.mu.Unlock()
		for _, a := range f.svc.running {
			run = a
		}
		return run != nil
	})
	dir := f.store.TriggerDir(trigger.ID)
	if _, _, err := f.reactor.history.add(trigger.ID, Message{ID: "old"}); err != nil {
		t.Fatal(err)
	}
	if err := f.reactor.Remove(trigger.ID, ""); err != nil {
		t.Fatal(err)
	}
	if detach.Alive(run.rec.PID, run.rec.Lock) {
		t.Error("the reaction of a deleted trigger still runs")
	}
	time.Sleep(50 * time.Millisecond)
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the directory of the deleted trigger stands: %v", err)
	}
	if len(f.svc.runs.List()) != 0 {
		t.Error("the register still holds the reaction")
	}
}

func TestAGlobalTriggerDeletedBeforeItsTurnStartsRunsNothing(t *testing.T) {
	f := newEventFixture(t)
	f.svc.slots.limit = func() int { return 1 }
	f.svc.slots.take()
	trigger := f.global(t, TriggerSpec{Event: "coder-news", BatchSet: true})
	f.reactor.Publish(coderNews("term-a"))
	if err := f.reactor.Remove(trigger.ID, ""); err != nil {
		t.Fatal(err)
	}
	f.svc.slots.release()
	f.svc.slots.take()
	f.svc.slots.release()
	time.Sleep(50 * time.Millisecond)
	if n := len(f.reactionTurns()); n != 0 {
		t.Errorf("%d reactions of a deleted trigger ran", n)
	}
	if _, err := os.Stat(f.store.TriggerDir(trigger.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the directory came back: %v", err)
	}
}

func TestAGlobalTriggerDeletedWhileItsTurnLaunchesLeavesNothing(t *testing.T) {
	runner := &fakeRunner{answer: eventAnswer, block: make(chan struct{}), commandGate: make(chan struct{})}
	f := newEventFixtureIn(t, t.TempDir(), runner)
	trigger := f.global(t, TriggerSpec{Event: "coder-news", BatchSet: true})
	f.reactor.Publish(coderNews("term-a"))
	waitFor(t, "the launch", func() bool { return len(runner.turns()) == 1 })
	if err := f.reactor.Remove(trigger.ID, ""); err != nil {
		t.Fatal(err)
	}
	close(runner.commandGate)
	waitFor(t, "the launched turn to end", func() bool {
		f.svc.mu.Lock()
		defer f.svc.mu.Unlock()
		_, err := os.Stat(f.store.TriggerDir(trigger.ID))
		return len(f.svc.running) == 0 && len(f.svc.runs.List()) == 0 && errors.Is(err, os.ErrNotExist)
	})
	waitFor(t, "the reaction to let go of its files", func() bool {
		f.svc.slots.mu.Lock()
		defer f.svc.slots.mu.Unlock()
		return f.svc.slots.taken == 0
	})
}

func TestDeletingAnAssistantLeavesGlobalTriggersStanding(t *testing.T) {
	f := newEventFixture(t)
	owner := f.create(t)
	trigger := f.global(t, TriggerSpec{Event: "coder-news", BatchSet: true})
	if err := f.svc.Delete(owner.ID); err != nil {
		t.Fatal(err)
	}
	f.reactor.Publish(coderNews("term-a"))
	f.waitHistory(t, trigger.ID, 1)
}

func TestARestartHandsAGlobalTriggerTheEndsItMissed(t *testing.T) {
	f := newEventFixture(t)
	first := f.create(t)
	f.steerJob(t, "one")
	second := f.create(t)
	f.steerJob(t, "two")
	trigger := f.global(t, TriggerSpec{Event: "job-closed"})
	f.closeJob(t, "two")
	f.owner = first
	f.closeJob(t, "one")
	f.owner = second

	for range 2 {
		f = newEventFixtureIn(t, f.dir, f.runner)
		f.clock.advance(2 * time.Minute)
		f.reactor.Recover()
	}
	got, _ := f.reactor.Get(trigger.ID)
	if got.Fired != 0 {
		f.waitCalm(t, trigger.ID)
	}
	if got.Held() != 2 || len(got.Ends) != 2 {
		t.Fatalf("the window holds %d events and the account %d ends, want both jobs once", got.Held(), len(got.Ends))
	}
	owners := map[string]bool{got.Ends[0].Owner: true, got.Ends[1].Owner: true}
	if !owners[first.ID] || !owners[second.ID] {
		t.Errorf("the ends name %v", owners)
	}
}

func TestAnUnreadableJobStoreLetsNoEndOfAGlobalTriggerGo(t *testing.T) {
	f := newEventFixture(t)
	first := f.create(t)
	f.steerJob(t, "one")
	f.closeJob(t, "one")
	second := f.create(t)
	f.steerJob(t, "two")
	f.closeJob(t, "two")
	third := f.create(t)
	f.steerJob(t, "three")
	f.closeJob(t, "three")
	trigger := f.global(t, TriggerSpec{Event: "job-closed"})
	for i, owner := range []Instance{first, second, third} {
		job, _ := f.reactor.jobs.Of(owner.ID).Get([]string{"term-one", "term-two", "term-three"}[i])
		ev, _ := jobEvent(job)
		f.reactor.take(trigger, ev)
	}
	if err := os.Remove(filepath.Join(f.store.InstanceDir(first.ID), jobsFileName)); err != nil {
		t.Fatal(err)
	}
	f.reactor.jobs.Of(second.ID).Delete("term-two")
	f.reactor.jobs.Of(second.ID).Save(Job{Terminal: "term-four", State: JobSteering})
	if err := f.svc.Delete(third.ID); err != nil {
		t.Fatal(err)
	}
	f.reactor.mu.Lock()
	f.reactor.settle(GlobalOwner, time.Time{})
	f.reactor.mu.Unlock()
	got, _ := f.reactor.Get(trigger.ID)
	if len(got.Ends) != 1 || got.Ends[0].Owner != first.ID {
		t.Errorf("the account holds %+v, want the end of the store that read empty alone", got.Ends)
	}
}

func TestARestartPicksUpARunningReactionOfAGlobalTrigger(t *testing.T) {
	runner := &fakeRunner{answer: eventAnswer, block: make(chan struct{})}
	f := newEventFixtureIn(t, t.TempDir(), runner)
	trigger := f.global(t, TriggerSpec{Event: "coder-news", BatchSet: true})
	f.reactor.Publish(coderNews("term-a"))
	waitFor(t, "the turn in the register", func() bool {
		got, _ := f.reactor.Get(trigger.ID)
		return got.Turn != nil && got.Turn.Started
	})
	next := newEventFixtureIn(t, f.dir, runner)
	next.svc.Recover()
	next.reactor.Recover()
	close(runner.block)
	kept := next.waitHistory(t, trigger.ID, 1)
	time.Sleep(50 * time.Millisecond)
	if kept = next.reactor.History(trigger.ID); len(kept) != 1 || kept[0].Content != "event answer" {
		t.Errorf("the restart kept %+v", kept)
	}
}

func TestARestartStartsTheWaitingTurnOfAGlobalTrigger(t *testing.T) {
	f := newEventFixture(t)
	f.svc.slots.limit = func() int { return 1 }
	f.svc.slots.take()
	trigger := f.global(t, TriggerSpec{Event: "coder-news", BatchSet: true})
	f.reactor.Publish(coderNews("term-a"))
	next := newEventFixtureIn(t, f.dir, f.runner)
	next.svc.Recover()
	next.reactor.Recover()
	next.waitHistory(t, trigger.ID, 1)
}

func TestARestartKillsTheReactionOfAGoneGlobalTrigger(t *testing.T) {
	runner := &fakeRunner{answer: eventAnswer, block: make(chan struct{})}
	f := newEventFixtureIn(t, t.TempDir(), runner)
	trigger := f.global(t, TriggerSpec{Event: "coder-news", BatchSet: true})
	f.reactor.Publish(coderNews("term-a"))
	waitFor(t, "the turn in the register", func() bool { return len(f.svc.runs.List()) == 1 })
	f.reactor.triggers.Of(GlobalOwner).Delete(trigger.ID)
	next := newEventFixtureIn(t, f.dir, runner)
	next.svc.Recover()
	waitFor(t, "the orphan to end", func() bool { return len(next.svc.runs.List()) == 0 })
	waitFor(t, "the directory to go", func() bool {
		_, err := os.Stat(next.store.TriggerDir(trigger.ID))
		return errors.Is(err, os.ErrNotExist)
	})
}

func TestAGlobalTriggerWithoutATerminalLeftIsSpentAndKept(t *testing.T) {
	f := newEventFixture(t)
	trigger := f.global(t, TriggerSpec{Event: "coder-news", Targets: targets("term-a"), BatchSet: true})
	if dropped := f.reactor.TerminalGone("term-a", "a", "demo"); len(dropped) != 0 {
		t.Errorf("%d triggers are named as dropped", len(dropped))
	}
	f.waitHistory(t, trigger.ID, 1)
	waitFor(t, "the trigger to be spent", func() bool {
		got, ok := f.reactor.Get(trigger.ID)
		return ok && got.State == TriggerDone
	})
}

func TestAGlobalJobTriggerTakesTheTerminalOfAnyAssistant(t *testing.T) {
	f := newEventFixture(t)
	f.create(t)
	f.steerJob(t, "one")
	f.create(t)
	f.steerJob(t, "two")
	f.closeJob(t, "two")
	trigger := f.global(t, TriggerSpec{Event: "job-closed", Targets: targets("term-one", "term-two"), All: true})
	got, _ := f.reactor.Get(trigger.ID)
	if got.Targets[0].Name != "one" || got.Targets[0].Met || !got.Targets[1].Met {
		t.Errorf("the barrier stands as %+v", got.Targets)
	}
	_, err := f.reactor.Add(TriggerSpec{Owner: GlobalOwner, Event: "job-done", Task: "x", CoderID: "claude", CoderSet: true, Model: ModelCLI, ModelSet: true, Targets: targets("term-none")})
	if err == nil || strings.Contains(err.Error(), "yours") {
		t.Errorf("a terminal without a job was answered %v", err)
	}
}

func TestAPickTheCoderDoesNotTakeIsRefused(t *testing.T) {
	f := newEventFixture(t)
	owner := f.create(t)
	for want, spec := range map[string]TriggerSpec{
		"No coder":             {Owner: GlobalOwner, CoderID: "nope", CoderSet: true},
		"Only a global":        {Owner: owner.ID, CoderID: "claude", CoderSet: true},
		"The effort is one of": {Owner: GlobalOwner, By: owner.ID, Effort: "absurd", EffortSet: true},
		"A model name cannot":  {Owner: GlobalOwner, By: owner.ID, Model: "-x", ModelSet: true},
		"needs a coder":        {Owner: GlobalOwner, Model: "opus", ModelSet: true},
		"needs a model":        {Owner: GlobalOwner, CoderID: "claude", CoderSet: true},
	} {
		spec.Event, spec.Task = "coder-news", "x"
		if _, err := f.reactor.Add(spec); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v was answered %v, want %q", spec, err, want)
		}
	}
	if n := len(f.reactor.ListGlobal()); n != 0 {
		t.Errorf("%d refused triggers stand", n)
	}
}

func TestTheDirectoryOfAGlobalTriggerCarriesItsFilesAndItsWrapper(t *testing.T) {
	dir := t.TempDir()
	runner := &fakeRunner{answer: eventAnswer}
	runner.dir = t.TempDir()
	svc, workspace, err := New(dir, fakeCoders{runner: runner}, Cockpit{Executable: "/opt/dev-cockpit", StateDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { quiesce(t, svc, nil) })
	if _, err := workspace.SaveMemory("", "A fact", "The user likes tea."); err != nil {
		t.Fatal(err)
	}
	trigger, err := svc.Events().Add(TriggerSpec{Owner: GlobalOwner, Event: "coder-news", Task: "x", CoderID: "claude", CoderSet: true, Model: ModelCLI, ModelSet: true, BatchSet: true})
	if err != nil {
		t.Fatal(err)
	}
	home := workspace.TriggerDir(trigger.ID)
	folder := workspace.TriggerFiles(trigger.ID).FolderPath()
	if entries, err := os.ReadDir(home); err != nil || len(entries) != 1 || folder != filepath.Join(home, "trigger-files") {
		t.Fatalf("before the first run the workspace holds %v, %v, its folder is %s", entries, err, folder)
	}
	fire := func(n int) {
		svc.Events().Publish(coderNews("a"))
		waitFor(t, "the answer", func() bool { return len(svc.Events().History(trigger.ID)) == n })
	}
	fire(1)
	kept := filepath.Join(home, "seen.txt")
	if err := os.WriteFile(kept, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	fire(2)
	if _, err := os.Stat(kept); err != nil {
		t.Errorf("a file of the run before is gone: %v", err)
	}
	wrapper, _ := os.ReadFile(filepath.Join(home, wrapperFileName))
	if !strings.Contains(string(wrapper), "--as '"+trigger.ID+"'") && !strings.Contains(string(wrapper), trigger.ID) {
		t.Errorf("the wrapper does not carry the trigger's id:\n%s", wrapper)
	}
	for _, name := range instructionFiles {
		text, _ := os.ReadFile(filepath.Join(home, name))
		if strings.Contains(string(text), "The user likes tea.") || strings.Contains(strings.ToLower(string(text)), "memory") || !strings.Contains(string(text), home) || strings.Contains(string(text), "coder-steer") || !strings.Contains(string(text), "The files for your task are in `trigger-files/`. Write your own files there too.") || strings.Contains(string(text), "assistant-files") {
			t.Errorf("%s reads:\n%s", name, text)
		}
	}
	if assistantID, id := workspace.WorkdirOwner(home); assistantID != "" || id != trigger.ID {
		t.Errorf("the directory belongs to assistant %q, trigger %q", assistantID, id)
	}

	stray := filepath.Join(filepath.Dir(filepath.Dir(home)), "11111111-1111-4111-8111-111111111111")
	if err := os.MkdirAll(stray, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := New(dir, fakeCoders{runner: runner}, Cockpit{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stray); !errors.Is(err, os.ErrNotExist) {
		t.Error("a directory no trigger owns survived the start")
	}
	if _, err := os.Stat(kept); err != nil {
		t.Errorf("the start took the files of a standing trigger: %v", err)
	}
}

func TestAGlobalTriggerNeedsItsWorkspace(t *testing.T) {
	f := newEventFixture(t)
	trigger := f.global(t, TriggerSpec{Event: "coder-news"})
	home := f.store.TriggerDir(trigger.ID)
	if err := os.RemoveAll(home); err != nil {
		t.Fatal(err)
	}
	if err := f.reactor.EnsureWorkdir(trigger.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, workspaceDirName)); err != nil {
		t.Errorf("a trigger from before got no workspace: %v", err)
	}
	if err := f.reactor.Remove(trigger.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.reactor.EnsureWorkdir(trigger.ID); err == nil {
		t.Error("a deleted trigger got a workspace")
	}
	if _, err := os.Stat(home); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the directory of a deleted trigger is back: %v", err)
	}

	f.svc.workdirs.(*fakeWorkdirs).missing = true
	if _, err := f.reactor.Add(TriggerSpec{Owner: GlobalOwner, Event: "coder-news", Task: "x", CoderID: "claude", CoderSet: true, Model: ModelCLI, ModelSet: true}); err == nil || len(f.reactor.ListGlobal()) != 0 {
		t.Errorf("without a workspace %d triggers stand, %v", len(f.reactor.ListGlobal()), err)
	}
}

func TestAnUnreadableListTakesNoDirectoryOfAGlobalTrigger(t *testing.T) {
	for name, damage := range map[string]func(string) error{
		"gone":    os.Remove,
		"empty":   func(path string) error { return os.WriteFile(path, nil, 0o600) },
		"corrupt": func(path string) error { return os.WriteFile(path, []byte("[{"), 0o600) },
	} {
		t.Run(name, func(t *testing.T) {
			runner := &fakeRunner{answer: eventAnswer, block: make(chan struct{})}
			f := newEventFixtureIn(t, t.TempDir(), runner)
			trigger := f.global(t, TriggerSpec{Event: "coder-news", BatchSet: true})
			f.reactor.Publish(coderNews("term-a"))
			waitFor(t, "the turn in the register", func() bool {
				got, _ := f.reactor.Get(trigger.ID)
				return got.Turn != nil && got.Turn.Started
			})
			if err := damage(filepath.Join(f.store.triggersDir(), triggersFileName)); err != nil {
				t.Fatal(err)
			}
			next := newEventFixtureIn(t, f.dir, runner)
			next.svc.Recover()
			close(runner.block)
			waitFor(t, "the reaction to end", func() bool { return len(next.svc.runs.List()) == 0 && len(f.svc.runs.List()) == 0 })
			waitFor(t, "its answer", func() bool { return len(next.reactor.History(trigger.ID)) == 1 })
			if _, err := os.Stat(filepath.Join(f.store.TriggerDir(trigger.ID), workspaceDirName)); err != nil {
				t.Errorf("the directory went with the list: %v", err)
			}
		})
	}
}
