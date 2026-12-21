package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os/exec"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

// assistantFlags are what a turn cannot work without, checked once against
// `agy --help`. A version that lost one of them loses the conversations only,
// its terminal integration is untouched.
var assistantFlags = []string{"--print", "--output-format", "--conversation", "--dangerously-skip-permissions", "--disable-slash-commands"}

const (
	probeTimeout     = 10 * time.Second
	probeOutputLimit = 256 << 10
)

// runner drives a conversation through `agy -p --output-format stream-json`,
// one process per turn (verified on 1.5.30). agy mints the conversation's id
// with the first turn and names it in the turn's first record, every later
// turn resumes it by that id, see assistantSessions.
type runner struct {
	sessions *sessionRepository
	// signedOut answers whether agy says nobody is signed in.
	signedOut func() bool
	skills    coder.AssistantSkills
}

// AssistantRunner returns the conversation capability, or nil when the
// installed agy cannot do what a turn needs. A pass holds for the process, a
// miss is probed again after a pause, see coder.CapabilityProbe.
func (p *Coder) AssistantRunner() assistant.Runner {
	if p.runner == nil || !p.assistantProbe.Passed() {
		return nil
	}
	return p.runner
}

func probeAssistant() bool {
	help, err := agyHelp()
	if err != nil {
		log.Printf("antigravity conversations disabled, agy --help failed: %v", err)
		return false
	}
	var missing []string
	for _, flag := range assistantFlags {
		if !strings.Contains(help, flag) {
			missing = append(missing, flag)
		}
	}
	if len(missing) > 0 {
		log.Printf("antigravity conversations disabled, the installed CLI has no %s", strings.Join(missing, ", "))
		return false
	}
	return true
}

// agyHelp reads `agy --help`, which agy writes to standard error (verified
// on 1.5.30).
func agyHelp() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "agy", "--help")
	cmd.WaitDelay = time.Second
	help := &cappedText{max: probeOutputLimit}
	cmd.Stdout, cmd.Stderr = help, help
	err := cmd.Run()
	return help.b.String(), err
}

type cappedText struct {
	b   strings.Builder
	max int
}

