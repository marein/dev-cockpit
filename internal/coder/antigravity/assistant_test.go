package antigravity

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/clirun"
)

const (
	cockpitID = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	agyID     = "bd7a2b14-f7cc-4ca4-88e4-ee7c7da46794"
)

// Records of `agy -p --output-format stream-json` 1.5.30 as it ran a tool
// and answered, the init record's tool list cut.
const toolTurn = `{"event":"init","conversation_id":"bd7a2b14-f7cc-4ca4-88e4-ee7c7da46794","init":{"model":"gemini-4-hydrogen-low","cwd":"/tmp/ws","tools":["run_command"],"permission_mode":"request-review"}}
{"event":"step_update","step_update":{"conversation_id":"bd7a2b14-f7cc-4ca4-88e4-ee7c7da46794","step_index":0,"state":"DONE","step_type":"user_input"}}
{"event":"step_update","step_update":{"conversation_id":"bd7a2b14-f7cc-4ca4-88e4-ee7c7da46794","step_index":1,"state":"ACTIVE","step_type":"agent_response","text_delta":"Running "}}
{"event":"step_update","step_update":{"conversation_id":"bd7a2b14-f7cc-4ca4-88e4-ee7c7da46794","step_index":1,"state":"DONE","step_type":"agent_response","text_delta":"it.\n","duration_seconds":1.43,"usage":{"input_tokens":9877,"output_tokens":86,"thinking_tokens":45,"cache_read_tokens":0,"total_tokens":9963}}}
{"event":"step_update","step_update":{"conversation_id":"bd7a2b14-f7cc-4ca4-88e4-ee7c7da46794","step_index":2,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"./probe"}}}}
{"event":"step_update","step_update":{"conversation_id":"bd7a2b14-f7cc-4ca4-88e4-ee7c7da46794","step_index":2,"state":"DONE","step_type":"tool","tool_name":"run_command","duration_seconds":0.23,"tool_info":{"name":"run_command","parameters":{"CommandLine":"./probe"},"output":"Command exited with code 0.\n\nCommand output:\nsocket-ok-7731\r\n"}}}
{"event":"step_update","step_update":{"conversation_id":"bd7a2b14-f7cc-4ca4-88e4-ee7c7da46794","step_index":3,"state":"ACTIVE","step_type":"agent_response","text_delta":"socket-ok-7731"}}
{"event":"step_update","step_update":{"conversation_id":"bd7a2b14-f7cc-4ca4-88e4-ee7c7da46794","step_index":3,"state":"DONE","step_type":"agent_response","text_delta":"\n","duration_seconds":1.14,"usage":{"input_tokens":2176,"output_tokens":42,"thinking_tokens":33,"cache_read_tokens":7828,"total_tokens":2218}}}
{"event":"result","result":{"conversation_id":"bd7a2b14-f7cc-4ca4-88e4-ee7c7da46794","status":"SUCCESS","response":"socket-ok-7731\n","duration_seconds":2.63,"num_turns":1,"usage":{"input_tokens":12053,"output_tokens":128,"thinking_tokens":78,"cache_read_tokens":7828,"total_tokens":12181}}}`

// A /compact turn of agy 1.5.30.
const compactTurn = `{"event":"init","conversation_id":"bd7a2b14-f7cc-4ca4-88e4-ee7c7da46794","init":{"cwd":"/tmp/ws","tools":["run_command"],"permission_mode":"request-review"}}
{"event":"step_update","step_update":{"conversation_id":"bd7a2b14-f7cc-4ca4-88e4-ee7c7da46794","step_index":4,"state":"DONE","step_type":"user_input"}}
{"event":"step_update","step_update":{"conversation_id":"bd7a2b14-f7cc-4ca4-88e4-ee7c7da46794","step_index":5,"state":"DONE","step_type":"system_message","duration_seconds":0.0002}}
{"event":"step_update","step_update":{"conversation_id":"bd7a2b14-f7cc-4ca4-88e4-ee7c7da46794","step_index":6,"state":"DONE","step_type":"checkpoint","duration_seconds":6.63,"usage":{"input_tokens":11835,"output_tokens":1453,"thinking_tokens":437,"cache_read_tokens":0,"total_tokens":13288}}}
{"event":"result","result":{"conversation_id":"bd7a2b14-f7cc-4ca4-88e4-ee7c7da46794","status":"SUCCESS","response":"","duration_seconds":162.51,"num_turns":2,"usage":{"input_tokens":23946,"output_tokens":1607,"thinking_tokens":529,"cache_read_tokens":7849,"total_tokens":25553}}}`

