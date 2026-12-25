package assistant

import (
	"strings"
	"testing"
	"time"
)

type twoCoders struct {
	runner   *fakeRunner
	defaults map[string]ModelDefaults
}

func (c twoCoders) Available() []CoderInfo {
	var out []CoderInfo
	for _, id := range []string{"claude", "codex"} {
		out = append(out, CoderInfo{ID: id, Label: id, Runner: c.runner, Defaults: func() ModelDefaults { return c.defaults[id] }, CheckEffort: fakeCheckEffort})
	}
	return out
}

func newPicksFixture(t *testing.T) (*eventFixture, map[string]ModelDefaults) {
	t.Helper()
	f := newEventFixture(t)
	defaults := map[string]ModelDefaults{
		"claude": {Chat: "chatty", Start: "starter", StartEffort: "high"},
		"codex":  {Chat: "gpt-chat", Trigger: "gpt-small", TriggerEffort: "low"},
	}
	f.svc.coders = twoCoders{runner: f.runner, defaults: defaults}
	return f, defaults
}

func (f *eventFixture) runsOn(t *testing.T, trigger Trigger, n int) TurnRequest {
	t.Helper()
	f.reactor.Publish(coderNews("a"))
	f.waitHistory(t, trigger.ID, n)
	turns := f.reactionTurns()
	return turns[len(turns)-1]
}

func TestAGlobalTriggerRunsOnWhatStandsOnItAlone(t *testing.T) {
	f, defaults := newPicksFixture(t)
	owner := f.create(t)
	if _, err := f.svc.SetModels(owner.ID, ModelChoice{Trigger: "haiku", TriggerSet: true}); err != nil {
		t.Fatal(err)
	}
	trigger := f.global(t, TriggerSpec{By: owner.ID, Event: "coder-news", BatchSet: true})
	if trigger.CoderID != "claude" || trigger.Model != "haiku" || trigger.Effort != "" {
		t.Fatalf("stored %q %q %q, want the assistant's coder and its Triggers model", trigger.CoderID, trigger.Model, trigger.Effort)
	}
	if _, err := f.svc.SetModels(owner.ID, ModelChoice{Trigger: "opus", TriggerSet: true}); err != nil {
		t.Fatal(err)
	}
	defaults["claude"] = ModelDefaults{Chat: "x", Trigger: "y", TriggerEffort: "max", Start: "z", StartEffort: "max"}
	if got := f.runsOn(t, trigger, 1); got.Model != "haiku" || got.Effort != "" {
		t.Errorf("a moved ring and default moved it to %q at %q", got.Model, got.Effort)
	}
	next, changed, err := f.reactor.Edit(trigger.ID, "", TriggerSpec{Model: ModelCLI, ModelSet: true})
	if err != nil || next.Model != ModelCLI || changed != "the CLI's default model" {
		t.Fatalf("the edit stored %q, %q, %v", next.Model, changed, err)
	}
	if got := f.runsOn(t, trigger, 2); got.Model != "" || got.Effort != "" {
		t.Errorf("on the CLI's default it ran on %q at %q", got.Model, got.Effort)
	}
}

func TestAGlobalTriggerFollowsTheChatOfItsMakerAtThatMoment(t *testing.T) {
	f, defaults := newPicksFixture(t)
	defaults["claude"] = ModelDefaults{Start: "starter"}
	owner := f.create(t)
	if trigger := f.global(t, TriggerSpec{By: owner.ID, Event: "coder-news"}); trigger.Model != "starter" {
		t.Errorf("stored %q, want what the assistant's triggers run on", trigger.Model)
	}
	delete(defaults, "claude")
	if trigger := f.global(t, TriggerSpec{By: owner.ID, Event: "coder-news"}); trigger.Model != ModelCLI {
		t.Errorf("stored %q, want the CLI's default by its name", trigger.Model)
	}
}

func TestAGlobalTriggerMadeByAReactionTakesThatTriggersPicks(t *testing.T) {
	f, _ := newPicksFixture(t)
	first := f.global(t, TriggerSpec{Event: "coder-news", CoderID: "codex", CoderSet: true, Model: "gpt-own", ModelSet: true})
	if next := f.global(t, TriggerSpec{By: first.ID, Event: "coder-news"}); next.CoderID != "codex" || next.Model != "gpt-own" {
		t.Errorf("stored %q %q", next.CoderID, next.Model)
	}
}

