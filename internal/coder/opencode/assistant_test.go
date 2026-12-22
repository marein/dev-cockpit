package opencode

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
)

const cockpitID = "11111111-2222-4333-8444-555555555555"
const nativeID = "ses_fc6374637ffeU6S5j7RziNAGjI"

// testRunner is the runner over a store that already maps the conversation:
// the pre-created session carries the cockpit's id in its metadata, which is
// what every turn resolves through.
func testRunner(t *testing.T) *runner {
	t.Helper()
	return &runner{
		sessions: fixtureRepository(t, sessionFixtures),
		create: func(newSession) (string, error) {
			t.Fatal("this turn must not create a session")
			return "", nil
		},
	}
}

// Fixture lines recorded from `opencode run --format json` on 2.6.4.
func stepStartLine(session string) string {
	return `{"type":"step_start","timestamp":1797915278290,"sessionID":"` + session + `","part":{"id":"prt_0","sessionID":"` + session + `","messageID":"msg_1","type":"step-start","snapshot":"4b825dc6"}}`
}

func textLine(session, message, text string) string {
	return `{"type":"text","timestamp":1797915267409,"sessionID":"` + session + `","part":{"id":"prt_1","sessionID":"` + session + `","messageID":"` + message + `","type":"text","text":"` + text + `","time":{"start":1797915267407,"end":1797915267409}}}`
}

func toolLine(session, tool string) string {
	return `{"type":"tool_use","timestamp":1797915278426,"sessionID":"` + session + `","part":{"partID":"prt_2","sessionID":"` + session + `","messageID":"msg_1","type":"tool","id":"call_1","tool":"` + tool + `","state":{"status":"completed","input":{},"output":"","title":"` + tool + `"}}}`
}

func stepFinishLine(session, reason string) string {
	return `{"type":"step_finish","timestamp":1797915267416,"sessionID":"` + session + `","part":{"id":"prt_3","sessionID":"` + session + `","messageID":"msg_1","type":"step-finish","reason":"` + reason + `","snapshot":"4b825dc6","cost":0,"tokens":{"input":4500,"output":40,"reasoning":0,"cache":{"read":1500,"write":0}}}}`
}

func errorLine(session, fields string) string {
	return `{"type":"error","timestamp":1797915440999,"sessionID":"` + session + `","error":{` + fields + `}}`
}

