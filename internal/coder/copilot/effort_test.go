package copilot

import (
	"errors"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

func TestTheLevelsAreCopilotsOwn(t *testing.T) {
	if got := strings.Join((&Coder{}).Efforts(), ","); got != "none,minimal,low,medium,high,xhigh,max" {
		t.Fatalf("want copilot's own levels, got %s", got)
	}
}

// auto takes none and no level at all, every other level is refused with a
// sentence naming auto, and a model whose levels only copilot knows takes
// every level of the list. model-list names none beside auto.
func TestAutoTakesTheLevelNoneOnly(t *testing.T) {
	c := &Coder{}
	for _, level := range []string{"", "none"} {
		if err := c.CheckEffort("auto", level); err != nil {
			t.Fatalf("auto must take %q, got %v", level, err)
		}
	}
	for _, level := range []string{"minimal", "low", "medium", "high", "xhigh", "max"} {
		if err := c.CheckEffort("auto", level); err == nil || !strings.Contains(err.Error(), "auto") {
			t.Fatalf("auto must refuse %s with a sentence naming it, got %v", level, err)
		}
		if err := c.CheckEffort("claude-haiku-4.5", level); err != nil {
			t.Fatalf("a model whose levels copilot alone knows must take %s, got %v", level, err)
		}
	}
	if err := c.CheckEffort("auto", "turbo"); err == nil || !strings.Contains(err.Error(), "none, minimal") {
		t.Fatalf("a level outside the list must name the list, got %v", err)
	}
	if models := c.cliModels(); models[0].Name != "auto" || strings.Join(models[0].Efforts, ",") != "none" {
		t.Fatalf("want auto listed with none as its one level, got %+v", models[0])
	}
}

// The terminal runs a level its model does not take at the model's own level
// without a word, so it takes none: its start offers no level, refuses one
// with a sentence naming the turns, and its command never carries the flag.
func TestATerminalTakesNoLevel(t *testing.T) {
	c := New(nil)
	if levels, takes := coder.StartEffortsFor(c); takes || levels != nil {
		t.Fatalf("a copilot terminal must take no level, got %v %v", levels, takes)
	}
	if err := coder.CheckStartEffortFor(c, "gpt-5.4", "high"); err == nil || !strings.Contains(err.Error(), "assistant turns only") {
		t.Fatalf("want a start level refused with the turns named, got %v", err)
	}
	if command := (runtime{}).StartCommand(coder.SessionStart{SessionID: "sid", Workdir: "/work", Effort: "high"}); strings.Contains(command, "--reasoning-effort") {
		t.Fatalf("a terminal must never carry a level: %s", command)
	}
}

func TestATurnCarriesTheEffortBehindItsFlag(t *testing.T) {
	cmd, err := testRunner(t).Command(assistant.TurnRequest{SessionID: sessionID, Workdir: t.TempDir(), Prompt: "hello", Model: "gpt-5.4", Effort: "xhigh"})
	if err != nil {
		t.Fatalf("command: %v", err)
	}
	if argv := strings.Join(cmd.Args, " "); !strings.Contains(argv, "--model gpt-5.4 --reasoning-effort xhigh") {
		t.Fatalf("want the level behind --reasoning-effort, got %q", argv)
	}
}

// The lines copilot 1.0.128 prints for a level it refuses, and the single
// quoted sentences its runtime also carries, name an effort refusal, a line
// without a level leaving it to the run's own pick; the model's own lines
// stay a model refusal.
func TestDiagnoseNamesAnEffortCopilotRefuses(t *testing.T) {
	parser := testRunner(t).Parse(sessionID, make(chan assistant.Event, 1))
	generic := errors.New("The coder stopped before it finished the answer.")
	for _, c := range []struct{ stderr, effort, model string }{
		{"Error: Reasoning effort \"xhigh\" is not supported for model \"mai-code-1.1-flash\".\n", "xhigh", "mai-code-1.1-flash"},
		{"Error: Model \"claude-haiku-4.5\" does not support reasoning effort configuration (requested: \"high\").\n", "high", "claude-haiku-4.5"},
		{"Error: Model \"auto\" does not support reasoning effort configuration (requested: \"high\").\n", "high", "auto"},
		{"error: invalid value 'bogus' for '--reasoning-effort <level>'\n  [possible values: none, minimal, low, medium, high, xhigh, max]\n\nFor more information, try '--help'.\n", "bogus", ""},
		{"Error: Reasoning effort 'max' is not supported for model 'gpt-5-mini'.\n", "max", "gpt-5-mini"},
		{"Error: Model 'claude-haiku-4.5' does not support reasoning effort configuration. Use models.list to check which models support reasoning effort.\n", "", "claude-haiku-4.5"},
		{"Error: Model 'kimi-k3' does not support reasoning effort 'medium'. Use models.list to check which efforts the model supports.\n", "medium", "kimi-k3"},
	} {
		var refusal *assistant.Refusal
		err := parser.Diagnose(generic, c.stderr)
		if !errors.As(err, &refusal) || refusal.Kind != assistant.RefusalUnknownEffort || refusal.Effort != c.effort || refusal.Model != c.model {
			t.Fatalf("%q: want an effort refusal of %q for %q, got %+v", c.stderr, c.effort, c.model, err)
		}
	}
	for _, c := range []struct{ stderr, model string }{
		{"Error: Model \"no-such-model\" from --model flag is not available.\n", "no-such-model"},
		{"Error: Model \"gpt-5-mini\" is not available.\n", "gpt-5-mini"},
	} {
		var refusal *assistant.Refusal
		err := parser.Diagnose(generic, c.stderr)
		if !errors.As(err, &refusal) || refusal.Kind != assistant.RefusalUnknownModel || refusal.Model != c.model {
			t.Fatalf("%q: want the model's line to stay a model refusal of %q, got %+v", c.stderr, c.model, err)
		}
	}
}

// A refusal worded in a way nobody measured is named nothing, so the turn
// fails loud with copilot's own line quoted, and one that opens like the
// model's line never names a model copilot has.
func TestAnUnknownWordingFailsTheTurnWithCopilotsLine(t *testing.T) {
	parser := testRunner(t).Parse(sessionID, make(chan assistant.Event, 1))
	frame := errors.New("The coder could not finish this answer.")
	for _, stderr := range []string{
		"Error: Model \"gpt-5-mini\" cannot think at the effort \"max\".\n",
		"Error: Access denied by policy settings (Request ID: 8CA9:1E9DAC)\n",
	} {
		if named := parser.Diagnose(frame, stderr); named != nil {
			t.Fatalf("%q: want nothing named, got %v", stderr, named)
		}
		line := strings.TrimSpace(stderr)
		if got := assistant.Quote(frame, stderr).Error(); got != frame.Error()+" The coder said: "+line {
			t.Fatalf("%q: want the turn to fail with the line quoted, got %q", stderr, got)
		}
	}
}
