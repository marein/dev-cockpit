package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
)

// fakeClaude takes the relay's first two messages, asks about one call, echoes
// the prompt and the answer it got in a result, and waits for the end of its
// input before it exits with 3. Like claude it reports its session state only
// when asked to.
const fakeClaude = `state() { [ "$CLAUDE_CODE_EMIT_SESSION_STATE_EVENTS" = 1 ] && echo "{\"type\":\"system\",\"subtype\":\"session_state_changed\",\"state\":\"$1\"}"; }
read init
read user
state running
echo '{"type":"control_request","request_id":"r1","request":{"subtype":"can_use_tool","tool_name":"mcp__connector__whoami","input":{"q":1},"tool_use_id":"toolu_1","requires_user_interaction":true}}'
read answer
echo "{\"type\":\"result\",\"user\":$user,\"answer\":$answer}"
state idle
cat > /dev/null
exit 3`

// A turn runs its program behind the relay: the prompt arrives as the first
// user message, a permission prompt is asked of the cockpit and answered on
// the program's input, the control lines stay out of the turn's output, the
// program reports its session state, the input ends once it reported idle and
// the program's exit code is the relay's.
func TestTheRelayRunsATurnAndAnswersItsPermissionPrompts(t *testing.T) {
	var asked []toolCall
	ask := func(call toolCall) toolVerdict {
		asked = append(asked, call)
		return toolVerdict{Behavior: "allow", UpdatedInput: call.Input}
	}
	var out bytes.Buffer
	code, err := relayTurn("--hello", []string{"sh", "-c", fakeClaude}, &out, ask)
	if err != nil || code != 3 {
		t.Fatalf("want the program's exit code 3, got %d, %v", code, err)
	}
	if len(asked) != 1 || asked[0].Name != "mcp__connector__whoami" || asked[0].ID != "toolu_1" || string(asked[0].Input) != `{"q":1}` || !asked[0].Interactive {
		t.Fatalf("the cockpit was asked %+v", asked)
	}
	var result struct {
		Type string `json:"type"`
		User struct {
			Type    string `json:"type"`
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"user"`
		Answer struct {
			Type     string `json:"type"`
			Response struct {
				Subtype   string         `json:"subtype"`
				RequestID string         `json:"request_id"`
				Response  map[string]any `json:"response"`
			} `json:"response"`
		} `json:"answer"`
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], `"state":"running"`) || !strings.Contains(lines[2], `"state":"idle"`) {
		t.Fatalf("want the result between the session states in the output, got %q", out.String())
	}
	if err := json.Unmarshal([]byte(lines[1]), &result); err != nil {
		t.Fatalf("want the result in the output, got %q: %v", lines[1], err)
	}
	if result.User.Type != "user" || result.User.Message.Content != "--hello" {
		t.Fatalf("the prompt arrived as %+v", result.User)
	}
	a := result.Answer
	if a.Type != "control_response" || a.Response.Subtype != "success" || a.Response.RequestID != "r1" || a.Response.Response["behavior"] != "allow" {
		t.Fatalf("the permission prompt was answered %+v", a)
	}
	if input, _ := a.Response.Response["updatedInput"].(map[string]any); input["q"] != float64(1) {
		t.Fatalf("want the input handed back as it came, got %+v", a.Response.Response)
	}
}

// relayOn is a relay whose answers land, a line each, in the channel the test
// reads, the way claude reads its input while it writes.
func relayOn(t *testing.T, ask func(toolCall) toolVerdict) (*relay, <-chan []byte) {
	t.Helper()
	r, w := io.Pipe()
	t.Cleanup(func() { _ = r.Close() })
	lines := make(chan []byte, 16)
	go func() {
		s := bufio.NewScanner(r)
		for s.Scan() {
			lines <- append([]byte(nil), s.Bytes()...)
		}
	}()
	return &relay{in: w, ask: ask}, lines
}

func readAnswer(t *testing.T, lines <-chan []byte) map[string]any {
	t.Helper()
	var line []byte
	select {
	case line = <-lines:
	case <-time.After(10 * time.Second):
		t.Fatal("the relay answered nothing")
	}
	var msg struct {
		Response map[string]any `json:"response"`
	}
	if err := json.Unmarshal(line, &msg); err != nil {
		t.Fatalf("the relay answered %q: %v", line, err)
	}
	return msg.Response
}

// A call claude leaves unmarked, or marks null or false, is an ordinary one a
// tool allowed for good may answer. Either field as true asks the user every
// time, and so does any other value: what the relay does not know fails
// closed.
func TestOnlyAMarkedOrUnknownInteractionIsAskedEveryTime(t *testing.T) {
	var mu sync.Mutex
	got := map[string]bool{}
	r, answers := relayOn(t, func(call toolCall) toolVerdict {
		mu.Lock()
		got[call.ID] = call.Interactive
		mu.Unlock()
		return toolVerdict{Behavior: "deny", Message: "The user denied this tool call."}
	})
	fields := map[string]string{
		"t_missing":  ``,
		"t_both":     `,"requires_user_interaction":true,"suppress_always_allow_rule":true`,
		"t_suppress": `,"suppress_always_allow_rule":true`,
		"t_s_false":  `,"suppress_always_allow_rule":false`,
		"t_s_string": `,"suppress_always_allow_rule":"false"`,
		"t_null":     `,"requires_user_interaction":null`,
		"t_false":    `,"requires_user_interaction":false`,
		"t_true":     `,"requires_user_interaction":true`,
		"t_string":   `,"requires_user_interaction":"false"`,
		"t_number":   `,"requires_user_interaction":0`,
		"t_object":   `,"requires_user_interaction":{}`,
	}
	for id, field := range fields {
		r.line([]byte(`{"type":"control_request","request_id":"`+id+`","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{},"tool_use_id":"`+id+`"`+field+`}}`+"\n"), io.Discard)
		answer := readAnswer(t, answers)
		if answer["subtype"] != "success" || answer["response"].(map[string]any)["message"] != "The user denied this tool call." {
			t.Fatalf("want the denial passed on, got %+v", answer)
		}
	}
	want := map[string]bool{"t_missing": false, "t_null": false, "t_false": false, "t_s_false": false, "t_true": true, "t_suppress": true, "t_both": true, "t_string": true, "t_s_string": true, "t_number": true, "t_object": true}
	mu.Lock()
	defer mu.Unlock()
	for id, interactive := range want {
		if got[id] != interactive {
			t.Fatalf("want %s interactive %v, got %v", id, interactive, got)
		}
	}
}

// A request the relay cannot read, or one that is no permission prompt, never
// lets anything run: a prompt without its tool is denied unasked, any other
// request refused.
func TestTheRelayAllowsNothingItCannotRead(t *testing.T) {
	r, answers := relayOn(t, func(call toolCall) toolVerdict {
		t.Errorf("asked about %+v", call)
		return toolVerdict{Behavior: "allow"}
	})
	r.line([]byte(`{"type":"control_request","request_id":"x1","request":{"subtype":"can_use_tool","input":{}}}`+"\n"), io.Discard)
	if answer := readAnswer(t, answers); answer["response"].(map[string]any)["behavior"] != "deny" {
		t.Fatalf("want a call without its tool denied, got %+v", answer)
	}
	r.line([]byte(`{"type":"control_request","request_id":"x2","request":{"subtype":"hook_callback"}}`+"\n"), io.Discard)
	if answer := readAnswer(t, answers); answer["subtype"] != "error" || answer["request_id"] != "x2" {
		t.Fatalf("want another request refused, got %+v", answer)
	}
}

// Each order claude 2.1.340 ends a turn in: every question reaches the
// cockpit, and the input closes at the idle claude reports while it lists no
// background task, never before. A shell that ends while claude writes its
// answer reports the empty list before that answer and claude asks in the
// turn for its notice, tasks that end together may leave a notice turn empty,
// and claude reports no idle while a background agent runs.
func TestTheInputClosesOnceClaudeIsIdleWithNoTaskListed(t *testing.T) {
	const (
		running = `{"type":"system","subtype":"session_state_changed","state":"running"}`
		idle    = `{"type":"system","subtype":"session_state_changed","state":"idle"}`
		shell   = `{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"b","task_type":"local_bash"}]}`
		shells  = `{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"b","task_type":"local_bash"},{"task_id":"c","task_type":"local_bash"}]}`
		agent   = `{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"a","task_type":"local_agent"}]}`
		none    = `{"type":"system","subtype":"background_tasks_changed","tasks":[]}`
		result  = `{"type":"result","subtype":"success"}`
		ask     = "ask"
	)
	orders := map[string][]string{
		"no task":                      {running, ask, result, idle},
		"shell ends after the answer":  {running, shell, result, idle, none, running, ask, result, idle},
		"shell ends during the answer": {running, shell, none, result, ask, result, idle},
		"tasks end together":           {running, shells, shell, none, result, result, ask, ask, result, idle},
		"background agent asks":        {running, agent, result, ask, none, result, result, idle},
	}
	for name, order := range orders {
		r, answers := relayOn(t, func(call toolCall) toolVerdict {
			return toolVerdict{Behavior: "allow", UpdatedInput: call.Input}
		})
		for i, rec := range order {
			if r.closed {
				t.Fatalf("%s: the input closed before record %d", name, i)
			}
			if rec != ask {
				r.line([]byte(rec+"\n"), io.Discard)
				continue
			}
			id := fmt.Sprintf("p%d", i)
			r.line([]byte(`{"type":"control_request","request_id":"`+id+`","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"date"},"tool_use_id":"toolu_`+id+`"}}`+"\n"), io.Discard)
			if answer := readAnswer(t, answers); answer["request_id"] != id || answer["response"].(map[string]any)["behavior"] != "allow" {
				t.Fatalf("%s: want question %s answered, got %+v", name, id, answer)
			}
		}
		if !r.closed {
			t.Fatalf("%s: the input stayed open after claude reported idle", name)
		}
	}
}

// A claude that reports no session state ends at a result while it lists no
// background task of any kind, so a question once a task ended after the
// answer still comes over an open input.
func TestWithoutSessionStatesTheInputClosesAtAResultWithNoTaskListed(t *testing.T) {
	for _, task := range []string{`{"task_id":"b","task_type":"local_bash"}`, `{"task_id":"a","task_type":"local_agent"}`, `{"task_id":"c","task_type":"monitor_mcp"}`, `{"task_id":"d","task_type":"some_new_kind"}`, `{"task_id":"e"}`} {
		var asked []string
		r, answers := relayOn(t, func(call toolCall) toolVerdict {
			asked = append(asked, call.Name)
			return toolVerdict{Behavior: "allow", UpdatedInput: call.Input}
		})
		var out bytes.Buffer
		r.line([]byte(`{"type":"system","subtype":"background_tasks_changed","tasks":[`+task+`]}`+"\n"), &out)
		r.line([]byte(`{"type":"result","result":"started"}`+"\n"), &out)
		if r.closed {
			t.Fatalf("the input closed while %s ran", task)
		}
		r.line([]byte(`{"type":"system","subtype":"background_tasks_changed","tasks":[]}`+"\n"), &out)
		r.line([]byte(`{"type":"control_request","request_id":"p1","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"date"},"tool_use_id":"toolu_p1"}}`+"\n"), &out)
		if answer := readAnswer(t, answers); answer["request_id"] != "p1" || answer["response"].(map[string]any)["behavior"] != "allow" {
			t.Fatalf("want the question after %s ended answered, got %+v", task, answer)
		}
		if r.closed || len(asked) != 1 || asked[0] != "Bash" {
			t.Fatalf("after %s ended the cockpit was asked %v, input closed %v", task, asked, r.closed)
		}
		r.line([]byte(`{"type":"result","result":"Tue Dec  9"}`+"\n"), &out)
		if !r.closed {
			t.Fatalf("the input stayed open after the last answer, once %s ended", task)
		}
		if strings.Count(out.String(), "\n") != 4 {
			t.Fatalf("want every record but the question in the output, got %q", out.String())
		}
	}
}

// The relay runs the program it is handed, so the wrapper a turn may run
// without asking cannot reach it: the assistant group knows no such command
// and runs nothing. The cockpit starts it by the binary itself.
func TestTheWrapperCannotReachTheRelay(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	group := newAssistantCommand()
	group.SetArgs([]string{"--state-dir", t.TempDir(), "--as", "a1", assistant.ToolApprovalRelayCommand, "--", "x", "sh", "-c", "touch " + marker})
	group.SetOut(io.Discard)
	group.SetErr(io.Discard)
	if err := group.Execute(); err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Fatalf("want the assistant group to refuse the relay, got %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the wrapper ran a program through the relay")
	}
	root := newRootCommand()
	found, _, err := root.Find([]string{assistant.ToolApprovalRelayCommand, "--as", "a1", "--", "x", "sh"})
	if err != nil || found.Name() != assistant.ToolApprovalRelayCommand || found.Flags().Lookup("state-dir") == nil || found.Flags().Lookup("as") == nil {
		t.Fatalf("want the relay at the root with its own flags, got %v, %v", found, err)
	}
}
