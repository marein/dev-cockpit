package render

import (
	"testing"

	"github.com/marein/dev-cockpit/internal/coder"
)

func TestAHookRowIsTitledByItsStatusMessageElseItsScriptElseItsCommand(t *testing.T) {
	for _, c := range []struct {
		hook coder.Hook
		want string
	}{
		{coder.Hook{StatusMessage: "Checking branch name", Script: "branch-name-guard.sh", Command: "bash x"}, "Checking branch name"},
		{coder.Hook{Script: "branch-name-guard.sh", Command: "bash x"}, "Branch name guard"},
		{coder.Hook{Script: "ensure_agent_sdk.py"}, "Ensure agent sdk"},
		{coder.Hook{Command: "echo done && exit 0"}, "echo done && exit 0"},
		{coder.Hook{Type: "prompt"}, "Prompt hook"},
	} {
		if got := hookTitle(c.hook); got != c.want {
			t.Errorf("%+v is titled %q, want %q", c.hook, got, c.want)
		}
	}
}

func TestAHookTimeoutReadsInTheLargestWholeUnit(t *testing.T) {
	for timeout, want := range map[int]string{0: "", 40: "40s", 90: "90s", 900: "15 min", 7200: "2 h"} {
		if got := (HookRow{Hook: coder.Hook{Timeout: timeout}}).TimeoutText(); got != want {
			t.Errorf("%d reads %q, want %q", timeout, got, want)
		}
	}
}

func TestHooksAreGroupedByTheirSourceAndAPluginByItsName(t *testing.T) {
	got := GroupHooksBySource([]coder.Hook{
		{ID: "m1", Event: "Stop", Managed: true},
		{ID: "o1", Event: "PreToolUse"},
		{ID: "p1", Event: "SessionStart", Plugin: "guard@market"},
		{ID: "p2", Event: "Stop", Plugin: "other@market"},
		{ID: "p3", Event: "Stop", Plugin: "guard@market"},
		{ID: "m2", Event: "SessionEnd", Managed: true},
	})
	if len(got.Own) != 1 || len(got.Cockpit) != 2 || len(got.Plugins) != 2 {
		t.Fatalf("grouped: %+v", got)
	}
	guard := got.Plugins[0]
	if guard.Name != "guard" || guard.Marketplace != "market" || len(guard.Hooks) != 2 || guard.Count() != "2 hooks" {
		t.Fatalf("guard: %+v", guard)
	}
	if len(guard.Events) != 2 || guard.Events[0] != "SessionStart" || guard.Events[1] != "Stop" {
		t.Fatalf("guard's events: %v", guard.Events)
	}
}
