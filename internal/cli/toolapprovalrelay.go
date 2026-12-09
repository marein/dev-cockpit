package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/config"
	"github.com/spf13/cobra"
)

// newToolApprovalRelayCommand is what a claude turn runs behind, see
// assistant.ToolApprovalRelay: it starts claude with its permission prompts on
// its standard streams, hands it the prompt as its first message and asks the
// user about every tool call claude asks about. It runs inside the detached
// turn, so a restart of the server breaks off only the question in flight. It
// runs the program it is handed, so it stands outside the assistant group: a
// turn may run its wrapper without asking anybody, and must not reach this
// through it. It is nobody's command to type.
func newToolApprovalRelayCommand() *cobra.Command {
	opts := inspectOptions{stateDir: config.DefaultStateDir}
	cmd := &cobra.Command{
		Use:    assistant.ToolApprovalRelayCommand + " --as <id> -- <prompt> <program> [args...]",
		Short:  "Run a turn's coder and ask the user about its tool calls",
		Hidden: true,
		Args:   cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ask := func(call toolCall) toolVerdict { return askToolApproval(opts, call) }
			code, err := relayTurn(args[0], args[1:], cmd.OutOrStdout(), ask)
			if err != nil {
				return err
			}
			if code != 0 {
				os.Exit(clampExit(code))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&opts.stateDir, "state-dir", opts.stateDir, "directory for dev-cockpit state files")
	cmd.Flags().StringVar(&opts.assistantID, "as", "", "the assistant whose turn this is, its id")
	return cmd
}

// relayTurn runs argv, sends it prompt and copies its output to out, all but
// the control messages, which it answers. It answers the program's exit code.
func relayTurn(prompt string, argv []string, out io.Writer, ask func(toolCall) toolVerdict) (int, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), sessionStateEvents+"=1")
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return 1, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return 1, err
	}
	if err := cmd.Start(); err != nil {
		return 1, err
	}
	r := &relay{in: stdin, ask: ask}
	r.send(map[string]any{"type": "control_request", "request_id": "dev-cockpit-init", "request": map[string]any{"subtype": "initialize"}})
	r.send(map[string]any{"type": "user", "session_id": "", "parent_tool_use_id": nil, "message": map[string]any{"role": "user", "content": prompt}})
	r.copy(stdout, out)
	r.close()
	if err := cmd.Wait(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode(), nil
		}
		return 1, err
	}
	return 0, nil
}

// sessionStateEvents makes claude report its session state. A turn's last
// record is the idle claude reports once it runs no turn and has none queued:
// a background shell that ends while claude writes its answer queues a turn
// for its notice before that answer's result, and claude asks about that
// turn's tool calls over the same input.
const sessionStateEvents = "CLAUDE_CODE_EMIT_SESSION_STATE_EVENTS"

// relay is one turn's side of claude's standard streams.
type relay struct {
	mu     sync.Mutex
	in     io.WriteCloser
	closed bool
	ask    func(toolCall) toolVerdict
	// tasks is how many background tasks claude last reported running, of any
	// kind. claude reports idle while a shell still runs, and claude stops no
	// task at the end of its input, it waits for it and starts a turn for its
	// notice, so the input stays open while one runs.
	tasks int
	// states is whether claude reports its session state. A claude that does
	// not ends with a result while it lists no task, where a question of a
	// notice turn that result did not wait for finds the input closed.
	states bool
}

// relayRecord is what the relay reads of a line of claude's output.
type relayRecord struct {
	Type      string            `json:"type"`
	Subtype   string            `json:"subtype"`
	State     string            `json:"state"`
	RequestID string            `json:"request_id"`
	Request   json.RawMessage   `json:"request"`
	Tasks     []json.RawMessage `json:"tasks"`
}

// copy reads claude's output to its end. A turn ends once claude reports idle
// while it lists no background task: claude then gets the end of its input
// and finishes.
func (r *relay) copy(from io.Reader, to io.Writer) {
	lines := bufio.NewReaderSize(from, 64<<10)
	for {
		line, err := lines.ReadBytes('\n')
		if len(line) > 0 {
			r.line(line, to)
		}
		if err != nil {
			return
		}
	}
}

func (r *relay) line(line []byte, to io.Writer) {
	var rec relayRecord
	if json.Unmarshal(line, &rec) != nil {
		_, _ = to.Write(line)
		return
	}
	switch rec.Type {
	case "control_request":
		r.control(rec.RequestID, rec.Request)
		return
	case "control_response", "control_cancel_request":
		return
	case "system":
		switch rec.Subtype {
		case "background_tasks_changed":
			r.tasks = len(rec.Tasks)
		case "session_state_changed":
			r.states = true
		}
	}
	_, _ = to.Write(line)
	idle := rec.Subtype == "session_state_changed" && rec.State == "idle"
	if r.tasks == 0 && (idle || rec.Type == "result" && !r.states) {
		r.close()
	}
}

// canUseTool is a permission prompt as claude sends it. On a call only the
// user can answer, a connector tool, claude 2.1.340 sends requires_user_interaction
// and suppress_always_allow_rule both as true, on an ordinary call neither, see
// interactive.
type canUseTool struct {
	Subtype       string          `json:"subtype"`
	Tool          string          `json:"tool_name"`
	Input         json.RawMessage `json:"input"`
	ID            string          `json:"tool_use_id"`
	Interaction   json.RawMessage `json:"requires_user_interaction"`
	NoAlwaysAllow json.RawMessage `json:"suppress_always_allow_rule"`
}

// control answers one of claude's control requests. A permission prompt is
// asked on its own, so a background task's question stands beside the main
// turn's; any other request is refused, the turn registered nothing it asks.
func (r *relay) control(id string, raw json.RawMessage) {
	var req canUseTool
	if json.Unmarshal(raw, &req) != nil || req.Subtype != "can_use_tool" {
		r.send(map[string]any{"type": "control_response", "response": map[string]any{
			"subtype": "error", "request_id": id, "error": "The cockpit does not answer this request.",
		}})
		return
	}
	go func() {
		verdict := toolVerdict{Behavior: "deny", Message: toolHookUnread}
		if req.Tool != "" {
			verdict = r.ask(toolCall{Name: req.Tool, Input: req.Input, ID: req.ID, Interactive: interactive(req.Interaction) || interactive(req.NoAlwaysAllow)})
		}
		answer := map[string]any{"behavior": "deny", "message": verdict.Message}
		if verdict.Behavior == "allow" {
			answer = map[string]any{"behavior": "allow", "updatedInput": verdict.UpdatedInput}
		}
		r.send(map[string]any{"type": "control_response", "response": map[string]any{
			"subtype": "success", "request_id": id, "response": answer,
		}})
	}()
}

// interactive reads one of the two fields that mark a call only the user can
// answer. A call either marks is asked every time, so a stored allow keeps
// off such a tool should a later claude drop one of them. Missing, null and
// false leave the call ordinary, which the box and a tool allowed for good
// answer; any other value marks it, so a shape claude may send later fails
// closed.
func interactive(field json.RawMessage) bool {
	switch string(field) {
	case "", "null", "false":
		return false
	}
	return true
}

// send writes one message to claude, whole on its line. Once the input is
// closed an answer has nobody waiting for it any more.
func (r *relay) send(msg map[string]any) {
	line, err := json.Marshal(msg)
	if err != nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.closed {
		_, _ = r.in.Write(append(line, '\n'))
	}
}

func (r *relay) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.closed {
		r.closed = true
		_ = r.in.Close()
	}
}
