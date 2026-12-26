package claude

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
)

// Captured on Claude Code 2.1.358 with `ollama launch claude --model
// <name>:cloud --yes -- -p ...` against a fake Ollama server that answers with
// the status in the file name. All four runs wrote the unrecognized model line
// to standard error, but only the 404 means that the server does not know the
// model.
func TestAnOllamaTurnFailsWithItsRealError(t *testing.T) {
	const quoted = "The coder could not finish this answer. The coder said: "
	for status, tc := range map[string]struct{ model, want string }{
		"401": {"auth:cloud", quoted + "Failed to authenticate. API Error: 401 unauthorized"},
		"402": {"pay:cloud", quoted + "API Error: 402 You have used all of your credits. Add credits at https://ollama.com/settings/billing to continue."},
		"403": {"forbid:cloud", quoted + "API Error: 403 this model requires a subscription, upgrade for access: https://ollama.com/upgrade"},
		"404": {"gone:cloud", "The coder does not know the model gone:cloud. Pick another at the ring button of this assistant."},
	} {
		launched := newOllamaSessions(t.TempDir())
		launched.remember(sessionID, tc.model)
		events := runTurnOn(t, &runner{sessions: stubSessions{}, launched: launched}, readTestdata(t, "ollama-"+status+".jsonl"), readTestdata(t, "ollama-"+status+".stderr"))
		err := errorOf(events)
		if err == nil || err.Error() != tc.want {
			t.Fatalf("%s: want %q, got %v", status, tc.want, err)
		}
		if unknown := errors.Is(err, &assistant.Refusal{Kind: assistant.RefusalUnknownModel}); unknown != (status == "404") {
			t.Fatalf("%s: unknown model is %t", status, unknown)
		}
		if got := textOf(events); got != "" {
			t.Fatalf("%s: want nothing of the error streamed as an answer, got %q", status, got)
		}
	}
}

func readTestdata(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
