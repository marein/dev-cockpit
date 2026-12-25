package cli

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/notify"
	"github.com/marein/dev-cockpit/plugin"
)

// Must 4: the sources of the plugin surface are the assistants' own by
// name, the forge among them, and a forge event reaches the plugins with
// its project and its branch.
func TestAForgeEventReachesThePluginsWithItsBranch(t *testing.T) {
	for mine, theirs := range map[string]string{plugin.EventJob: assistant.EventJob, plugin.EventCoder: assistant.EventCoder, plugin.EventCompose: assistant.EventCompose, plugin.EventForge: assistant.EventForge} {
		if mine != theirs {
			t.Fatalf("the plugin source %q is %q to the assistants", mine, theirs)
		}
	}
	at := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	got := pluginEvent(assistant.CockpitEvent{
		ID: "pipeline forge-pipeline-failed #7 github.com/team/shop shop", Source: assistant.EventForge, Kind: assistant.PipelineKindFailed,
		Time: at, Headline: "Pipeline failed: main in shop", Body: "the log", Project: "shop", Branch: "main",
	})
	want := plugin.Event{Source: plugin.EventForge, Kind: "forge-pipeline-failed", Time: at, Headline: "Pipeline failed: main in shop", Body: "the log", Project: "shop", Branch: "main"}
	if got != want {
		t.Fatalf("the plugins get %+v, want %+v", got, want)
	}
}

// A job event reaches the plugins with the assistant that steers the job,
// a closing one with the report it wrote into that assistant's thread, and a
// compose event with the assistant that started the run.
func TestAJobEventReachesThePluginsWithItsAssistantAndReport(t *testing.T) {
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	for _, ev := range []assistant.CockpitEvent{
		{Source: assistant.EventJob, Kind: assistant.JobKindSteered, Target: "term-1", Owner: "4c1d2a9e0b7f3e65", Project: "demo", Time: at, Headline: "Job steered: readme in demo"},
		{Source: assistant.EventJob, Kind: "done", Target: "term-1", Owner: "4c1d2a9e0b7f3e65", Project: "demo", Time: at, Headline: "Job done: readme in demo", Body: "The README is there.", Message: "9b0e5f1c2d3a4e67"},
		{Source: assistant.EventCompose, Kind: assistant.ComposeKindDone, Target: "run-1", Owner: "4c1d2a9e0b7f3e65", Time: at, Headline: "Compose done: up on shop"},
	} {
		got := pluginEvent(ev)
		want := plugin.Event{Source: ev.Source, Kind: ev.Kind, Target: ev.Target, Time: at, Headline: ev.Headline, Body: ev.Body, Project: ev.Project, Assistant: "4c1d2a9e0b7f3e65", Message: ev.Message}
		if got != want {
			t.Fatalf("the plugins get %+v, want %+v", got, want)
		}
	}
}

// Must 2: an event a plugin's handler skipped rings the bell once at the
// plugin, red, with what the event said and what the handler panicked with,
// also when a restart skips it again, and the startup prune keeps the entry
// while the plugin is installed.
func TestASkippedEventRingsOnceAtThePlugin(t *testing.T) {
	notifier := notify.NewService(filepath.Join(t.TempDir(), "notifications.json"), nil)
	skipped := pluginSkipped(notifier)
	ev := plugin.Event{Source: plugin.EventJob, Headline: "Job done: *fix* the readme", ID: "5f2c9a0e7b1d3c48", Seq: 7}
	skipped("pulse", ev, "index out of range")
	n := notifier.List(0)[0]
	notifier.MarkTargetRead(n.TargetID)
	skipped("pulse", ev, "index out of range")
	if list := notifier.List(0); len(list) != 1 {
		t.Fatalf("the skip rang %d times", len(list))
	}
	if n.TargetID != notify.PluginTarget("pulse") || !n.Failed || n.Read || n.URL != "/settings/plugins#plugin-pulse" || n.Title != "Plugin skipped an event." || utf8.RuneCountInString(n.Title) > 32 {
		t.Fatalf("the skip rang as %+v", n)
	}
	if !strings.HasPrefix(n.Detail, "pulse: ") || !strings.Contains(n.Detail, "Job done: *fix* the readme") || !strings.Contains(n.Detail, "index out of range") {
		t.Fatalf("the skip says %q", n.Detail)
	}
	installed := func(id string) bool { return id == "pulse" }
	gone := func(id string) bool { return id != "4c1d2a9e0b7f3e65" }
	triggerGone := func(id string) bool { return id != "7d1f" }
	for target, want := range map[string]bool{
		notify.TriggerTarget("7d1f"):   true,
		notify.TriggerTarget("9e2a"):   false,
		notify.PluginTarget("pulse"):   true,
		notify.PluginTarget("removed"): false,
		"4c1d2a9e0b7f3e65":             true,
		"deleted":                      false,
	} {
		if got := targetStands(target, installed, triggerGone, gone); got != want {
			t.Fatalf("the prune keeps %s: %v, want %v", target, got, want)
		}
	}
}
