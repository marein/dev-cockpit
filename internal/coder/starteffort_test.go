package coder

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/settings"
	"github.com/marein/dev-cockpit/internal/tmux"
)

type effortCoder struct {
	trustCoder
	levels []string
}

func (c effortCoder) Efforts() []string { return c.levels }

func (c effortCoder) CheckEffort(model, level string) error {
	if model == "lean" {
		return errors.New("lean takes no effort level.")
	}
	_, err := assistant.CleanEffortIn(level, c.levels)
	return err
}

// startingRuntime is a terminal that starts at the coder's levels.
type startingRuntime struct{ modelRuntime }

func (*startingRuntime) StartsAtEffort() bool { return true }

func effortManager(t *testing.T, c Coder) (*Manager, string) {
	t.Helper()
	withoutTmux(t)
	root := t.TempDir()
	workdir := filepath.Join(root, "fresh-project")
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		t.Fatal(err)
	}
	return NewManager(config.Config{}, tmux.New(), c, project.NewRepository(root, nil)), workdir
}

// A level is checked by the coder's own rule before anything exists, a coder
// without levels refuses every one, and the stored start effort stands behind
// an empty pick only beside the start model it goes with: a session started
// on a model of its own runs at its own level or the CLI's. A start default
// the model does not take is refused with the place that fixes it.
func TestStartChecksTheEffortAndPairsTheStartDefaultWithItsModel(t *testing.T) {
	rt := &startingRuntime{}
	m, workdir := effortManager(t, effortCoder{trustCoder: trustCoder{runtime: rt}, levels: []string{"low", "high"}})
	if _, err := m.Start("a name", workdir, "", StartOptions{Effort: "max"}); err == nil || !strings.Contains(err.Error(), "low, high") {
		t.Fatalf("want a level the coder does not take refused with its levels, got %v", err)
	}
	if len(rt.starts) != 0 {
		t.Fatalf("a refused level reached the runtime: %+v", rt.starts)
	}
	start := assistant.ModelDefaults{Start: "opus", StartEffort: "low", ChatEffort: "never-a-session"}
	m.SetModelDefaults(func() assistant.ModelDefaults { return start })
	m.Start("a name", workdir, "", StartOptions{})
	m.Start("a name", workdir, "", StartOptions{Effort: " high "})
	m.Start("a name", workdir, "", StartOptions{Model: "sonnet"})
	start = assistant.ModelDefaults{StartEffort: "low"}
	m.Start("a name", workdir, "", StartOptions{})
	want := []SessionStart{{Model: "opus", Effort: "low"}, {Model: "opus", Effort: "high"}, {Model: "sonnet"}, {Effort: "low"}}
	if len(rt.starts) != len(want) {
		t.Fatalf("want %d starts, got %+v", len(want), rt.starts)
	}
	for i, w := range want {
		if rt.starts[i].Model != w.Model || rt.starts[i].Effort != w.Effort {
			t.Fatalf("start %d: want %s at %q, got %+v", i, w.Model, w.Effort, rt.starts[i])
		}
	}
	start = assistant.ModelDefaults{Start: "lean", StartEffort: "low"}
	if _, err := m.Start("a name", workdir, "", StartOptions{}); err == nil || err.Error() != "lean takes no effort level. Change the start effort under Settings, Coder, Models." {
		t.Fatalf("want the start default refused with its place, got %v", err)
	}

	plain, workdir := effortManager(t, trustCoder{runtime: &modelRuntime{}})
	if _, err := plain.Start("a name", workdir, "", StartOptions{Effort: "high"}); err == nil || !strings.Contains(err.Error(), "takes no effort level") {
		t.Fatalf("want a coder without levels to refuse one, got %v", err)
	}
	if levels, takes := EffortsFor(trustCoder{}); takes || levels != nil {
		t.Fatalf("want a coder without the capability to take no level, got %v %v", levels, takes)
	}
	if levels, takes := EffortsFor(effortCoder{}); !takes || levels != nil {
		t.Fatalf("want a coder with the capability to take levels while it lists none, got %v %v", levels, takes)
	}
}

// A terminal that starts at the CLI's own level takes no level, not even one
// the coder's turns take, and a start effort stored for it reads as none, so
// it neither refuses nor moves a start. A terminal that starts at a level
// keeps its stored one.
func TestATerminalWithoutLevelsRefusesOneAndIgnoresAStoredStartEffort(t *testing.T) {
	rt := &modelRuntime{}
	c := effortCoder{trustCoder: trustCoder{runtime: rt}, levels: []string{"low", "high"}}
	if levels, takes := StartEffortsFor(c); takes || levels != nil {
		t.Fatalf("want no level at the start, got %v %v", levels, takes)
	}
	if levels, takes := EffortsFor(c); !takes || len(levels) != 2 {
		t.Fatalf("want the turns to keep the levels, got %v %v", levels, takes)
	}
	m, workdir := effortManager(t, c)
	if _, err := m.Start("a name", workdir, "", StartOptions{Effort: "high"}); err == nil || err.Error() != "This coder takes an effort level on assistant turns only. Its terminal starts at the CLI's level." {
		t.Fatalf("want a start level refused with the turns named, got %v", err)
	}
	if len(rt.starts) != 0 {
		t.Fatalf("a refused level reached the runtime: %+v", rt.starts)
	}
	store := settings.New(filepath.Join(t.TempDir(), "settings.json"))
	store.Set(assistant.ModelDefaultKey("trust", assistant.ModelPurposeStart), "opus")
	store.Set(assistant.EffortDefaultKey("trust", assistant.ModelPurposeStart), "max")
	store.Set(assistant.EffortDefaultKey("trust", assistant.ModelPurposeChat), "low")
	if got := ModelDefaultsFor(c, store); got.Start != "opus" || got.StartEffort != "" || got.ChatEffort != "low" {
		t.Fatalf("want the stored start effort read as none and the rest as stored, got %+v", got)
	}
	m.SetModelDefaults(func() assistant.ModelDefaults { return ModelDefaultsFor(c, store) })
	m.Start("a name", workdir, "", StartOptions{})
	if len(rt.starts) != 1 || rt.starts[0].Model != "opus" || rt.starts[0].Effort != "" {
		t.Fatalf("want the start on the start model at the CLI's level, got %+v", rt.starts)
	}
	starting := effortCoder{trustCoder: trustCoder{runtime: &startingRuntime{}}, levels: []string{"low", "max"}}
	if got := ModelDefaultsFor(starting, store); got.StartEffort != "max" {
		t.Fatalf("want a terminal that starts at a level to keep its stored one, got %+v", got)
	}
}
