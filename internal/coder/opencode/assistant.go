package opencode

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/clirun"
)

// assistantFlags are the flags a turn cannot work without, checked once
// against `opencode run --help`. A version that lost one of them loses the
// conversations only, its terminal integration is untouched.
var assistantFlags = []string{"--session", "--format", "--auto"}

// assistantConfig is the configuration every turn carries in
// OPENCODE_CONFIG_CONTENT, on top of whatever the user's own config says. It
// takes the question tool away: a headless run cannot answer a
// question, and --auto covers permissions only, so a model that called the
// tool left the run waiting forever for an answer nobody could give. Without
// the tool the model asks in plain text instead, which ends the turn the
// normal way (verified on 1.18.30). Deliberately not a permission deny, that
// leaves the tool in the list the model sees and only errors every call.
const assistantConfig = `{"tools":{"question":false}}`

// A conversation lives in a provider session the service addresses by an id
// it chose, and opencode cannot create a session under a caller's id. So the
// first turn creates the session through opencode's own API instead
// (createSession, serve.go), with the cockpit's id in the session metadata,
// and every surface that takes an id resolves that mapping through the
// store: SessionExists and DeleteSession here, the resume in ResumeCommand,
// and the record guard in the parser.
type runner struct {
	sessions *sessionRepository
	create   createFunc
	// serve starts the throwaway server that clears what an unfinished
	// compaction left, see leftover.go.
	serve func(workdir string) (*throwawayServe, error)
	// window answers how much context a model holds, out of the coder's
	// cached model list (modelWindow in models.go); nil where no list stands,
	// which reads as unknown.
	window func(model string) int
	// variants answers the levels a model takes and whether the list holds
	// it, out of the same list (modelVariants in models.go).
	variants func(model string) ([]string, bool, error)
}

// AssistantRunner returns the conversation capability, or nil when the
// installed opencode cannot do what a turn needs. A pass holds for the
// process, a miss is probed again after a pause, see coder.CapabilityProbe.
func (p *Coder) AssistantRunner() assistant.Runner {
	if !p.assistantProbe.Passed() {
		return nil
	}
	return p.runner
}

func (p *Coder) probeAssistant() bool {
	if missing := missingAssistantFlags(); len(missing) > 0 {
		log.Printf("opencode conversations disabled, the installed CLI has no %s", strings.Join(missing, ", "))
		return false
	}
	p.runner = &runner{sessions: p.sessions, create: createSession, serve: startServe, window: p.modelWindow, variants: p.modelVariants}
	return true
}

func missingAssistantFlags() []string {
	help := clirun.Run("opencode", "run", "--help")
	if help.Err != nil && help.Stdout == "" {
		return []string{"a usable --help output"}
	}
	text := help.Stdout + help.Stderr
	var missing []string
	for _, flag := range assistantFlags {
		if !strings.Contains(text, flag) {
			missing = append(missing, flag)
		}
	}
	return missing
}

func (r *runner) SessionExists(sessionID string) bool {
	return r.sessions.exists(sessionID)
}

func (r *runner) DeleteSession(sessionID string) error {
	return r.sessions.DeleteSession(sessionID)
}

// Command builds one non-interactive opencode turn. The first turn creates
// the session ahead of the run, named after the conversation and carrying the
// cockpit's id in its metadata; every turn then runs `opencode run --session`
// against opencode's own id. A conversation has the same tools as a coder
// terminal, and a non-interactive run cannot ask, so every turn carries
// --auto: without it opencode auto-rejects every permission it would have
// asked for. What --auto cannot cover, the question tool, is taken out of
// the model's reach through the environment, see assistantConfig.
//
// The prompt goes last, behind the end of options separator: run's message is
// positional, and the separator is what keeps a prompt that starts with a
// dash text (verified on 1.18.23, `opencode run -- -dxdebug.idekey=…`
// delivers the words). A model the turn names rides behind -m, in the
// provider/model form `opencode models` prints, and nothing else moves for it.
// A resumed turn first clears what an unfinished compaction left, which the
// run would otherwise finish in place of the answer, see leftover.go.
// An effort rides behind --variant, and only for a model that lists it as a
// variant: opencode runs a variant its model does not have as no variant at
// all, without a word (1.19.0, `--variant bogus` answers like a run without
// one), so a level the model does not take, and one without a model to
// belong to, is refused here, before a session exists.
func (r *runner) Command(req assistant.TurnRequest) (assistant.Command, error) {
	if err := variantEfforts(r.variants).CheckTurn(req.Model, req.Effort); err != nil {
		return assistant.Command{}, err
	}
	native := ""
	if req.Resume {
		native = r.sessions.nativeID(req.SessionID)
		if id, err := validSessionID(native); err == nil {
			if err := r.clearLeftovers(req.Workdir, id); err != nil {
				log.Printf("opencode assistant: what an unfinished compaction left in %s could not be cleared: %v", id, err)
				return assistant.Command{}, errors.New("An earlier compaction that did not finish could not be cleared from this conversation.")
			}
		}
	} else {
		id, err := r.create(req.Workdir, assistant.SessionName(req.Title), req.SessionID)
		if err != nil {
			return assistant.Command{}, fmt.Errorf("the conversation session could not be created: %w", err)
		}
		native = id
	}
	args := []string{"run",
		"--session", native,
		"--format", "json",
		"--auto",
	}
	if req.Model != "" {
		args = append(args, "-m", req.Model)
	}
	if req.Effort != "" {
		args = append(args, "--variant", req.Effort)
	}
	args = append(args, "--", req.Prompt)
	return assistant.Command{
		Name: "opencode",
		Args: args,
		Env:  []string{"OPENCODE_CONFIG_CONTENT=" + assistantConfig},
	}, nil
}

