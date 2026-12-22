package opencode

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

func entryNames(entries []modelEntry) []string {
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name)
	}
	return names
}

func listedVariants(entries ...modelEntry) func(string) ([]string, bool, error) {
	return func(model string) ([]string, bool, error) {
		for _, entry := range entries {
			if entry.Name == model {
				return entry.Variants, true, nil
			}
		}
		return nil, false, nil
	}
}

func unreadList(string) ([]string, bool, error) { return nil, false, errors.New("no answer") }

var effortModels = []modelEntry{
	{Name: "opencode/beam-free", Variants: []string{"low", "medium", "high", "xhigh", "max"}},
	{Name: "opencode/big-pickle"},
	{Name: "github-copilot/gpt-5.4", Variants: []string{"none", "low", "medium", "high", "xhigh"}},
	{Name: "opencode/muse", Variants: []string{"minimal", "low", "turbo"}},
}

// The levels a coder offers are every variant a listed model names, ordered
// the way the CLIs order theirs and a provider's own word behind them.
func TestTheLevelsAreEveryVariantOfTheList(t *testing.T) {
	c := &Coder{modelCache: coder.NewModelList(modelListTTL, func(context.Context) ([]modelEntry, error) { return effortModels, nil })}
	if _, err := c.modelCache.Fetch(); err != nil {
		t.Fatal(err)
	}
	got := c.Efforts()
	want := []string{"none", "minimal", "low", "medium", "high", "xhigh", "max", "turbo"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
	if got := (&Coder{}).Efforts(); got != nil {
		t.Fatalf("want no levels from a coder without a list, got %v", got)
	}
}

// A check of a level waits for a list that never came back, and looks a
// model the cached list does not hold up in a fresh one, instead of refusing
// a level only because nobody had asked yet or the cache is behind; a list
// that cannot be read says so.
func TestTheVariantsOfAModelTheCacheLacksAreFetchedAndWaitedOn(t *testing.T) {
	var runs atomic.Int32
	c := &Coder{modelCache: coder.NewModelList(modelListTTL, func(context.Context) ([]modelEntry, error) {
		runs.Add(1)
		return effortModels, nil
	})}
	levels, listed, err := c.modelVariants("opencode/beam-free")
	if err != nil || !listed || !reflect.DeepEqual(levels, effortModels[0].Variants) {
		t.Fatalf("want the model's variants out of the fetched list, got %v %v %v", levels, listed, err)
	}
	if _, listed, err := c.modelVariants("opencode/no-such"); listed || err != nil {
		t.Fatalf("a model the list does not hold must read as not listed, got %v %v", listed, err)
	}
	if runs.Load() == 0 {
		t.Fatal("the empty list was never fetched")
	}

	var fetched atomic.Int32
	stale := &Coder{modelCache: coder.NewModelList(modelListTTL, func(context.Context) ([]modelEntry, error) {
		if fetched.Add(1) == 1 {
			return []modelEntry{{Name: "opencode/older-free"}}, nil
		}
		return effortModels, nil
	})}
	if _, err := stale.modelCache.Fetch(); err != nil {
		t.Fatal(err)
	}
	if levels, listed, _ := stale.modelVariants("opencode/beam-free"); !listed || len(levels) != 5 {
		t.Fatalf("want a model the cache lacks found in a fresh list, got %v %v", levels, listed)
	}
	if entryNames(stale.modelCache.Entries(time.Now()))[0] != "opencode/beam-free" {
		t.Fatal("want the fresh list to replace the stale cache")
	}

	broken := &Coder{modelCache: coder.NewModelList(modelListTTL, func(context.Context) ([]modelEntry, error) { return nil, errors.New("offline") })}
	if _, _, err := broken.modelVariants("opencode/beam-free"); err == nil {
		t.Fatal("want a list that cannot be read to say so")
	}
	if _, _, err := (&Coder{}).modelVariants("opencode/beam-free"); !errors.Is(err, errVariantsUnknown) {
		t.Fatalf("want a coder without a list to read as unknown, got %v", err)
	}
}

// The check says what the model takes, and never that it takes nothing while
// the list is unknown.
func TestCheckEffortSaysWhatTheModelTakes(t *testing.T) {
	variants := listedVariants(effortModels...)
	for _, c := range []struct {
		model, level, want string
	}{
		{"opencode/beam-free", "high", ""},
		{"opencode/beam-free", "", ""},
		{"", "high", "OpenCode takes an effort only with a model, its levels are the model's variants."},
		{"opencode/big-pickle", "high", "opencode/big-pickle takes no effort level."},
		{"github-copilot/gpt-5.4", "max", "github-copilot/gpt-5.4 takes the effort levels none, low, medium, high, xhigh."},
		{"opencode/typed", "high", "OpenCode does not list opencode/typed, so its levels are unknown."},
	} {
		got := ""
		if err := variantEfforts(variants).Check(c.model, c.level); err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Fatalf("%s at %q: want %q, got %q", c.model, c.level, c.want, got)
		}
	}
	if err := variantEfforts(unreadList).Check("opencode/beam-free", "high"); err == nil || err.Error() != "OpenCode did not answer, so the levels of opencode/beam-free are unknown." {
		t.Fatalf("want an unread list named as such, got %v", err)
	}
}