func TestAnotherCoderNeedsItsModel(t *testing.T) {
	f, _ := newPicksFixture(t)
	owner := f.create(t)
	other := TriggerSpec{Owner: GlobalOwner, By: owner.ID, Event: "coder-news", Task: "x", CoderID: "codex", CoderSet: true}
	if _, err := f.reactor.Add(other); err == nil || !strings.Contains(err.Error(), "model-list codex") {
		t.Errorf("another coder without a model was answered %v", err)
	}
	other.Model, other.ModelSet = "gpt-own", true
	if made, err := f.reactor.Add(other); err != nil || made.CoderID != "codex" || made.Model != "gpt-own" {
		t.Errorf("another coder with a model stored %q %q, %v", made.CoderID, made.Model, err)
	}
	trigger := f.global(t, TriggerSpec{By: owner.ID, Event: "coder-news", CoderID: "claude", CoderSet: true, Effort: "low", EffortSet: true})
	for want, spec := range map[string]TriggerSpec{
		"model-list codex": {CoderID: "codex", CoderSet: true},
		"needs a coder":    {CoderSet: true},
		"needs a model":    {ModelSet: true},
		`No coder "nope"`:  {CoderID: "nope", CoderSet: true, Model: "x", ModelSet: true},
	} {
		if _, _, err := f.reactor.Edit(trigger.ID, "", spec); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v was answered %v, want %q", spec, err, want)
		}
	}
	if got, _ := f.reactor.Get(trigger.ID); got.CoderID != "claude" || got.Model != "chatty" || got.Effort != "low" {
		t.Errorf("a refused edit left %q %q %q", got.CoderID, got.Model, got.Effort)
	}
	next, changed, err := f.reactor.Edit(trigger.ID, "", TriggerSpec{CoderID: "codex", CoderSet: true, Model: "gpt-own", ModelSet: true})
	if err != nil || next.CoderID != "codex" || next.Model != "gpt-own" || next.Effort != "" || changed != "coder codex, model gpt-own, the CLI's level" {
		t.Errorf("the edit stored %q %q %q, %q, %v", next.CoderID, next.Model, next.Effort, changed, err)
	}
	if next, _, err = f.reactor.Edit(trigger.ID, "", TriggerSpec{Task: "y"}); err != nil || next.Model != "gpt-own" {
		t.Errorf("an edit of the task left %q, %v", next.Model, err)
	}
}

func TestAStartStoresWhatAnEarlierBuildsGlobalTriggersRanOn(t *testing.T) {
	f, defaults := newPicksFixture(t)
	save := func(id, coder, model, effort string) {
		f.reactor.triggers.Of(GlobalOwner).Save(Trigger{ID: id, Source: EventCoder, Kind: CoderKindNews, Task: "x", CoderID: coder, Model: model, Effort: effort, State: TriggerStanding, CreatedAt: time.Now()})
	}
	save("bare", "", "", "")
	save("coder", "claude", "", "")
	save("model", "", "gpt-own", "")
	save("effort", "codex", "", "high")
	save("gone", "opencode", "", "")
	save("whole", "claude", "opus", "")
	onCodex := func([]CoderInfo) string { return "codex" }
	f.reactor.StoreGlobalPicks(onCodex)
	defaults["codex"], defaults["claude"] = ModelDefaults{}, ModelDefaults{}
	f.reactor.StoreGlobalPicks(onCodex)
	for id, want := range map[string]string{
		"bare":   "codex gpt-small low",
		"coder":  "claude chatty ",
		"model":  "codex gpt-own ",
		"effort": "codex gpt-small high",
		"gone":   "opencode  ",
		"whole":  "claude opus ",
	} {
		got, _ := f.reactor.Get(id)
		if have := got.CoderID + " " + got.Model + " " + got.Effort; have != want {
			t.Errorf("%s carries %q, want %q", id, have, want)
		}
	}
}
