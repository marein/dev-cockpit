package antigravity

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/clirun"
	"github.com/marein/dev-cockpit/internal/coder"
)

// agy's print mode expands /compact only if its post login flag refresh wins a
// startup race against sending the message, otherwise /compact reaches the
// model as plain text (observed on 1.6.1). agy acp waits for that refresh
// inside session/load and advertises compact in available_commands_update
// before any prompt runs. So a compaction runs CompactHelper detached like a
// turn: it speaks ACP over stdio, checks that compact is advertised, runs
// /compact, verifies a new CHECKPOINT step in transcript_full.jsonl and writes
// one compaction record on stdout for the runner's parser.

// CompactHelper is the argv of that command behind the binary. Its names stand
// in the command line of a running compaction, so they never change.
var CompactHelper = []string{"antigravity", "session-compact"}

const (
	compactCommand     = "/compact"
	compactCommandKey  = "compact"
	stepCheckpoint     = "CHECKPOINT"
	compactRecordEvent = "compaction"
	compactApplied     = "applied"
	compactNothing     = "nothing"

	compactPatience = 15 * time.Minute
	acpCommandsWait = 15 * time.Second
	acpExitGrace    = 5 * time.Second
	acpLineLimit    = 1 << 20
	acpStderrLimit  = 64 << 10
)

var errACPEnded = errors.New("agy ended before the compaction did.")

type compactionRecord struct {
	Event          string `json:"event"`
	ConversationID string `json:"conversation_id"`
	Outcome        string `json:"outcome,omitempty"`
	Error          string `json:"error,omitempty"`
}

func (r *runner) CompactCommand(req assistant.TurnRequest) (assistant.Command, error) {
	if !req.Resume {
		return assistant.Command{}, errors.New("The conversation session does not exist.")
	}
	native, err := validSessionID(r.sessions.nativeID(req.SessionID))
	if err != nil {
		return assistant.Command{}, errors.New("The conversation session has no valid id.")
	}
	answered, err := answeredSinceCompaction(r.sessions.root, native)
	if err != nil {
		return assistant.Command{}, errors.New("agy's record of the conversation could not be read.")
	}
	if !answered {
		return assistant.Command{}, assistant.ErrNothingToCompact
	}
	if r.signedOut() {
		return assistant.Command{}, assistant.ErrNotLoggedIn
	}
	self := clirun.Executable()
	if self == "" {
		return assistant.Command{}, errors.New("The cockpit could not find its own binary.")
	}
	args := append([]string{}, CompactHelper...)
	if req.Model != "" {
		args = append(args, "--model="+req.Model)
	}
	args = append(args, "--", native)
	return assistant.Command{Name: self, Args: args}, nil
}

// CompactSession is the body of CompactHelper. It returns zero whenever the
// compaction record was written to out.
func CompactSession(sessionID, model string, out io.Writer) int {
	workdir, err := os.Getwd()
	rec := compactionRecord{Event: compactRecordEvent, ConversationID: sessionID}
	if err != nil {
		rec.Error = err.Error()
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), compactPatience)
		rec = compact(ctx, compactor{
			root:      filepath.Join(geminiRoot(), appDir),
			workdir:   workdir,
			signedOut: agySignedOut,
			talk:      overACP,
		}, sessionID, model)
		cancel()
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return 1
	}
	if _, err := fmt.Fprintf(out, "%s\n", line); err != nil {
		return 1
	}
	return 0
}

type compactor struct {
	root         string
	workdir      string
	signedOut    func() bool
	commandsWait time.Duration
	talk         func(ctx context.Context, workdir string, talk func(w io.Writer, r io.Reader, stop func()) error) error
}

