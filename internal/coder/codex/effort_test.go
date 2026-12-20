package codex

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

// The levels of `codex debug models` on 0.172.0, cut to what is read: each
// model's supported_reasoning_levels, ultra behind max on some, none on
// others, and a hidden model with a level no listed one takes.
const effortCatalog = `{"models":[
{"slug":"gpt-6-sol","visibility":"list","default_reasoning_level":"medium","supported_reasoning_levels":[
 {"effort":"low","description":"Fast responses with lighter reasoning"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"},{"effort":"max"},{"effort":"ultra"}]},
{"slug":"gpt-reserve","visibility":"hide","supported_reasoning_levels":[{"effort":"minimal"},{"effort":"low"}]},
{"slug":"gpt-6-luna","visibility":"list","default_reasoning_level":"medium","supported_reasoning_levels":[
 {"effort":"max"},{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"},{"effort":"high"},{"effort":"Two Words"},{"effort":""}]},
{"slug":"gpt-plain","visibility":"list"}
]}`

func effortCoder(t *testing.T, catalog func() ([]catalogEntry, error)) *Coder {
	t.Helper()
	c := &Coder{modelCache: coder.NewModelList(modelListTTL, func(context.Context) ([]catalogEntry, error) { return catalog() })}
	c.models = coder.NewModelRepository(nil, "codex", codexModelsNote, c.cliModels)
	return c
}

func readCatalog() ([]catalogEntry, error) { return parseCatalog([]byte(effortCatalog)) }

// Every model carries its own levels, least to most, once each and only in
// the shape a level has; the selects offer every level a listed model
// takes, and a hidden model's levels are known all the same.
func TestTheLevelsAreEachModelsOwnOutOfTheCatalog(t *testing.T) {
	c := effortCoder(t, readCatalog)
	if _, err := c.modelCache.Fetch(); err != nil {
		t.Fatal(err)
	}
	listed := map[string][]string{}
	for _, m := range c.models.List() {
		listed[m.Name] = m.Efforts
	}
	if !slices.Equal(listed["gpt-6-sol"], []string{"low", "medium", "high", "xhigh", "max", "ultra"}) ||
		!slices.Equal(listed["gpt-6-luna"], []string{"low", "medium", "high", "xhigh", "max"}) ||
		listed["gpt-plain"] != nil || len(listed) != 3 {
		t.Fatalf("models = %v", listed)
	}
	if got := strings.Join(c.Efforts(), ","); got != "low,medium,high,xhigh,max,ultra" {
		t.Fatalf("efforts = %s", got)
	}
	if levels, ok := coder.EffortsFor(c); !ok || len(levels) != 6 {
		t.Fatalf("codex takes levels, got %v %v", levels, ok)
	}
	if levels, listed, err := c.modelLevels("gpt-reserve"); err != nil || !listed || !slices.Equal(levels, []string{"minimal", "low"}) {
		t.Fatalf("hidden model = %v %v %v", levels, listed, err)
	}
}

// The check says what the model takes, and never that it takes nothing while
// its levels are unknown: a catalog that cannot be read, or one without the
// model.
func TestCheckEffortSaysWhatTheModelTakes(t *testing.T) {
	c := effortCoder(t, readCatalog)
	for _, tc := range []struct {
		model, level, want string
	}{
		{"gpt-6-sol", "ultra", ""},
		{"gpt-6-sol", "", ""},
		{"gpt-reserve", "minimal", ""},
		{"gpt-6-luna", "ultra", "gpt-6-luna takes the effort levels low, medium, high, xhigh, max."},
		{"gpt-6-luna", "none", "gpt-6-luna takes the effort levels low, medium, high, xhigh, max."},
		{"gpt-plain", "high", "gpt-plain takes no effort level."},
		{"", "high", "Codex takes an effort only with a model, each model has its own levels."},
		{"gpt-typed", "high", "codex debug models does not list gpt-typed, so its levels are unknown."},
	} {
		got := ""
		if err := c.CheckEffort(tc.model, tc.level); err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Fatalf("%s at %q: want %q, got %q", tc.model, tc.level, tc.want, got)
		}
	}
	broken := effortCoder(t, func() ([]catalogEntry, error) { return nil, errors.New("offline") })
	if err := broken.CheckEffort("gpt-6-sol", "high"); err == nil || err.Error() != "codex debug models did not answer, so the levels of gpt-6-sol are unknown." {
		t.Fatalf("want an unread catalog named as such, got %v", err)
	}
}

