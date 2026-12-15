package pluginhost

import (
	"bufio"
	"encoding/json"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/plugin"
)

// A job's start and end reach a compiled plugin and an external stream alike,
// each with the assistant that steers the job, the end with its report's
// message, under the JSON names the README gives them.
func TestAJobEventCarriesItsAssistantAndReportToBothKinds(t *testing.T) {
	dir, clock := t.TempDir(), newOutboxClock()
	l := newListener(false, plugin.EventJob)
	c := startCockpit(t, dir, clock, named("jobs", l))
	res := serveStream(t, c.Host, plugin.EventJob).get(t, nil)
	defer res.Body.Close()
	stream := bufio.NewReader(res.Body)
	readFrame(t, stream)

	steered := plugin.Event{Source: plugin.EventJob, Kind: "steered", Target: "term-1", Time: clock.now(), Headline: "Job steered: readme in demo", Project: "demo", Assistant: "4c1d2a9e0b7f3e65"}
	c.box.Add(steered, []string{"job steered term-1 at one"}, false)
	clock.advance(time.Second)
	done := plugin.Event{Source: plugin.EventJob, Kind: "done", Target: "term-1", Time: clock.now(), Headline: "Job done: readme in demo", Body: "The README is there.", Project: "demo", Assistant: "4c1d2a9e0b7f3e65", Message: "9b0e5f1c2d3a4e67"}
	c.box.Add(done, []string{"job term-1 at two"}, false)

	for i, want := range []plugin.Event{steered, done} {
		got := l.next(t)
		if got.Kind != want.Kind || got.Assistant != want.Assistant || got.Message != want.Message || got.Project != "demo" || got.Target != "term-1" {
			t.Fatalf("the handler got %+v, want %+v", got, want)
		}
		f := readFrame(t, stream)
		var raw map[string]any
		if err := json.Unmarshal([]byte(f.data), &raw); err != nil {
			t.Fatal(err)
		}
		if raw["source"] != "job" || raw["kind"] != want.Kind || raw["target"] != "term-1" || raw["project"] != "demo" || raw["assistant"] != "4c1d2a9e0b7f3e65" {
			t.Fatalf("event %d streamed as %s", i, f.data)
		}
		if message, ok := raw["message"]; want.Message == "" && ok || want.Message != "" && message != want.Message {
			t.Fatalf("event %d streamed its message as %s", i, f.data)
		}
	}
	if Protocol != 1 {
		t.Fatalf("the protocol is %d", Protocol)
	}
}