func compact(ctx context.Context, c compactor, sessionID, model string) compactionRecord {
	rec := compactionRecord{Event: compactRecordEvent, ConversationID: sessionID}
	id, err := validSessionID(sessionID)
	if err != nil {
		rec.Error = err.Error()
		return rec
	}
	rec.ConversationID = id
	before, err := readCompactionState(c.root, id)
	if err != nil {
		rec.Error = "agy's record of the conversation could not be read: " + err.Error()
		return rec
	}
	if !before.answered {
		rec.Outcome = compactNothing
		return rec
	}
	if c.signedOut != nil && c.signedOut() {
		rec.Error = assistant.ErrNotLoggedIn.Error()
		return rec
	}
	wait := c.commandsWait
	if wait <= 0 {
		wait = acpCommandsWait
	}
	err = c.talk(ctx, c.workdir, func(w io.Writer, r io.Reader, stop func()) error {
		return compactOver(w, r, stop, id, c.workdir, model, wait)
	})
	switch {
	case ctx.Err() != nil:
		rec.Error = fmt.Sprintf("It took longer than %d minutes.", int(compactPatience.Minutes()))
		return rec
	case err != nil:
		rec.Error = err.Error()
		return rec
	}
	after, err := readCompactionState(c.root, id)
	if err != nil {
		rec.Error = "agy's record of the conversation could not be read: " + err.Error()
		return rec
	}
	if after.checkpoints <= before.checkpoints {
		rec.Error = "agy wrote no checkpoint for the compaction."
		return rec
	}
	rec.Outcome = compactApplied
	return rec
}

func overACP(ctx context.Context, workdir string, talk func(w io.Writer, r io.Reader, stop func()) error) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "agy", "acp", "--dangerously-skip-permissions")
	cmd.Dir = workdir
	cmd.WaitDelay = time.Second
	stderr := &cappedText{max: acpStderrLimit}
	cmd.Stderr = stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	err = talk(stdin, stdout, cancel)
	// Closing stdin lets agy acp flush the conversation and exit on its own
	// before we read transcript_full.jsonl.
	_ = stdin.Close()
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	select {
	case <-exited:
	case <-time.After(acpExitGrace):
		cancel()
		<-exited
	}
	if err != nil && ctx.Err() == nil && errors.Is(err, errACPEnded) {
		if tail := lastNonEmptyLine(stderr.b.String()); tail != "" {
			return errors.New(clip(tail))
		}
	}
	return err
}

type acpRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type acpMessage struct {
	ID     *int            `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *acpError       `json:"error"`
}

type acpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type acpUpdateParams struct {
	SessionID string `json:"sessionId"`
	Update    struct {
		SessionUpdate     string `json:"sessionUpdate"`
		AvailableCommands []struct {
			Name string `json:"name"`
		} `json:"availableCommands"`
	} `json:"update"`
}

type acpPromptResult struct {
	StopReason string `json:"stopReason"`
}

type acpClient struct {
	w           io.Writer
	r           *bufio.Reader
	sessionID   string
	sawCommands bool
	hasCompact  bool
}

func compactOver(w io.Writer, r io.Reader, stop func(), sessionID, workdir, model string, commandsWait time.Duration) error {
	client := &acpClient{
		w:         w,
		r:         bufio.NewReaderSize(r, 64<<10),
		sessionID: sessionID,
	}
	if _, err := client.call(0, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{},
		"clientInfo":         map[string]string{"name": "dev-cockpit", "version": "1"},
	}); err != nil {
		return err
	}
	if _, err := client.call(1, "session/load", map[string]any{
		"sessionId":  sessionID,
		"cwd":        workdir,
		"mcpServers": []any{},
	}); err != nil {
		return err
	}
	// agy 1.6.1 emits available_commands_update right after session/load
	// answers, so we wait for it before sending /compact and refuse to send
	// the prompt if compact is absent.
	if err := client.waitCommands(stop, commandsWait); err != nil {
		return err
	}
	if !client.hasCompact {
		return errors.New("agy did not advertise /compact.")
	}
	nextID := 2
	if model != "" {
		if _, err := client.call(nextID, "session/set_model", map[string]string{
			"sessionId": sessionID,
			"modelId":   model,
		}); err != nil {
			return err
		}
		nextID++
	}
	result, err := client.call(nextID, "session/prompt", map[string]any{
		"sessionId": sessionID,
		"prompt":    []map[string]string{{"type": "text", "text": compactCommand}},
	})
	if err != nil {
		return err
	}
	var ended acpPromptResult
	if err := json.Unmarshal(result, &ended); err != nil {
		return errors.New("agy answered the compaction with an unreadable result.")
	}
	switch ended.StopReason {
	case "end_turn":
		return nil
	case "cancelled":
		return errors.New("agy cancelled the compaction.")
	case "":
		return errors.New("agy ended the compaction without finishing the turn.")
	default:
		return fmt.Errorf("agy ended the compaction with %s.", clip(ended.StopReason))
	}
}

func (c *acpClient) call(id int, method string, params any) (json.RawMessage, error) {
	line, err := json.Marshal(acpRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	// A failed stdin write means agy ended early, so overACP can surface stderr.
	if _, err := c.w.Write(append(line, '\n')); err != nil {
		return nil, errACPEnded
	}
	for {
		raw, err := coder.ReadLine(c.r, acpLineLimit)
		if len(raw) > 0 {
			var msg acpMessage
			if json.Unmarshal(raw, &msg) == nil {
				c.observe(msg)
				if msg.ID != nil && *msg.ID == id && msg.Method == "" {
					if msg.Error != nil {
						return nil, acpCallError(method, msg.Error.Message)
					}
					return msg.Result, nil
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil, errACPEnded
			}
			return nil, err
		}
	}
}

func (c *acpClient) waitCommands(stop func(), wait time.Duration) error {
	if c.sawCommands {
		return nil
	}
	var timedOut atomic.Bool
	if stop != nil && wait > 0 {
		timer := time.AfterFunc(wait, func() {
			timedOut.Store(true)
			stop()
		})
		defer timer.Stop()
	}
	for !c.sawCommands {
		raw, err := coder.ReadLine(c.r, acpLineLimit)
		if len(raw) > 0 {
			var msg acpMessage
			if json.Unmarshal(raw, &msg) == nil {
				c.observe(msg)
			}
		}
		if c.sawCommands {
			return nil
		}
		if err != nil {
			if timedOut.Load() {
				return errors.New("agy did not advertise /compact.")
			}
			if errors.Is(err, io.EOF) {
				return errACPEnded
			}
			return err
		}
	}
	return nil
}

func (c *acpClient) observe(msg acpMessage) {
	if msg.Method != "session/update" || len(msg.Params) == 0 {
		return
	}
	var params acpUpdateParams
	if json.Unmarshal(msg.Params, &params) != nil {
		return
	}
	if params.SessionID != "" && params.SessionID != c.sessionID {
		return
	}
	if params.Update.SessionUpdate != "available_commands_update" {
		return
	}
	c.sawCommands = true
	c.hasCompact = false
	for _, cmd := range params.Update.AvailableCommands {
		if strings.EqualFold(strings.TrimSpace(cmd.Name), compactCommandKey) {
			c.hasCompact = true
			return
		}
	}
}

func acpCallError(method, message string) error {
	message = clip(message)
	if message == "" {
		return fmt.Errorf("agy %s failed.", method)
	}
	return errors.New(message)
}

func clip(message string) string {
	message = strings.TrimSpace(message)
	runes := []rune(message)
	if len(runes) > 300 {
		return string(runes[:300])
	}
	return message
}

func lastNonEmptyLine(text string) string {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return line
		}
	}
	return ""
}

type compactionState struct {
	answered    bool
	checkpoints int
}

func answeredSinceCompaction(root, conversationID string) (bool, error) {
	state, err := readCompactionState(root, conversationID)
	return state.answered, err
}

func readCompactionState(root, conversationID string) (compactionState, error) {
	path, err := transcriptPath(root, conversationID)
	if err != nil {
		return compactionState{}, err
	}
	reader, done, err := openTranscript(path, 0)
	if err != nil {
		return compactionState{}, err
	}
	defer done()
	var state compactionState
	err = eachStep(reader, func(s step) {
		switch {
		case s.Type == stepCheckpoint && !s.ended():
			state.answered = false
			state.checkpoints++
		case s.Type == stepAnswer && strings.TrimSpace(s.Content) != "":
			state.answered = true
		}
	})
	return state, err
}

func (p *parser) readCompaction(line []byte) error {
	var rec compactionRecord
	if err := json.Unmarshal(line, &rec); err != nil {
		p.skipUnreadable(line, err)
		return nil
	}
	if p.native == "" || strings.TrimSpace(rec.ConversationID) != p.native {
		log.Printf("antigravity assistant: expected conversation %s, got %s", p.native, rec.ConversationID)
		return errors.New("The coder answered in a different conversation, so this turn was dropped.")
	}
	p.usage = nil
	if rec.Outcome == "" && rec.Error != "" {
		if err := refusal(rec.Error); err != nil {
			return err
		}
	}
	p.compacted = true
	report := &assistant.CompactReport{Reason: rec.Error}
	switch rec.Outcome {
	case compactApplied:
		report.Outcome = assistant.CompactApplied
	case compactNothing:
		report.Outcome = assistant.CompactNothing
	}
	p.events <- assistant.Event{Kind: assistant.EventCompact, Compact: report}
	return nil
}