// codex has no effort flag, a level rides as the config value of this one
// process, quoted as TOML, behind the model and before the task; a resume
// carries none.
func TestATerminalTakesItsLevelAsAConfigOverrideAndAResumeNone(t *testing.T) {
	c := effortCoder(t, readCatalog)
	c.runtime = runtime{}
	if _, takes := coder.StartEffortsFor(c); !takes {
		t.Fatal("a codex terminal must start at a level")
	}
	dir := t.TempDir()
	args := argv(t, runtime{}.StartCommand(coder.SessionStart{Workdir: dir, Model: "gpt-6-sol", Effort: "high", Task: "go"}))
	sameArgv(t, args, []string{"codex", "--no-daemon", "-c", trustOverride(dir), "-c", paletteTheme, "-c", bellOn, "-c", bellMethod, "-c", bellAlways,
		"--model=gpt-6-sol", "-c", `model_reasoning_effort="high"`, "--", "go"})
	if plain := argv(t, runtime{}.StartCommand(coder.SessionStart{Workdir: dir, Model: "gpt-6-sol"})); slices.ContainsFunc(plain, func(a string) bool { return strings.Contains(a, "reasoning") }) {
		t.Fatalf("a start without a level carries one: %q", plain)
	}
	if resume := argv(t, runtime{}.ResumeCommand(firstID, dir, true)); slices.ContainsFunc(resume, func(a string) bool { return strings.Contains(a, "reasoning") }) {
		t.Fatalf("a resume carries a level: %q", resume)
	}
}

// A turn carries its level as the same override only for a model the
// catalog lists it for, and is refused before a session exists otherwise; a
// model the catalog lacks is no refusal of the level, the turn fails with
// that sentence.
func TestATurnCarriesItsLevelOnlyForAModelThatListsIt(t *testing.T) {
	r, home, project := assistantRunner(t)
	cockpitRollout(t, home, project)
	r.efforts = effortCoder(t, readCatalog).efforts()
	cmd, err := r.Command(assistant.TurnRequest{SessionID: cockpitID, Resume: true, Workdir: project, Prompt: "hello", Model: "gpt-6-sol", Effort: "ultra"})
	if err != nil {
		t.Fatal(err)
	}
	if got := cmd.Args[len(cmd.Args)-6:]; !slices.Equal(got, []string{"--model=gpt-6-sol", "-c", `model_reasoning_effort="ultra"`, "--", firstID, "hello"}) {
		t.Fatalf("argv ends %q", got)
	}
	cmd, err = r.Command(assistant.TurnRequest{SessionID: cockpitID, Resume: true, Workdir: project, Prompt: "hello", Model: "gpt-6-luna"})
	if err != nil || slices.ContainsFunc(cmd.Args, func(a string) bool { return strings.Contains(a, "reasoning") }) {
		t.Fatalf("a turn without a level carries one: %q %v", cmd.Args, err)
	}

	r.create = func(string, string, string) (string, error) {
		t.Fatal("a refused level created a session")
		return "", nil
	}
	for _, tc := range []struct {
		name, model, effort string
		kind                assistant.RefusalKind
	}{
		{"a level the model lacks", "gpt-6-luna", "ultra", assistant.RefusalUnknownEffort},
		{"a model without levels", "gpt-plain", "low", assistant.RefusalUnknownEffort},
		{"no model at all", "", "high", assistant.RefusalEffortNeedsModel},
	} {
		_, err := r.Command(assistant.TurnRequest{SessionID: cockpitID, Workdir: project, Prompt: "hello", Model: tc.model, Effort: tc.effort})
		var refusal *assistant.Refusal
		if !errors.As(err, &refusal) || refusal.Kind != tc.kind {
			t.Fatalf("%s: want a %s refusal, got %v", tc.name, tc.kind, err)
		}
	}
	_, err = r.Command(assistant.TurnRequest{SessionID: cockpitID, Workdir: project, Prompt: "hello", Model: "gpt-typed", Effort: "high"})
	var refusal *assistant.Refusal
	if err == nil || errors.As(err, &refusal) || err.Error() != "codex debug models does not list gpt-typed, so its levels are unknown." {
		t.Fatalf("want a model the catalog lacks as a plain failure, got %v", err)
	}
	if (&runner{}).CompactsAtEffort() {
		t.Fatal("a compaction passes no level and must not be named at one")
	}
}

// The API's 400 for a level it does not know, which codex passes on
// unchecked, is the answer's refusal of the effort.
func TestALevelTheAPIRefusesIsTheAnswersRefusal(t *testing.T) {
	r, home, project := assistantRunner(t)
	cockpitRollout(t, home, project)
	body := `{\n  \"type\": \"error\",\n  \"error\": {\n    \"type\": \"invalid_request_error\",\n    \"code\": null,\n    \"message\": \"[ReasoningEffortParam] [reasoning.effort] [invalid_enum_value] Invalid value: 'bogus'. Supported values are: 'none', 'minimal', 'low', 'medium', 'high', 'xhigh', and 'max'.\",\n    \"param\": null\n  },\n  \"status\": 400\n}`
	err := failureOf(runTurn(t, r, `{"type":"thread.started","thread_id":"`+firstID+`"}
{"type":"turn.started"}
{"type":"error","message":"`+body+`"}
{"type":"turn.failed","error":{"message":"`+body+`"}}`))
	var refusal *assistant.Refusal
	if !errors.As(err, &refusal) || refusal.Kind != assistant.RefusalUnknownEffort || refusal.Effort != "bogus" {
		t.Fatalf("err = %v, want the refused level named", err)
	}
}
