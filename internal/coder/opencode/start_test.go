package opencode

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/coder"
)

func TestPrepareStartCreatesTheSessionWithEverythingPicked(t *testing.T) {
	var got newSession
	ensured := 0
	r := runtime{
		create:        func(draft newSession) (string, error) { got = draft; return "ses_fresh", nil },
		ensureStarter: func() error { ensured++; return nil },
	}
	start, err := r.PrepareStart(coder.SessionStart{
		SessionID: "sid", Name: "my coder", Workdir: "/work", AgentID: "helper",
		Model: " openrouter/meta/llama#high ", Task: " -dfoo go ",
	})
	if err != nil || start.NativeID != "ses_fresh" {
		t.Fatalf("prepared %+v, %v", start, err)
	}
	if got.Workdir != "/work" || got.Title != "my coder" || got.AgentID != "helper" || got.Task != "-dfoo go" || got.CockpitID != "" {
		t.Errorf("created with %+v", got)
	}
	if got.Model == nil || *got.Model != (modelRef{ProviderID: "openrouter", ID: "meta/llama", Variant: "high"}) {
		t.Errorf("created on %+v", got.Model)
	}
	if ensured != 1 {
		t.Errorf("a start with a task needs the plugin, written %d times", ensured)
	}
	if _, err := r.PrepareStart(coder.SessionStart{Workdir: "/work"}); err != nil || got.Model != nil || ensured != 1 {
		t.Errorf("a start without a task and a model: %+v, %v, plugin written %d times", got, err, ensured)
	}
}

// A session that cannot be created costs a plain start its record alone. One
// with a model or an agent would come up on other ones, so it is refused.
func TestAFailedPreparationRefusesOnlyAPick(t *testing.T) {
	failing := map[string]runtime{
		"no server": {create: func(newSession) (string, error) { return "", errors.New("no server") }},
		"no plugin": {
			create:        func(newSession) (string, error) { t.Fatal("a task nobody starts was stored"); return "", nil },
			ensureStarter: func() error { return errors.New("no plugin") },
		},
	}
	for reason, r := range failing {
		start, err := r.PrepareStart(coder.SessionStart{Workdir: "/work", Task: "go"})
		if err != nil || start.NativeID != "" {
			t.Errorf("%s: a plain start has to go on, got %+v, %v", reason, start, err)
		}
		for _, pick := range []coder.SessionStart{{Model: "opencode/big-pickle", Task: "go"}, {AgentID: "helper", Task: "go"}} {
			if _, err := r.PrepareStart(pick); err == nil || !strings.Contains(err.Error(), reason) {
				t.Errorf("%s: want %+v refused with the reason, got %v", reason, pick, err)
			}
		}
	}
	for _, model := range []string{"haiku", "/x", "x/", "#high"} {
		if _, err := failing["no server"].PrepareStart(coder.SessionStart{Model: model}); err == nil || !strings.Contains(err.Error(), "provider/model") {
			t.Errorf("model %q: got %v", model, err)
		}
	}
}

func TestASessionIsCreatedWithItsPicksAndItsTaskWaits(t *testing.T) {
	sent := map[string]map[string]any{}
	s := apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		sent[r.Method+" "+r.URL.Path] = body
		_, _ = io.WriteString(w, `{"data":{"id":"ses_fresh"}}`)
	})
	id, err := postSession(s, newSession{Title: " chat ", CockpitID: cockpitID, AgentID: "helper", Model: &modelRef{ProviderID: "opencode", ID: "big-pickle"}})
	if err != nil || id != "ses_fresh" {
		t.Fatalf("created %q, %v", id, err)
	}
	if err := postTask(s, id, "go"); err != nil {
		t.Fatal(err)
	}
	created := sent["POST /api/session"]
	metadata, _ := created["metadata"].(map[string]any)
	model, _ := created["model"].(map[string]any)
	if created["title"] != "chat" || created["agent"] != "helper" || metadata[metadataKey] != cockpitID || len(model) != 2 || model["providerID"] != "opencode" || model["id"] != "big-pickle" {
		t.Errorf("created with %v", created)
	}
	if task := sent["POST /api/session/ses_fresh/prompt"]; task["text"] != "go" || task["resume"] != false {
		t.Errorf("stored the task as %v", task)
	}
	if _, err := postSession(s, newSession{}); err != nil || len(sent["POST /api/session"]) != 0 {
		t.Errorf("a session without anything was created with %v, %v", sent["POST /api/session"], err)
	}
}