func (c *cappedText) Write(p []byte) (int, error) {
	if room := c.max - c.b.Len(); room > 0 {
		c.b.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// agySignedOut asks agy whether anybody is signed in. Without a login a turn
// waits a minute for a login in the browser before it fails (verified on
// 1.5.30), so the turn asks first and fails at once. An agy that cannot answer
// the question lets the turn say what is wrong.
func agySignedOut() bool {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	_, err := coder.RunListCommand(ctx, probeOutputLimit, "agy", "login", "--status")
	if err == nil {
		return false
	}
	return assistant.LooksLikeLogin(err.Error())
}

func (r *runner) SessionExists(sessionID string) bool {
	return r.sessions.assistantExists(sessionID)
}

func (r *runner) DeleteSession(sessionID string) error {
	return r.sessions.DeleteSession(sessionID)
}

// Command builds one turn. The first runs without --conversation and agy
// makes the conversation, every later one resumes it. A conversation has the
// same tools as a coder terminal started with automatic approval, and for the
// same reason: a turn cannot ask, and agy ends a headless turn without an
// answer at the first tool it would have asked about (verified on 1.5.30). So
// every turn carries --dangerously-skip-permissions; only an ask or deny rule
// of the user's own agy settings still stops a tool. Every value rides in the
// equals form, which agy reads as one value whatever it starts with, a prompt
// starting with a dash included (verified on 1.5.30). A prompt is always the
// person's words: agy would run one starting with a slash as its own command,
// and /clear among them leaves the conversation.
func (r *runner) Command(req assistant.TurnRequest) (assistant.Command, error) {
	if r.signedOut() {
		return assistant.Command{}, assistant.ErrNotLoggedIn
	}
	args, err := r.turnArgs(req)
	if err != nil {
		return assistant.Command{}, err
	}
	if !r.allowSlashExpansion(req.Prompt) {
		args = append(args, "--disable-slash-commands")
	}
	return assistant.Command{Name: "agy", Args: append(args, "--print="+req.Prompt)}, nil
}

// Only a known invocable skill outside agy's own CLI commands omits
// --disable-slash-commands, so /clear and plain slash text stay literal.
func (r *runner) allowSlashExpansion(prompt string) bool {
	name, _, ok := coder.ParseSlashSkill(prompt)
	if !ok || reservedSlashCommands[strings.ToLower(name)] {
		return false
	}
	_, found := coder.FindAssistantSkill(r.skills, name)
	return found
}

func (r *runner) turnArgs(req assistant.TurnRequest) ([]string, error) {
	args := []string{"--output-format=stream-json", "--dangerously-skip-permissions"}
	if req.Resume {
		native, err := validSessionID(r.sessions.nativeID(req.SessionID))
		if err != nil {
			return nil, errors.New("The conversation session has no valid id.")
		}
		args = append(args, "--conversation="+native)
	} else if err := r.sessions.assistant.begin(req.SessionID, assistant.SessionName(req.Title)); err != nil {
		log.Printf("antigravity assistant: session %s could not be written down: %v", req.SessionID, err)
		return nil, errors.New("The conversation session could not be created.")
	}
	if req.Model != "" {
		args = append(args, "--model="+req.Model)
	}
	return args, nil
}

// Parse reads agy's stream-json output. It is called again when a turn is
// picked up after a restart, so it carries no state from the start of the
// turn; the conversation it expects is read back from the store.
func (r *runner) Parse(sessionID string, events chan<- assistant.Event) assistant.Parser {
	p := &parser{sessionID: strings.TrimSpace(sessionID), events: events, sessions: r.sessions, announced: map[int]bool{}}
	if entry, ok := r.sessions.assistant.session(p.sessionID); ok {
		p.native = entry.Native
	}
	return p
}

// parser turns agy's records into conversation events (verified on 1.5.30).
// init names the conversation. A step_update carries one step: an answer
// streams in text_delta pieces under one step index until its state is DONE,
// a tool step names its tool, a checkpoint is a compaction of the
// conversation. The result record closes the turn with its status and agy's
// own error.
type parser struct {
	sessionID string
	native    string
	events    chan<- assistant.Event
	sessions  *sessionRepository
	announced map[int]bool
	// answerStep is the step whose text arrives, sentText whether any did:
	// every answer step is a block of its own, so the separator goes in front
	// of each one after the first.
	answerStep *int
	sentText   bool
	model      string
	usage      *assistant.ContextUsage
	usageStep  *int
	result     *resultRecord
	compacted  bool
}

type recordHead struct {
	Event          string `json:"event"`
	ConversationID string `json:"conversation_id"`
}

type initRecord struct {
	Init struct {
		Model string `json:"model"`
	} `json:"init"`
}

type stepRecord struct {
	Step struct {
		ConversationID string `json:"conversation_id"`
		Index          *int   `json:"step_index"`
		State          string `json:"state"`
		Type           string `json:"step_type"`
		TextDelta      string `json:"text_delta"`
		ToolName       string `json:"tool_name"`
		Usage          *usage `json:"usage"`
	} `json:"step_update"`
}

type usage struct {
	InputTokens     int `json:"input_tokens"`
	CacheReadTokens int `json:"cache_read_tokens"`
}

type resultRecord struct {
	Status string `json:"status"`
	Error  string `json:"error"`
}

const (
	stepTypeAnswer     = "agent_response"
	stepTypeTool       = "tool"
	stepTypeCheckpoint = "checkpoint"
	stepStateDone      = "DONE"
	resultSuccess      = "SUCCESS"
)

func (p *parser) Line(line []byte) error {
	var head recordHead
	if err := json.Unmarshal(line, &head); err != nil {
		p.skipUnreadable(line, err)
		return nil
	}
	switch head.Event {
	case "init":
		var rec initRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			p.skipUnreadable(line, err)
		}
		p.model = strings.TrimSpace(rec.Init.Model)
		return p.conversation(head.ConversationID)
	case "step_update":
		var rec stepRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			p.skipUnreadable(line, err)
			return nil
		}
		if err := p.conversation(rec.Step.ConversationID); err != nil {
			return err
		}
		p.readStep(rec)
	case "result":
		var rec struct {
			Result resultRecord `json:"result"`
		}
		if err := json.Unmarshal(line, &rec); err != nil {
			p.skipUnreadable(line, err)
			return nil
		}
		p.result = &rec.Result
	case compactRecordEvent:
		return p.readCompaction(line)
	}
	return nil
}

// conversation holds the turn to the conversation it belongs to. The first
// one agy names is written down for the session, a turn that names another
// one answered somewhere else.
func (p *parser) conversation(id string) error {
	id = strings.TrimSpace(id)
	if id == "" || id == p.native {
		return nil
	}
	if _, err := validSessionID(id); err != nil {
		return nil
	}
	if p.native == "" {
		same, err := p.sessions.assistant.minted(p.sessionID, id)
		if err != nil {
			log.Printf("antigravity assistant: conversation %s of session %s could not be written down: %v", id, p.sessionID, err)
		}
		if same {
			p.native = id
			return nil
		}
	}
	log.Printf("antigravity assistant: expected conversation %s, got %s", p.native, id)
	return errors.New("The coder answered in a different conversation, so this turn was dropped.")
}