func testRunner(t *testing.T) (*runner, string) {
	t.Helper()
	r, root, _ := testRepository(t)
	r.assistant = newAssistantSessions(t.TempDir())
	return &runner{sessions: r, signedOut: func() bool { return false }}, root
}

func parse(t *testing.T, r *runner, sessionID, output string) ([]assistant.Event, error) {
	t.Helper()
	events := make(chan assistant.Event, 64)
	p := r.Parse(sessionID, events)
	var err error
	for _, line := range strings.Split(output, "\n") {
		if err = p.Line([]byte(line)); err != nil {
			break
		}
	}
	if err == nil {
		err = p.Finish()
	}
	close(events)
	var got []assistant.Event
	for ev := range events {
		got = append(got, ev)
	}
	return got, err
}

func text(events []assistant.Event) string {
	var b strings.Builder
	for _, ev := range events {
		if ev.Kind == assistant.EventDelta {
			b.WriteString(ev.Text)
		}
	}
	return b.String()
}

// The first turn runs without a conversation, agy makes it; a later one
// resumes the conversation agy named. The prompt rides last in the equals
// form, slash commands stay words, and the turn uses every tool unasked like
// a coder started with automatic approval.
func TestATurnStartsAndResumesAgysConversation(t *testing.T) {
	r, _ := testRunner(t)
	workdir := "/state/assistant/instances/x/workspace"
	first, err := r.Command(assistant.TurnRequest{SessionID: cockpitID, Title: "Plan the week", Workdir: workdir, Prompt: "-dash first", Model: "gemini-4-hydrogen-low"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--output-format=stream-json", "--dangerously-skip-permissions", "--model=gemini-4-hydrogen-low", "--disable-slash-commands", "--print=-dash first"}
	if first.Name != "agy" || !slices.Equal(first.Args, want) {
		t.Fatalf("first turn = %s %q", first.Name, first.Args)
	}
	if entry, _ := r.sessions.assistant.session(cockpitID); entry.Name != "Plan the week" || entry.Native != "" {
		t.Fatalf("written down: %+v", entry)
	}
	if _, err := parse(t, r, cockpitID, toolTurn); err != nil {
		t.Fatal(err)
	}
	next, err := r.Command(assistant.TurnRequest{SessionID: cockpitID, Resume: true, Workdir: workdir, Prompt: "/clear"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(next.Args, "--conversation="+agyID) || next.Args[len(next.Args)-1] != "--print=/clear" || slices.ContainsFunc(next.Args, func(a string) bool { return strings.HasPrefix(a, "--model") }) {
		t.Fatalf("next turn = %q", next.Args)
	}
}

func TestAResumedTurnOmitsModelWhenDefaultEvenWithTranscript(t *testing.T) {
	r, root := testRunner(t)
	if _, err := r.sessions.assistant.minted(cockpitID, agyID); err != nil {
		t.Fatal(err)
	}
	writeTranscript(t, root, agyID,
		userDate,
		`{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-hydrogen-low","content":"first"}`,
		`{"step_index":2,"type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-carbon-low","content":"second"}`,
	)
	hasModel := func(args []string) bool {
		return slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--model") })
	}
	onDefault, err := r.Command(assistant.TurnRequest{SessionID: cockpitID, Resume: true, Workdir: "/ws", Prompt: "next"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(onDefault.Args, "--conversation="+agyID) || hasModel(onDefault.Args) {
		t.Fatalf("resumed turn without explicit model = %q", onDefault.Args)
	}
	picked, err := r.Command(assistant.TurnRequest{SessionID: cockpitID, Resume: true, Workdir: "/ws", Prompt: "next", Model: "gemini-4-neon-high"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(picked.Args, "--model=gemini-4-neon-high") || slices.Contains(picked.Args, "--model=gemini-4-carbon-low") {
		t.Fatalf("resumed turn with explicit model = %q", picked.Args)
	}
	compactDefault, err := r.CompactCommand(assistant.TurnRequest{SessionID: cockpitID, Resume: true, Workdir: "/ws"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(compactDefault.Args, []string{"antigravity", "session-compact", "--", agyID}) || hasModel(compactDefault.Args) {
		t.Fatalf("compact without explicit model = %q", compactDefault.Args)
	}
	compactPicked, err := r.CompactCommand(assistant.TurnRequest{SessionID: cockpitID, Resume: true, Workdir: "/ws", Model: "gemini-4-neon-high"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(compactPicked.Args, []string{"antigravity", "session-compact", "--model=gemini-4-neon-high", "--", agyID}) {
		t.Fatalf("compact with explicit model = %q", compactPicked.Args)
	}
}

func TestATurnWithoutALoginFailsAtOnce(t *testing.T) {
	r, _ := testRunner(t)
	r.signedOut = func() bool { return true }
	if _, err := r.Command(assistant.TurnRequest{SessionID: cockpitID, Workdir: "/ws", Prompt: "hi"}); !errors.Is(err, assistant.ErrNotLoggedIn) {
		t.Fatalf("err = %v", err)
	}
}

// The answer streams piece by piece, every answer step a block of its own,
// the tool once, the context of the last answer at the end, and the
// conversation agy named is written down for the session.
func TestTheParserStreamsBlocksToolsAndTheContext(t *testing.T) {
	r, _ := testRunner(t)
	if err := r.sessions.assistant.begin(cockpitID, "Plan"); err != nil {
		t.Fatal(err)
	}
	events, err := parse(t, r, cockpitID, toolTurn)
	if err != nil {
		t.Fatal(err)
	}
	if got := text(events); got != "Running it.\n"+assistant.BlockSeparator+"socket-ok-7731\n" {
		t.Fatalf("text = %q", got)
	}
	var tools []string
	var usage *assistant.ContextUsage
	for _, ev := range events {
		switch ev.Kind {
		case assistant.EventTool:
			tools = append(tools, ev.Text)
		case assistant.EventUsage:
			usage = ev.Usage
		}
	}
	if !slices.Equal(tools, []string{"run_command"}) {
		t.Fatalf("tools = %q", tools)
	}
	if usage == nil || usage.Tokens != 2176+7828 || usage.Model != "gemini-4-hydrogen-low" || usage.Window != 1_048_576 || usage.Percent() != 1 {
		t.Fatalf("usage = %+v", usage)
	}
	if entry, _ := r.sessions.assistant.session(cockpitID); entry.Native != agyID {
		t.Fatalf("written down: %+v", entry)
	}
}

func TestAnAnswerInAnotherConversationIsDropped(t *testing.T) {
	r, _ := testRunner(t)
	if _, err := r.sessions.assistant.minted(cockpitID, firstID); err != nil {
		t.Fatal(err)
	}
	if _, err := parse(t, r, cockpitID, toolTurn); err == nil || !strings.Contains(err.Error(), "different conversation") {
		t.Fatalf("err = %v", err)
	}
}

func TestAgysFailuresAreNamed(t *testing.T) {
	r, _ := testRunner(t)
	record := func(message string) string {
		line, _ := json.Marshal(map[string]any{"event": "result", "result": map[string]any{"conversation_id": "", "status": "ERROR", "error": message, "finished_reason": "error"}})
		return string(line)
	}
	_, err := parse(t, r, cockpitID, record("invalid model selection (--model \"no-such-model\" --effort \"\"): model no-such-model is not recognized as a known model or custom model in settings\nAvailable models:\n  Gemini 4 Hydrogen (High)"))
	var refusal *assistant.Refusal
	if !errors.As(err, &refusal) || refusal.Kind != assistant.RefusalUnknownModel || !strings.Contains(err.Error(), "no-such-model") {
		t.Fatalf("unknown model: %v", err)
	}
	if err := r.sessions.assistant.begin(cockpitID, "cockpit check: Plan"); err != nil {
		t.Fatal(err)
	}
	if _, err := parse(t, r, cockpitID, record("authentication failed or timed out")); !errors.Is(err, assistant.ErrNotLoggedIn) {
		t.Fatalf("login gone: %v", err)
	}
	if _, ok := r.sessions.assistant.session(cockpitID); ok {
		t.Fatal("a session agy made no conversation for stays written down")
	}
	_, err = parse(t, r, cockpitID, record("rpc error: deadline exceeded "+strings.Repeat("frame ", 2000)))
	if err == nil || !strings.HasPrefix(err.Error(), "The coder could not finish this answer.") || len(err.Error()) > 600 {
		t.Fatalf("other failure: %d %v", len(err.Error()), err)
	}
	if _, err := parse(t, r, cockpitID, strings.Split(toolTurn, "\n")[2]); err == nil || !strings.Contains(err.Error(), "stopped before") {
		t.Fatalf("no result: %v", err)
	}
	p := r.Parse(cockpitID, make(chan assistant.Event, 1))
	if err := p.Diagnose(errors.New("exit 1"), "error: authentication failed or timed out"); !errors.Is(err, assistant.ErrNotLoggedIn) {
		t.Fatalf("diagnose: %v", err)
	}
}

// agy starts a turn without --model on its own default and names no model in
// the init record, also when its settings name none. The reading takes the
// model its transcript names for the answer the usage came with, and that
// model's window. A model the table does not know reads without a window, a
// transcript without the step without a model.
func TestATurnOnAgysDefaultModelReadsItsModelFromTheTranscript(t *testing.T) {
	turn := strings.Replace(toolTurn, `"model":"gemini-4-hydrogen-low",`, "", 1)
	unknown := strings.Replace(answerDate, `"model":"gemini-4-hydrogen-high"`, `"model":"gemini-9-unknown"`, 1)
	for name, c := range map[string]struct {
		steps  []string
		model  string
		window int
	}{
		"known":      {[]string{userDate, callDate, resultDate, answerDate}, "gemini-4-hydrogen-high", 1_048_576},
		"unknown":    {[]string{userDate, callDate, resultDate, unknown}, "gemini-9-unknown", 0},
		"other step": {[]string{userDate, callDate}, "", 0},
		"none":       {nil, "", 0},
	} {
		r, root := testRunner(t)
		if c.steps != nil {
			writeTranscript(t, root, agyID, c.steps...)
		}
		if err := r.sessions.assistant.begin(cockpitID, "Plan"); err != nil {
			t.Fatal(err)
		}
		events, err := parse(t, r, cockpitID, turn)
		if err != nil {
			t.Fatal(err)
		}
		var usage *assistant.ContextUsage
		for _, ev := range events {
			if ev.Kind == assistant.EventUsage {
				usage = ev.Usage
			}
		}
		if usage == nil || usage.Model != c.model || usage.Window != c.window || usage.Tokens != 2176+7828 {
			t.Fatalf("%s: usage = %+v", name, usage)
		}
	}
}

// A compaction is the checkpoint step, and the context it leaves is read by
// the next answer.
func TestACompactionIsReportedWithoutAReading(t *testing.T) {
	r, _ := testRunner(t)
	if _, err := r.sessions.assistant.minted(cockpitID, agyID); err != nil {
		t.Fatal(err)
	}
	events, err := parse(t, r, cockpitID, compactTurn)
	if err != nil {
		t.Fatal(err)
	}
	var compacted bool
	for _, ev := range events {
		if ev.Kind == assistant.EventUsage {
			t.Fatalf("a compaction reported a reading: %+v", ev.Usage)
		}
		if ev.Kind == assistant.EventCompact && ev.Compact.Outcome == assistant.CompactApplied {
			compacted = true
		}
	}
	if !compacted {
		t.Fatalf("events = %+v", events)
	}
}

// agy compacts whatever it is given, so the cockpit asks it nothing where no
// answer came since the last compaction.
func TestACompactionRunsOnlyAfterAnAnswer(t *testing.T) {
	r, root := testRunner(t)
	if _, err := r.sessions.assistant.minted(cockpitID, agyID); err != nil {
		t.Fatal(err)
	}
	user := `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\nhi\n</USER_REQUEST>"}`
	answer := `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"pong"}`
	checkpoint := `{"step_index":6,"source":"SYSTEM","type":"CHECKPOINT","status":"DONE","content":"# Resuming from a compaction"}`
	req := assistant.TurnRequest{SessionID: cockpitID, Resume: true, Workdir: "/ws", Model: "gemini-4-hydrogen-low"}

	writeTranscript(t, root, agyID, user, answer)
	cmd, err := r.CompactCommand(req)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"antigravity", "session-compact", "--model=gemini-4-hydrogen-low", "--", agyID}
	if cmd.Name != clirun.Executable() || !slices.Equal(cmd.Args, want) {
		t.Fatalf("compaction = %s %q, want %q", cmd.Name, cmd.Args, want)
	}
	writeTranscript(t, root, agyID, user, answer, checkpoint)
	if _, err := r.CompactCommand(req); !errors.Is(err, assistant.ErrNothingToCompact) {
		t.Fatalf("after a compaction: %v", err)
	}
	writeTranscript(t, root, agyID, user, answer, checkpoint, user, answer)
	if _, err := r.CompactCommand(req); err != nil {
		t.Fatalf("after the next answer: %v", err)
	}
}

// An assistant's conversation is listed under the id the assistant chose and
// the name it gave, so the coder lists keep it out like every assistant's,
// and its delete takes the conversation and the entry along.
func TestAnAssistantsConversationIsListedUnderItsOwnID(t *testing.T) {
	r, root := testRunner(t)
	project := t.TempDir()
	writeConversation(t, root, agyID, time.Now())
	writeSummaries(t, root, summaryFixture{id: agyID, preview: "Plan the week", workspaces: uri(project)})
	if r.SessionExists(cockpitID) {
		t.Fatal("a session nobody wrote down exists")
	}
	if err := r.sessions.assistant.begin(cockpitID, "cockpit check: Plan"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.sessions.assistant.minted(cockpitID, agyID); err != nil {
		t.Fatal(err)
	}
	list := r.sessions.List()
	if len(list) != 1 || list[0].SessionID != cockpitID || list[0].Name != "cockpit check: Plan" || !assistant.IsCheckSession(list[0].Name) {
		t.Fatalf("list = %+v", list)
	}
	if !r.SessionExists(cockpitID) {
		t.Fatal("the session does not exist")
	}
	var cleaned []string
	r.sessions.remove = func(id string) error {
		cleaned = append(cleaned, id)
		return os.Remove(filepath.Join(root, conversationsDir, id+".db"))
	}
	if err := r.DeleteSession(cockpitID); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cleaned, []string{agyID}) || r.SessionExists(cockpitID) {
		t.Fatalf("cleaned %q, exists %v", cleaned, r.SessionExists(cockpitID))
	}
	if _, ok := r.sessions.assistant.session(cockpitID); ok {
		t.Fatal("the deleted session stays written down")
	}
}

// agy writes its help to standard error (1.5.30), the probe reads it there.
func TestTheProbeReadsAgysHelpOnStandardError(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf 'Usage of agy:\\n  --conversation\\n  --disable-slash-commands\\n  --output-format\\n  --print\\n  --dangerously-skip-permissions\\n' >&2\n"
	if err := os.WriteFile(filepath.Join(dir, "agy"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if !probeAssistant() {
		t.Fatal("the probe missed flags agy wrote to standard error")
	}
	help := &cappedText{max: 4}
	if n, _ := help.Write([]byte("Usage of agy")); n != 12 || help.b.String() != "Usag" {
		t.Fatalf("capped to %q", help.b.String())
	}
}