// A server that hangs over the task is given up on, its session is deleted
// and another server creates the one the coder starts on.
func TestAHangingServerIsReplacedOnce(t *testing.T) {
	standInOpencode(t)
	calls := filepath.Join(t.TempDir(), "calls")
	t.Setenv("OPENCODE_FAKE_CALLS", calls)
	was := taskPatience
	taskPatience = 300 * time.Millisecond
	defer func() { taskPatience = was }()
	id, err := createSession(newSession{Workdir: t.TempDir(), Model: &modelRef{ProviderID: "opencode", ID: "big-pickle", Variant: "high"}, Task: "go"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(calls)
	got := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(got) != 5 || got[0] != "POST /api/session" || got[3] != "POST /api/session" || got[4] != "POST /api/session/"+id+"/prompt" {
		t.Fatalf("called %q for %s", got, id)
	}
	hung := strings.TrimSuffix(strings.TrimPrefix(got[1], "POST /api/session/"), "/prompt")
	if hung == id || got[2] != "DELETE /api/session/"+hung {
		t.Fatalf("the hung session was not deleted: %q", got)
	}
}

// The order is the TUI's own (2.6.4): what the server would take instead
// makes the task run on another model than the one on the screen.
func TestATaskWithoutAModelRunsOnTheOneTheTUIShows(t *testing.T) {
	const recent = `{"recent":[{"providerID":"gone","modelID":"m"},{"providerID":"opencode","modelID":"b"}],"variant":{"opencode/b":"high"}}`
	const models = `[{"id":"a","providerID":"opencode","variants":[{"id":"low"},{"id":"high"}]},{"id":"b","providerID":"opencode","variants":[{"id":"high"}]},{"id":"c","providerID":"opencode","variants":[{"id":"high"}]}]`
	const agents = `[{"id":"sub","mode":"subagent","model":{"id":"b","providerID":"opencode"}},{"id":"build","mode":"primary"},{"id":"own","mode":"primary","model":{"id":"c","providerID":"opencode","variant":"high"}},{"id":"lost","mode":"primary","model":{"id":"m","providerID":"gone"}}]`
	const config = `[{"info":{"model":{"providerID":"opencode","model":"b"}}},{"type":"directory"},{"info":{"model":{"providerID":"opencode","model":"a","variant":"low"}}},{"info":{}}]`
	const lostConfig = `[{"info":{"model":{"providerID":"gone","model":"m"}}}]`
	for name, tc := range map[string]struct {
		state, agents, config, models, agent string
		want                                 *modelRef
		picked                               *modelRef
	}{
		"last picked and offered":           {recent, agents, `[]`, models, "", &modelRef{"opencode", "b", "high"}, nil},
		"at a variant it lost":              {recent, agents, `[]`, strings.ReplaceAll(models, "high", "max"), "", &modelRef{"opencode", "b", ""}, nil},
		"the agent has its own":             {recent, agents, config, models, "own", &modelRef{"opencode", "c", "high"}, nil},
		"the agent's is not offered":        {recent, agents, config, models, "lost", &modelRef{"opencode", "a", "low"}, nil},
		"the configuration has one":         {recent, agents, config, models, "", &modelRef{"opencode", "a", "low"}, nil},
		"at the variant last picked for it": {`{"variant":{"opencode/a":"high"}}`, agents, config, models, "", &modelRef{"opencode", "a", "high"}, nil},
		"at the default picked for it":      {`{"variant":{"opencode/a":"default"}}`, agents, config, models, "", &modelRef{"opencode", "a", ""}, nil},
		"the configured is not offered":     {recent, agents, lostConfig, models, "", &modelRef{"opencode", "b", "high"}, nil},
		"no last picked is offered":         {`{"recent":[{"providerID":"gone","modelID":"m"}]}`, agents, `[]`, models, "", &modelRef{"opencode", "a", ""}, nil},
		"nothing picked yet":                {"", agents, `[]`, models, "", &modelRef{"opencode", "a", ""}, nil},
		"none is offered":                   {recent, agents, config, `[]`, "", nil, nil},
		"a pick at the variant last picked": {recent, agents, config, models, "", &modelRef{"opencode", "b", "high"}, &modelRef{"opencode", "b", ""}},
		"a pick never picked in the TUI":    {recent, agents, `[]`, models, "", &modelRef{"opencode", "c", ""}, &modelRef{"opencode", "c", ""}},
		"a pick that is not offered":        {recent, agents, config, models, "", &modelRef{"gone", "m", ""}, &modelRef{"gone", "m", ""}},
	} {
		t.Run(name, func(t *testing.T) {
			state := t.TempDir()
			t.Setenv("XDG_STATE_HOME", state)
			if tc.state != "" {
				if err := os.MkdirAll(filepath.Join(state, "opencode"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(state, "opencode", "model.json"), []byte(tc.state), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			s := apiServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/agent":
					_, _ = io.WriteString(w, `{"data":`+tc.agents+`}`)
				case "/api/model":
					_, _ = io.WriteString(w, `{"data":`+tc.models+`}`)
				case "/api/config":
					_, _ = io.WriteString(w, tc.config)
				}
			})
			got, err := shownModel(s, tc.agent, tc.picked)
			if err != nil || (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
				t.Fatalf("got %+v, %v, want %+v", got, err, tc.want)
			}
		})
	}
}

// The plugin runs for real where node is: one start of the named session,
// however often opencode loads it, and nothing without the variable.
func TestTheStartPluginStartsTheSessionOnce(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := ensureStartPlugin(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(configDir(), "plugins", startPluginFile)
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	script := `const calls = []
const ctx = { session: { interrupt: async (call) => { calls.push(call) } } }
const { default: plugin } = await import("data:text/javascript," + encodeURIComponent(process.argv[1]))
await plugin.setup(ctx)
await plugin.setup(ctx)
console.log(JSON.stringify(calls))`
	run := func(env ...string) string {
		cmd := exec.Command(node, "--input-type=module", "-e", script, startPlugin)
		cmd.Env = append(os.Environ(), env...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if got := run(startEnv + "=ses_fresh"); got != `[{"sessionID":"ses_fresh","resume":true}]` {
		t.Errorf("started %s", got)
	}
	if got := run(); got != `[]` {
		t.Errorf("without the variable started %s", got)
	}
}