func (p *parser) readStep(rec stepRecord) {
	step := rec.Step
	switch step.Type {
	case stepTypeAnswer:
		if step.TextDelta != "" {
			p.emitText(step.Index, step.TextDelta)
		}
		if step.State == stepStateDone && step.Usage != nil {
			p.usage = &assistant.ContextUsage{Tokens: step.Usage.InputTokens + step.Usage.CacheReadTokens}
			p.usageStep = step.Index
		}
	case stepTypeTool:
		if step.Index != nil && p.announced[*step.Index] {
			return
		}
		if step.Index != nil {
			p.announced[*step.Index] = true
		}
		if name := strings.TrimSpace(step.ToolName); name != "" {
			p.events <- assistant.Event{Kind: assistant.EventTool, Text: name}
		}
	case stepTypeCheckpoint:
		if step.State != stepStateDone {
			return
		}
		// What the context holds after a compaction is read by the next
		// answer, the summary's request says nothing about it.
		p.usage = nil
		p.events <- assistant.Event{Kind: assistant.EventCompact, Compact: &assistant.CompactReport{Outcome: assistant.CompactApplied}}
	}
}

// emitText sends one piece of an answer, with the block separator in front of
// the first piece of every answer step after the first. The step index is
// agy's own seam between two blocks, never one guessed from the text.
func (p *parser) emitText(index *int, text string) {
	if index == nil || p.answerStep == nil || *p.answerStep != *index {
		if p.sentText {
			p.events <- assistant.Event{Kind: assistant.EventDelta, Text: assistant.BlockSeparator}
		}
		p.answerStep = index
	}
	p.sentText = true
	p.events <- assistant.Event{Kind: assistant.EventDelta, Text: text}
}

func (p *parser) skipUnreadable(line []byte, err error) {
	log.Printf("antigravity assistant: unreadable output record: %v: %s", err, assistant.UnreadableLine(line))
}

func (p *parser) Finish() error {
	if p.compacted {
		return nil
	}
	if p.native == "" {
		if err := p.sessions.assistant.unminted(p.sessionID); err != nil {
			log.Printf("antigravity assistant: session %s without a conversation stays written down: %v", p.sessionID, err)
		}
	}
	if p.usage != nil {
		// The init record names a model only when --model gave one. The
		// transcript names the one each answer ran on (verified on 1.5.30),
		// and agy has exited and written it when Finish runs.
		model := p.model
		if model == "" {
			model = answerModel(p.sessions.root, p.native, p.usageStep)
		}
		p.usage.Model, p.usage.Window = model, assistant.ContextWindow("antigravity", model, "")
		p.events <- assistant.Event{Kind: assistant.EventUsage, Usage: p.usage}
	}
	if p.result == nil {
		return errors.New("The coder stopped before it finished the answer.")
	}
	if p.result.Status != resultSuccess {
		return failure(p.result.Error)
	}
	return nil
}

// Diagnose names a turn that never got going by what agy wrote on standard
// error. A failure agy reports in its result record is decided in Finish.
func (p *parser) Diagnose(err error, stderr string) error {
	if assistant.LooksLikeLogin(stderr) {
		return assistant.ErrNotLoggedIn
	}
	return nil
}

// unknownModel is how agy print mode refuses a model it does not have, and
// unknownACPModel is how agy acp session/set_model refuses one (verified on
// 1.5.30 and 1.6.1).
const (
	unknownModel    = `invalid model selection (--model "`
	unknownACPModel = `Unknown model ID:`
)

func refusal(message string) error {
	message = strings.TrimSpace(message)
	if rest, ok := strings.CutPrefix(message, unknownModel); ok {
		if name, _, found := strings.Cut(rest, `"`); found {
			return assistant.UnknownModel(name)
		}
	}
	if rest, ok := strings.CutPrefix(message, unknownACPModel); ok {
		name, _, _ := strings.Cut(strings.TrimSpace(rest), "\n")
		return assistant.UnknownModel(name)
	}
	if assistant.LooksLikeLogin(message) {
		return assistant.ErrNotLoggedIn
	}
	return nil
}

// failure names what agy's result record says. A login that is gone ends in
// "authentication failed or timed out" after agy waited a minute for a new one
// (verified on 1.5.30). Everything else is quoted behind the cockpit's
// sentence.
func failure(message string) error {
	if err := refusal(message); err != nil {
		return err
	}
	return assistant.Quote(errors.New("The coder could not finish this answer."), strings.TrimSpace(message))
}