// A turn carries a level only for a model that names it, and is refused before
// a session exists otherwise; a list nobody could read or one without the
// model is no refusal of the level, the turn fails with that and a check
// tries again.
func TestATurnCarriesItsLevelBehindTheModelThatTakesIt(t *testing.T) {
	r := testRunner(t)
	r.variants = listedVariants(effortModels...)
	cmd, err := r.Command(assistant.TurnRequest{SessionID: cockpitID, Resume: true, Workdir: t.TempDir(), Prompt: "hello", Model: "opencode/beam-free", Effort: "high"})
	if err != nil {
		t.Fatalf("command: %v", err)
	}
	if argv := strings.Join(cmd.Args, " "); !strings.Contains(argv, " --model opencode/beam-free#high -- hello") {
		t.Fatalf("want the level behind the model before the prompt, got %q", argv)
	}
	cmd, err = r.Command(assistant.TurnRequest{SessionID: cockpitID, Resume: true, Workdir: t.TempDir(), Prompt: "hello", Model: "opencode/beam-free"})
	if err != nil || strings.Contains(strings.Join(cmd.Args, " "), "#") {
		t.Fatalf("want no variant on a turn that names none, got %v %v", cmd.Args, err)
	}

	created := false
	r.create = func(newSession) (string, error) {
		created = true
		return "ses_fresh", nil
	}
	for _, c := range []struct {
		name, model, effort string
		kind                assistant.RefusalKind
	}{
		{"a level the model lacks", "opencode/beam-free", "none", assistant.RefusalUnknownEffort},
		{"a model without variants", "opencode/big-pickle", "high", assistant.RefusalUnknownEffort},
		{"no model at all", "", "high", assistant.RefusalEffortNeedsModel},
	} {
		_, err := r.Command(assistant.TurnRequest{SessionID: cockpitID, Workdir: t.TempDir(), Prompt: "hello", Model: c.model, Effort: c.effort})
		var refusal *assistant.Refusal
		if !errors.As(err, &refusal) || refusal.Kind != c.kind {
			t.Fatalf("%s: want a %s refusal, got %v", c.name, c.kind, err)
		}
	}
	_, err = r.Command(assistant.TurnRequest{SessionID: cockpitID, Workdir: t.TempDir(), Prompt: "hello", Model: "opencode/typed", Effort: "high"})
	var refusal *assistant.Refusal
	if err == nil || errors.As(err, &refusal) || err.Error() != "OpenCode does not list opencode/typed, so its levels are unknown." {
		t.Fatalf("want a model the list does not hold as a plain failure, got %v", err)
	}
	r.variants = unreadList
	_, err = r.Command(assistant.TurnRequest{SessionID: cockpitID, Workdir: t.TempDir(), Prompt: "hello", Model: "opencode/beam-free", Effort: "high"})
	if err == nil || errors.As(err, &refusal) || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("want an unread list as a plain failure, got %v", err)
	}
	if created {
		t.Fatal("a refused level created a session")
	}
}

// The TUI has no flag for a level, the session is created at it. A level the
// model lacks and one without a model are refused before that.
func TestATerminalStartsAtTheLevelOfItsSession(t *testing.T) {
	c := &Coder{runtime: runtime{}, modelCache: coder.NewModelList(modelListTTL, func(context.Context) ([]modelEntry, error) { return effortModels, nil })}
	if _, err := c.modelCache.Fetch(); err != nil {
		t.Fatal(err)
	}
	if levels, takes := coder.StartEffortsFor(c); !takes || !slices.Contains(levels, "high") {
		t.Fatalf("an opencode terminal must offer the levels of the list, got %v %v", levels, takes)
	}
	for _, pick := range []struct{ model, level, want string }{
		{"opencode/beam-free", "high", ""},
		{"opencode/beam-free", "none", "takes the effort levels low, medium, high, xhigh, max"},
		{"opencode/big-pickle", "high", "takes no effort level"},
		{"", "high", "only with a model"},
	} {
		err := coder.CheckStartEffortFor(c, pick.model, pick.level)
		if (err == nil) != (pick.want == "") || err != nil && !strings.Contains(err.Error(), pick.want) {
			t.Errorf("%q at %s: want %q, got %v", pick.model, pick.level, pick.want, err)
		}
	}
	var got *modelRef
	r := runtime{create: func(draft newSession) (string, error) { got = draft.Model; return "ses_fresh", nil }}
	start, err := r.PrepareStart(coder.SessionStart{Workdir: "/work", Model: "opencode/beam-free", Effort: "high"})
	if err != nil || got == nil || *got != (modelRef{ProviderID: "opencode", ID: "beam-free", Variant: "high"}) {
		t.Fatalf("created on %+v, %v", got, err)
	}
	if command := r.StartCommand(start); !strings.HasSuffix(command, " --session 'ses_fresh'") {
		t.Fatalf("the session alone carries the level: %s", command)
	}
	got = nil
	if _, err := r.PrepareStart(coder.SessionStart{Workdir: "/work", Effort: "high"}); !errors.Is(err, errEffortNeedsModel) || got != nil {
		t.Fatalf("want a level without a model refused before a session exists, got %v and %+v", err, got)
	}
}