// runTurn feeds one output fixture through the runner's parser, line by line,
// the way the assistant reads the file a turn writes.
func runTurn(t *testing.T, r *runner, fixture string) []assistant.Event {
	t.Helper()
	out := make(chan assistant.Event, 256)
	parser := r.Parse(cockpitID, out)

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
	// Finishing is what reads the context reading, so the channel is drained
	// once more: it is the only event that arrives after the last line.
	drain()
	if err != nil {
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

// The first turn creates the session through opencode's own API, because run
// cannot create one under a caller's id: the conversation's id goes into the
// metadata and opencode's own id into the argv.
func TestTheFirstTurnCreatesTheSessionAhead(t *testing.T) {
	var gotTitle, gotCockpit string
	r := &runner{
		sessions: fixtureRepository(t, sessionFixtures),
		create: func(draft newSession) (string, error) {
			gotTitle, gotCockpit = draft.Title, draft.CockpitID
			return "ses_fresh", nil
		},
	}
	cmd, err := r.Command(assistant.TurnRequest{
		SessionID: "99999999-2222-4333-8444-555555555555",
		Title:     "A conversation title",
		Workdir:   t.TempDir(),
		Prompt:    "hello",
	})
	if err != nil {
		t.Fatalf("command: %v", err)
	}
	if gotTitle != "A conversation title" || gotCockpit != "99999999-2222-4333-8444-555555555555" {
		t.Fatalf("created %q for %q, want the conversation's name and id", gotTitle, gotCockpit)
	}
	argv := strings.Join(append([]string{cmd.Name}, cmd.Args...), " ")
	for _, want := range []string{"opencode run --standalone", "--session ses_fresh", "--format json", "--auto", "-- hello"} {
		if !strings.Contains(argv, want) {
			t.Fatalf("want %q in the first turn argv, got %q", want, argv)
		}
	}
}

// A creation that fails has to fail the turn: without the session there is
// nothing the run could resume.
func TestAFailedCreationFailsTheTurn(t *testing.T) {
	r := &runner{
		sessions: fixtureRepository(t, sessionFixtures),
		create: func(newSession) (string, error) {
			return "", errors.New("no server")
		},
	}
	if _, err := r.Command(assistant.TurnRequest{SessionID: "99999999-2222-4333-8444-555555555555", Prompt: "hello"}); err == nil {
		t.Fatal("want the creation failure reported")
	}
}

// A resumed turn runs against opencode's own id, resolved through the
// metadata the creation left on the session.
func TestAResumedTurnResolvesTheCockpitId(t *testing.T) {
	cmd, err := testRunner(t).Command(assistant.TurnRequest{
		SessionID: cockpitID,
		Resume:    true,
		Workdir:   t.TempDir(),
		Prompt:    "hello",
	})
	if err != nil {
		t.Fatalf("command: %v", err)
	}
	argv := strings.Join(cmd.Args, " ")
	if !strings.Contains(argv, "--session "+nativeID) {
		t.Fatalf("want opencode's own id in the argv, got %q", argv)
	}
	if strings.Contains(argv, cockpitID) {
		t.Fatalf("the cockpit's id means nothing to opencode, got %q", argv)
	}
}

// A prompt is text, whatever it starts with. run's message is positional, so
// it goes behind the end of options separator, which run leaves out of the
// message.
func TestATurnCarriesADashLeadingPromptAsText(t *testing.T) {
	for name, prompt := range map[string]string{
		"a php option somebody pasted": "-dxdebug.idekey=PHPSTORM",
		"a long flag":                  "--help",
		"a bare dash":                  "-",
		"an ordinary prompt":           "Fix the login redirect",
	} {
		cmd, err := testRunner(t).Command(assistant.TurnRequest{
			SessionID: cockpitID, Resume: true, Workdir: t.TempDir(), Prompt: prompt,
		})
		if err != nil {
			t.Fatalf("%s: command: %v", name, err)
		}
		if len(cmd.Args) < 2 || cmd.Args[len(cmd.Args)-2] != "--" || cmd.Args[len(cmd.Args)-1] != prompt {
			t.Fatalf("%s: want the prompt last behind the separator, got %v", name, cmd.Args)
		}
	}
}

// A run cancels a question and has the model go on with an assumption. So every
// turn takes the tool away through opencode's config environment, exactly this
// JSON, which is what 2.6.4 was verified against, and the model asks in text.
func TestATurnTakesTheQuestionToolAway(t *testing.T) {
	cmd, err := testRunner(t).Command(assistant.TurnRequest{
		SessionID: cockpitID, Resume: true, Workdir: t.TempDir(), Prompt: "hello",
	})
	if err != nil {
		t.Fatalf("command: %v", err)
	}
	const want = `OPENCODE_CONFIG_CONTENT={"permissions":[{"action":"question","resource":"*","effect":"deny"}]}`
	if len(cmd.Env) != 1 || cmd.Env[0] != want {
		t.Fatalf("want the environment %q, got %v", want, cmd.Env)
	}
	if !json.Valid([]byte(assistantConfig)) {
		t.Fatal("the config has to be valid JSON")
	}
}

func TestSessionExistsAnswersUnderTheCockpitId(t *testing.T) {
	r := testRunner(t)
	if !r.SessionExists(cockpitID) {
		t.Fatal("the mapped conversation has to exist under the cockpit's id")
	}
	if r.SessionExists("99999999-2222-4333-8444-555555555555") {
		t.Fatal("an unknown id must not exist")
	}
}

// Every text record is a block of its own in this output format, so the
// blank line between two of them comes out of the records and never out of
// the text.
func TestTextPartsKeepTheirBlankLine(t *testing.T) {
	fixture := strings.Join([]string{
		textLine(nativeID, "msg_1", "Water carries life."),
		toolLine(nativeID, "shell"),
		stepFinishLine(nativeID, "tool-calls"),
		textLine(nativeID, "msg_2", "Fire demands respect."),
		stepFinishLine(nativeID, "stop"),
	}, "\n")
	events := runTurn(t, testRunner(t), fixture)
	if err := errorOf(events); err != nil {
		t.Fatalf("want a clean turn, got %v", err)
	}
	if got := textOf(events); got != "Water carries life.\n\nFire demands respect." {
		t.Fatalf("want the two blocks apart, got %q", got)
	}
	var tools []string
	for _, ev := range events {
		if ev.Kind == assistant.EventTool {
			tools = append(tools, ev.Text)
		}
	}
	if strings.Join(tools, ",") != "shell" {
		t.Fatalf("want the tool named, got %v", tools)
	}
}

// A single block keeps its own ends: nothing in front of the turn's first
// text and nothing behind its last.
func TestASingleBlockStaysUntouched(t *testing.T) {
	fixture := textLine(nativeID, "msg_1", "ok") + "\n" + stepFinishLine(nativeID, "stop")
	if got := textOf(runTurn(t, testRunner(t), fixture)); got != "ok" {
		t.Fatalf("want the answer untouched at both ends, got %q", got)
	}
}

// The run writes no closing record at all: its own end is the step that
// finished with a reason that does not hand on into a tool call. A run that
// stops earlier was killed mid-turn.
func TestATurnWithoutItsEndFails(t *testing.T) {
	events := runTurn(t, testRunner(t), textLine(nativeID, "msg_1", "half"))
	err := errorOf(events)
	if err == nil || !strings.Contains(err.Error(), "stopped before it finished") {
		t.Fatalf("want the missing end named, got %v", err)
	}

	events = runTurn(t, testRunner(t), textLine(nativeID, "msg_1", "half")+"\n"+stepFinishLine(nativeID, "tool-calls"))
	if errorOf(events) == nil {
		t.Fatal("a step that handed on into a tool call is not an end")
	}
}

// A subagent works in the background and its result starts another step, which
// a retry of the provider can do as well: only the end of the newest step is
// the turn's.
func TestAStepAfterAnEndHasToEndItself(t *testing.T) {
	handedOn := []string{
		stepStartLine(nativeID),
		textLine(nativeID, "msg_1", "The subagent works."),
		stepFinishLine(nativeID, "stop"),
		`{"type":"background_wait","timestamp":1,"sessionID":"` + nativeID + `","jobs":[{"id":"job_1","kind":"subagent","title":"sub"}]}`,
		stepStartLine(nativeID),
		`{"type":"retry","timestamp":1,"sessionID":"` + nativeID + `","messageID":"msg_2","attempt":2,"nextRetryAt":2,"error":{"type":"provider.rate-limit","message":"slow down","status":429}}`,
	}
	if err := errorOf(runTurn(t, testRunner(t), strings.Join(handedOn, "\n"))); err == nil || !strings.Contains(err.Error(), "stopped before it finished") {
		t.Fatalf("want a turn cut off in its second step failed, got %v", err)
	}
	ended := append(handedOn, textLine(nativeID, "msg_2", "It is done."), stepFinishLine(nativeID, "stop"))
	events := runTurn(t, testRunner(t), strings.Join(ended, "\n"))
	if err := errorOf(events); err != nil {
		t.Fatalf("want a clean turn, got %v", err)
	}
	if got := textOf(events); got != "The subagent works.\n\nIt is done." {
		t.Fatalf("want both steps' text, got %q", got)
	}
}

// What a failed turn says, by the error record 2.6.4 ends it with. A missing
// login, a model and a variant opencode does not have are the cockpit's own
// refusals, everything else is opencode's message quoted once.
func TestAnErrorRecordFailsTheTurnInWords(t *testing.T) {
	const frame = "The coder could not finish this answer."
	for name, c := range map[string]struct {
		fields string
		want   error
		says   string
	}{
		"key the provider refuses": {`"type":"provider.auth","message":"Invalid key","status":401`, assistant.ErrNotLoggedIn, ""},
		"no key at all":            {`"type":"provider.auth","message":"Reconnect"`, assistant.ErrNotLoggedIn, ""},
		"no provider connected":    {`"type":"provider.no-route","message":"No model is available for session ` + nativeID + `"`, assistant.ErrNotLoggedIn, ""},
		"call the provider forbids": {`"type":"provider.auth","message":"Not enabled for this account","status":403`, nil,
			frame + " The coder said: Not enabled for this account"},
		"model it does not have": {`"type":"provider.no-route","message":"Model unavailable: openai/gpt-5"`, assistant.UnknownModel(""),
			"The coder does not know the model openai/gpt-5. Pick another at the ring button of this assistant."},
		"model without a provider": {`"type":"unknown","message":"Invalid model reference: fable"`, assistant.UnknownModel(""),
			"The coder does not know the model fable. Pick another at the ring button of this assistant."},
		"variant the model does not have": {`"type":"provider.no-route","message":"Variant unavailable for opencode/big-pickle: high"`, assistant.UnknownEffort("", ""),
			"The coder does not take the effort high with the model opencode/big-pickle. Pick another effort at the ring button of this assistant."},
		"model with a hint": {`"type":"provider.no-route","message":"Model unavailable: a/b. This provider has been deprecated; use c/b instead."`, nil,
			frame + " The coder said: Model unavailable: a/b. This provider has been deprecated; use c/b instead."},
		"free limit": {`"type":"provider.free-limit","message":"Free usage limit reached.","status":429,"response":{"body":"{}"}`, nil,
			frame + " The coder said: Free usage limit reached."},
		"no message": {`"type":"provider.internal","message":""`, nil, frame + " The coder said: provider.internal"},
		"no words":   {``, nil, frame},
	} {
		fixture := strings.Join([]string{textLine(nativeID, "msg_1", "half"), stepFinishLine(nativeID, "stop"), errorLine(nativeID, c.fields)}, "\n")
		err := errorOf(runTurn(t, testRunner(t), fixture))
		var refusal *assistant.Refusal
		switch {
		case err == nil:
			t.Errorf("%s: want the turn failed", name)
		case c.want != nil && !errors.Is(err, c.want):
			t.Errorf("%s: want %v, got %v", name, c.want, err)
		case c.want == nil && errors.As(err, &refusal):
			t.Errorf("%s: want no refusal, got %v", name, err)
		case c.says != "" && err.Error() != c.says:
			t.Errorf("%s: want %q, got %q", name, c.says, err)
		}
	}
}

func TestTurnRefusesAForeignSession(t *testing.T) {
	fixture := textLine("ses_somebodyelse", "msg_1", "hi") + "\n" + stepFinishLine("ses_somebodyelse", "stop")
	if errorOf(runTurn(t, testRunner(t), fixture)) == nil {
		t.Fatal("want a mismatched session id to fail the turn")
	}
}

// A line nobody can decode is logged and read past: the run keeps going after
// such a record, so the turn's outcome stays with the records the parser does
// evaluate. Noise alone still fails the turn, through the missing end.
func TestMalformedOutputIsReadPastAndTheEndDecides(t *testing.T) {
	fixture := "{not json at all}\n" + textLine(nativeID, "msg_1", "hi") + "\n" + stepFinishLine(nativeID, "stop")
	events := runTurn(t, testRunner(t), fixture)
	if err := errorOf(events); err != nil {
		t.Fatalf("want the noisy line skipped, got %v", err)
	}
	if got := textOf(events); got != "hi" {
		t.Fatalf("want the answer kept around the noise, got %q", got)
	}
	if errorOf(runTurn(t, testRunner(t), "{not json at all}")) == nil {
		t.Fatal("want a turn with nothing readable to fail")
	}
}

// The primary login path is the error record, decided in Line;
// Diagnose stays the fallback for a run that never got going and only spoke
// on standard error, read with the shared login pattern.
func TestDiagnoseNamesAMissingLogin(t *testing.T) {
	r := testRunner(t)
	parser := r.Parse(cockpitID, make(chan assistant.Event, 1))
	generic := errors.New("The coder stopped before it finished the answer.")
	if err := parser.Diagnose(generic, "Error: 401 Unauthorized, the provider rejected the request"); !errors.Is(err, assistant.ErrNotLoggedIn) {
		t.Fatalf("want the login sentinel, got %v", err)
	}
	if err := parser.Diagnose(generic, "panic: runtime error: index out of range"); err != nil {
		t.Fatalf("want a crash left unnamed, so the generic failure stands, got %v", err)
	}
}

func TestCapabilityCheckNamesTheFlagsItNeeds(t *testing.T) {
	for _, flag := range []string{"--standalone", "--session", "--model", "--format", "--auto"} {
		found := false
		for _, have := range assistantFlags {
			if have == flag {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("%s is part of every turn, so its absence must disable conversation", flag)
		}
	}
}

// usageRunner is a runner whose store also answers the usage query: the
// context reading is not on the run's output at all, it stands on the newest
// assistant message in opencode's store.
func usageRunner(t *testing.T, usage []map[string]any) *runner {
	t.Helper()
	base := fixtureRepository(t, sessionFixtures)
	plain := base.query
	base.query = func(sql string) ([]byte, error) {
		if strings.Contains(sql, "AS tokens") {
			data, err := json.Marshal(usage)
			if err != nil {
				t.Fatal(err)
			}
			return data, nil
		}
		return plain(sql)
	}
	return &runner{sessions: base}
}

func usageOf(events []assistant.Event) assistant.ContextUsage {
	for _, ev := range events {
		if ev.Kind == assistant.EventUsage && ev.Usage != nil {
			return *ev.Usage
		}
	}
	return assistant.ContextUsage{}
}

// opencode writes what a turn consumed onto the assistant message in its
// store, the provider and the model id apart; the window is what opencode's
// own model metadata says under the provider/model name, read out of the
// coder's cached list, so the reading fills the ring the way a claude turn's
// does.
func TestTurnReportsTheContextFromTheStore(t *testing.T) {
	r := usageRunner(t, []map[string]any{{"provider": "opencode", "model": "big-pickle", "tokens": 8471}})
	asked := ""
	r.window = func(model string) int {
		asked = model
		return 200_000
	}
	events := runTurn(t, r, textLine(nativeID, "msg_1", "ok")+"\n"+stepFinishLine(nativeID, "stop"))
	usage := usageOf(events)
	if usage.Tokens != 8471 || usage.Model != "opencode/big-pickle" {
		t.Fatalf("want the store's reading under the provider/model name, got %+v", usage)
	}
	if asked != "opencode/big-pickle" {
		t.Fatalf("want the window looked up under the provider/model name, got %q", asked)
	}
	if usage.Window != 200_000 || !usage.Known() || usage.Percent() != 4 {
		t.Fatalf("want the window the list names and the fill out of it, got %+v", usage)
	}
	if got := usage.PercentIn("opencode"); got != 4 {
		t.Fatalf("want the reading's own window kept on the later lookup, got %d", got)
	}
}

// A model the list does not hold, a list that never came back and a record
// without a provider all leave the window unknown: the tokens still travel,
// the ring shows no fill, and nothing is guessed.
func TestTurnLeavesAnUnknownWindowUnknown(t *testing.T) {
	cases := []struct {
		name   string
		row    map[string]any
		window func(string) int
		model  string
	}{
		{"model the list does not hold", map[string]any{"provider": "opencode", "model": "no-such", "tokens": 8471}, func(string) int { return 0 }, "opencode/no-such"},
		{"no list at all", map[string]any{"provider": "opencode", "model": "big-pickle", "tokens": 8471}, nil, "opencode/big-pickle"},
		// The list is keyed by the pair, so the bare model id of a record
		// without a provider reaches no entry, even one that would match
		// under its provider.
		{"record without a provider", map[string]any{"model": "big-pickle", "tokens": 8471}, func(model string) int {
			if model == "opencode/big-pickle" {
				return 200_000
			}
			return 0
		}, "big-pickle"},
	}
	for _, c := range cases {
		r := usageRunner(t, []map[string]any{c.row})
		r.window = c.window
		usage := usageOf(runTurn(t, r, textLine(nativeID, "msg_1", "ok")+"\n"+stepFinishLine(nativeID, "stop")))
		if usage.Tokens != 8471 || usage.Model != c.model {
			t.Fatalf("%s: want the tokens and the name as recorded, got %+v", c.name, usage)
		}
		if usage.Window != 0 || usage.Known() || usage.Percent() != 0 {
			t.Fatalf("%s: want no window and no fill, got %+v", c.name, usage)
		}
	}
}

// A session that recorded nothing reports nothing: the page keeps the number
// it had instead of showing a guess.
func TestTurnWithoutARecordReportsNothing(t *testing.T) {
	r := usageRunner(t, []map[string]any{})
	for _, ev := range runTurn(t, r, textLine(nativeID, "msg_1", "ok")+"\n"+stepFinishLine(nativeID, "stop")) {
		if ev.Kind == assistant.EventUsage {
			t.Fatalf("want no reading without a record, got %+v", ev.Usage)
		}
	}
}

// A model the turn names rides behind --model, before the end of options separator;
// a turn that names none carries no such flag, so opencode's own default
// stands as it always did.
func TestATurnCarriesTheModelBehindItsFlag(t *testing.T) {
	cmd, err := testRunner(t).Command(assistant.TurnRequest{SessionID: cockpitID, Resume: true, Workdir: t.TempDir(), Prompt: "hello", Model: "github-copilot/claude-haiku-4.5"})
	if err != nil {
		t.Fatalf("command: %v", err)
	}
	argv := strings.Join(append([]string{cmd.Name}, cmd.Args...), " ")
	if !strings.Contains(argv, " --model github-copilot/claude-haiku-4.5 -- hello") {
		t.Fatalf("want the model behind --model and before the prompt, got %q", argv)
	}
	cmd, err = testRunner(t).Command(assistant.TurnRequest{SessionID: cockpitID, Resume: true, Workdir: t.TempDir(), Prompt: "hello"})
	if err != nil {
		t.Fatalf("command: %v", err)
	}
	if slices.Contains(cmd.Args, "--model") {
		t.Fatalf("want no model flag on a turn that names none, got %v", cmd.Args)
	}
	// A check and a reaction come as a fresh session of their own with the
	// model the service resolved, the ring's chat pick where nothing narrower
	// stands, and that request builds the same flag behind the created
	// session.
	fresh := &runner{
		sessions: fixtureRepository(t, sessionFixtures),
		create: func(newSession) (string, error) {
			return "ses_fresh", nil
		},
	}
	held, err := fresh.Command(assistant.TurnRequest{SessionID: "99999999-2222-4333-8444-555555555555", Title: "cockpit check: readme-task", Workdir: t.TempDir(), Prompt: "check", Model: "fable"})
	if err != nil {
		t.Fatalf("command: %v", err)
	}
	argv = strings.Join(append([]string{held.Name}, held.Args...), " ")
	if !strings.Contains(argv, " --session ses_fresh ") || !strings.Contains(argv, " --model fable -- check") {
		t.Fatalf("want a check's fresh session started on the resolved model, got %q", argv)
	}
}

// A run without a model goes on with the session's own, at the variant an
// earlier turn picked. A turn without a level then names that model without
// one; a session that stands on none is left alone.
func TestATurnWithoutALevelLeavesTheVariantOfTheSession(t *testing.T) {
	for stored, want := range map[string]string{
		`{"id":"tiers","providerID":"local","variant":"high"}`:    "local/tiers",
		`{"id":"tiers","providerID":"local","variant":"default"}`: "",
		`{"id":"tiers","providerID":"local"}`:                     "",
		"":                                                        "",
	} {
		record := newRecord(t)
		if stored != "" {
			record.exec(`UPDATE session_v2 SET model = ?`, stored)
		}
		r := &runner{sessions: record.repository(), variants: listedVariants(modelEntry{Name: "local/tiers", Variants: []string{"high"}})}
		req := assistant.TurnRequest{SessionID: recordSession, Resume: true, Workdir: t.TempDir(), Prompt: "hello"}
		if got := modelFlag(t, r, req); got != want {
			t.Errorf("a session on %q: want --model %q, got %q", stored, want, got)
		}
		req.Model = "local/tiers"
		if got := modelFlag(t, r, req); got != "local/tiers" {
			t.Errorf("a session on %q: want the picked model alone, got %q", stored, got)
		}
		req.Effort = "high"
		if got := modelFlag(t, r, req); got != "local/tiers#high" {
			t.Errorf("a session on %q: want the picked level, got %q", stored, got)
		}
	}
}

func modelFlag(t *testing.T, r *runner, req assistant.TurnRequest) string {
	t.Helper()
	cmd, err := r.Command(req)
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.Index(cmd.Args, "--model"); i >= 0 {
		return cmd.Args[i+1]
	}
	return ""
}