// Parse reads opencode's JSONL run output. It is called again when a turn is
// picked up after a restart, so it carries no state from the start of the
// turn; the id mapping it needs is read back from the store.
func (r *runner) Parse(sessionID string, events chan<- assistant.Event) assistant.Parser {
	return &parser{
		nativeID: r.sessions.nativeID(sessionID),
		events:   events,
		sessions: r.sessions,
		window:   r.window,
	}
}

// parser turns the run's JSONL records into conversation events. Each record
// carries one finished part: a text part is one markdown block (opencode
// streams no deltas in this format), a tool part names what ran, and the
// step-finish reason is what says the turn came to its own end, because the
// run writes no closing record at all. It reads past anything it cannot
// decode, noting it in the server log.
type parser struct {
	nativeID string
	events   chan<- assistant.Event
	sessions *sessionRepository
	window   func(model string) int
	// sentText is whether this turn has put any text out. Every text record
	// is a block of its own, so the separator goes in front of every one
	// after the first, never in front of the turn's first and never behind
	// its last.
	sentText bool
	// sawStop is whether a step ended with a reason that does not hand on
	// into a tool call. Without it the process ended mid-turn.
	sawStop bool
	// failed is whether an error record arrived; authFailed names the one
	// error the user can act on, and errText carries opencode's own words
	// about every other one, so a model it refuses ends the turn with the
	// sentence it printed and not with the generic one.
	failed     bool
	authFailed bool
	errText    string
	// compacted is whether the record of a compaction arrived, see
	// compact.go. It carries the outcome, and the store holds no reading
	// of the context it left.
	compacted bool
}

type recordHead struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionID"`
}

type partRecord struct {
	Part struct {
		Type   string `json:"type"`
		Text   string `json:"text"`
		Tool   string `json:"tool"`
		Reason string `json:"reason"`
	} `json:"part"`
}

type errorRecord struct {
	Error struct {
		Name string `json:"name"`
		Data struct {
			Message string `json:"message"`
		} `json:"data"`
	} `json:"error"`
}

func (p *parser) Line(line []byte) error {
	var head recordHead
	if err := json.Unmarshal(line, &head); err != nil {
		p.skipUnreadable(line, err)
		return nil
	}
	if head.SessionID != "" && head.SessionID != p.nativeID {
		log.Printf("opencode assistant: expected session %s, got %s", p.nativeID, head.SessionID)
		return errors.New("The coder answered in a different conversation, so this turn was dropped.")
	}
	switch head.Type {
	case "text", "tool_use", "step_finish":
		var rec partRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			p.skipUnreadable(line, err)
			return nil
		}
		switch head.Type {
		case "text":
			if rec.Part.Text != "" {
				p.emitText(rec.Part.Text)
			}
		case "tool_use":
			p.events <- assistant.Event{Kind: assistant.EventTool, Text: rec.Part.Tool}
		case "step_finish":
			if rec.Part.Reason != "" && rec.Part.Reason != "tool-calls" {
				p.sawStop = true
			}
		}
	case "error":
		var rec errorRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			p.skipUnreadable(line, err)
		}
		p.failed = true
		if rec.Error.Name == "ProviderAuthError" {
			p.authFailed = true
		}
		p.errText = errorWording(rec)
	case compactRecordType:
		p.readCompaction(line)
	}
	return nil
}

// errorWording is opencode's own account of an error record, its name and
// its message, empty where the record carried neither. It is what a failed
// turn quotes behind the cockpit's sentence, because that sentence alone
// would hide the one thing the user can act on. A model opencode does not
// know has no record of its own to recognise: measured on 1.18.32, a bogus
// provider and a bogus model of a real provider both end in the same
// UnknownError record, "Unexpected server error", and nothing on standard
// error, so that case reaches the user through this quote and never as a
// named refusal.
func errorWording(rec errorRecord) string {
	name := strings.TrimSpace(rec.Error.Name)
	message := strings.TrimSpace(rec.Error.Data.Message)
	switch {
	case name != "" && message != "":
		return name + ": " + message
	case message != "":
		return message
	default:
		return name
	}
}

