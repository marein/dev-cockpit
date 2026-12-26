package claude

import (
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
)

// runTurn feeds one output fixture through the runner's parser, line by line,
// the way the assistant reads the file a turn writes. A parser error and a
// missing closing record both end the turn, so both come back as the error
// event the service would record.
func runTurn(t *testing.T, fixture string) []assistant.Event {
	t.Helper()
	return runTurnStderr(t, fixture, "")
}

// runTurnStderr is the same with a standard error tail, the way the assistant
// hands one to the parser when a turn failed.
func runTurnStderr(t *testing.T, fixture, stderr string) []assistant.Event {
	t.Helper()
	return runTurnOn(t, &runner{sessions: stubSessions{}}, fixture, stderr)
}

// runTurnOn is the same with the caller's runner, for example one that
// remembers the session's Ollama model.
func runTurnOn(t *testing.T, r *runner, fixture, stderr string) []assistant.Event {
	t.Helper()
	out := make(chan assistant.Event, 256)
	parser := r.Parse(sessionID, out)

	var collected []assistant.Event
	drain := func() {
		for {
			select {
			case ev := <-out:
				collected = append(collected, ev)
			default:
				return
			}
		}
	}
	var err error
	for _, line := range strings.Split(fixture, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if err = parser.Line([]byte(line)); err != nil {
			break
		}
		drain()
	}
	drain()
	if err == nil {
		err = parser.Finish()
	}
	if err != nil {
		// A failed turn goes through the parser once more before the user reads
		// anything, which is where the cause of a turn that never got going is
		// named.
		if named := parser.Diagnose(err, stderr); named != nil {
			err = named
		}
		collected = append(collected, assistant.Event{Kind: assistant.EventError, Err: err})
	}
	return collected
}

func textOf(events []assistant.Event) string {
	var b strings.Builder
	for _, ev := range events {
		if ev.Kind == assistant.EventDelta {
			b.WriteString(ev.Text)
		}
	}
	return b.String()
}

func errorOf(events []assistant.Event) error {
	for _, ev := range events {
		if ev.Kind == assistant.EventError {
			return ev.Err
		}
	}
	return nil
}