// emitText sends one text part, with the block separator in front of it when
// text went out before. A part is a complete block in this output format, so
// the seam between two of them comes out of the records themselves and never
// out of the text.
func (p *parser) emitText(text string) {
	if p.sentText {
		p.events <- assistant.Event{Kind: assistant.EventDelta, Text: assistant.BlockSeparator}
	}
	p.sentText = true
	p.events <- assistant.Event{Kind: assistant.EventDelta, Text: text}
}

// skipUnreadable notes a line this parser could not decode and lets the turn
// read on. The line travels into the log in shortened form, so the next time
// a record like it arrives the log says what it was.
func (p *parser) skipUnreadable(line []byte, err error) {
	log.Printf("opencode assistant: unreadable output record: %v: %s", err, assistant.UnreadableLine(line))
}

func (p *parser) Finish() error {
	if p.compacted {
		return nil
	}
	// The context reading is read here and nowhere else: opencode writes the
	// token counts onto the assistant message in its store, and nothing of it
	// reaches the run's output records.
	p.reportUsage()
	if p.authFailed {
		return assistant.ErrNotLoggedIn
	}
	if p.failed {
		return assistant.Quote(errors.New("The coder could not finish this answer."), p.errText)
	}
	if !p.sawStop {
		return errors.New("The coder stopped before it finished the answer.")
	}
	return nil
}

// Diagnose reads what opencode said when it never got going, off standard
// error; the auth error a running turn reports arrives as an error record and
// is decided in Line.
func (p *parser) Diagnose(err error, stderr string) error {
	if assistant.LooksLikeLogin(stderr) {
		return assistant.ErrNotLoggedIn
	}
	return nil
}

// usageQuery reads what the newest answer consumed and which model it was, the
// provider and the model id the record keeps apart. The context is everything
// that went in, cached or not: a cache read is context the model saw, it was
// only cheaper to send. The summary a compaction writes is an assistant
// message too, and what it took in is the conversation it summarized, not
// the context after it, so it is skipped.
const usageQuery = `SELECT json_extract(data,'$.providerID') AS provider,` +
	` json_extract(data,'$.modelID') AS model,` +
	` COALESCE(json_extract(data,'$.tokens.input'),0)` +
	` + COALESCE(json_extract(data,'$.tokens.cache.read'),0)` +
	` + COALESCE(json_extract(data,'$.tokens.cache.write'),0) AS tokens` +
	` FROM message WHERE session_id = '%s' AND json_extract(data,'$.role') = 'assistant'` +
	` AND json_extract(data,'$.summary') IS NOT 1` +
	` ORDER BY time_created DESC, id DESC LIMIT 1`

// reportUsage sends what the finished run recorded about its context. A run
// that recorded nothing readable reports nothing, so the page keeps the last
// number it had instead of showing a guess. The model is named the way
// opencode names it everywhere else, provider/model, what the -m flag takes
// and what the list shows, and the window is the prompt bound opencode's own
// metadata puts on that model, `limit.input` where `opencode models
// --verbose` names one and else `limit.context` (windowOf in models.go), read
// out of the coder's cached list, the way claude's parser takes the window
// off the run's own result record; the table stands behind it for a model
// the list does not hold. A window nobody could resolve stays zero, so the
// tokens show without a fill rather than against a guess.
func (p *parser) reportUsage() {
	if p.sessions == nil {
		return
	}
	native, err := validSessionID(p.nativeID)
	if err != nil {
		return
	}
	if _, ok := p.sessions.dbStamp(); !ok {
		return
	}
	out, err := p.sessions.query(fmt.Sprintf(usageQuery, native))
	if err != nil {
		return
	}
	var rows []struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Tokens   int    `json:"tokens"`
	}
	if err := json.Unmarshal(out, &rows); err != nil || len(rows) == 0 || rows[0].Tokens <= 0 {
		return
	}
	model := modelName(rows[0].Provider, rows[0].Model)
	window := 0
	if p.window != nil {
		window = p.window(model)
	}
	if window == 0 {
		window = assistant.ContextWindow("opencode", model, "")
	}
	p.events <- assistant.Event{
		Kind:  assistant.EventUsage,
		Usage: &assistant.ContextUsage{Model: model, Tokens: rows[0].Tokens, Window: window},
	}
}

// modelName is the provider/model form opencode names a model by, out of the
// two fields its message record keeps apart. A record without a provider
// keeps the bare model id, which matches no entry of the list and so stays
// without a window.
func modelName(provider, model string) string {
	provider, model = strings.TrimSpace(provider), strings.TrimSpace(model)
	if provider == "" || model == "" {
		return model
	}
	return provider + "/" + model
}
