package opencode

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/clirun"
)

// assistantFlags are the flags a turn cannot work without, checked once
// against `opencode run --help`. A version that lost one of them loses the
// conversations only, its terminal integration is untouched.
var assistantFlags = []string{"--standalone", "--session", "--model", "--format", "--auto"}

// assistantConfig is the configuration every turn carries in
// OPENCODE_CONFIG_CONTENT, on top of whatever the user's own config says. It
// takes the question tool away: a run cancels every question itself and tells
// the model to go on with an assumption, where the user of a conversation can
// answer. Without the tool the model asks in plain text, which ends the turn
// the normal way (2.6.4).
const assistantConfig = `{"permissions":[{"action":"question","resource":"*","effect":"deny"}]}`

// A conversation lives in a provider session the service addresses by an id
// it chose, and opencode takes only ids of its own form, which start with ses.
// So the first turn creates the session through opencode's own API instead
// (createSession, start.go), with the cockpit's id in the session metadata,
// and every surface that takes an id resolves that mapping through the
// store: SessionExists and DeleteSession here, the resume in ResumeCommand,
// and the record guard in the parser.
type runner struct {
	sessions *sessionRepository
	create   createFunc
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
	p.runner = &runner{sessions: p.sessions, create: createSession, window: p.modelWindow, variants: p.modelVariants}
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
// against opencode's own id, on a private server (--standalone) that ends with
// the run. A conversation has the same tools as a coder terminal, and a
// non-interactive run cannot ask, so every turn carries --auto: without it
// opencode auto-rejects every permission it would have asked for. What --auto
// cannot cover, the question tool, is taken out of the model's reach through
// the environment, see assistantConfig.
//
// The prompt goes last, behind the end of options separator: run's message is
// positional, and the separator is what keeps a prompt that starts with a
// dash text.
//
// The store says whether the conversation has a session, read again once the
// sessions of opencode 1 are carried over, not req.Resume from before that.
//
// An effort rides behind the model, as provider/model#variant. One the model
// does not list, and one without a model to belong to, is refused here, before
// a session exists.
func (r *runner) Command(req assistant.TurnRequest) (assistant.Command, error) {
	stored, resume, err := r.sessions.settled(req.SessionID)
	if err != nil {
		return assistant.Command{}, err
	}
	if err := variantEfforts(r.variants).CheckTurn(req.Model, req.Effort); err != nil {
		return assistant.Command{}, err
	}
	native := stored.nativeID
	if !resume {
		id, err := r.create(newSession{Workdir: req.Workdir, Title: assistant.SessionName(req.Title), CockpitID: req.SessionID})
		if err != nil {
			return assistant.Command{}, fmt.Errorf("the conversation session could not be created: %w", err)
		}
		native = id
	}
	args := []string{"run",
		"--standalone",
		"--session", native,
		"--format", "json",
		"--auto",
	}
	if model := r.turnModel(req, native); model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, "--", req.Prompt)
	return assistant.Command{
		Name: "opencode",
		Args: args,
		Env:  []string{"OPENCODE_CONFIG_CONTENT=" + assistantConfig},
	}, nil
}

// turnModel is the model a turn or a compaction of the session names, with the
// effort as its variant, empty to go on with the session's own.
func (r *runner) turnModel(req assistant.TurnRequest, native string) string {
	switch {
	case req.Effort != "":
		return req.Model + "#" + req.Effort
	case req.Model == "":
		return r.modelLeftAtVariant(native)
	}
	return req.Model
}

// sessionModelQuery reads the model a session stands on.
const sessionModelQuery = `SELECT json_extract(model,'$.providerID') AS provider,` +
	` json_extract(model,'$.id') AS model,` +
	` json_extract(model,'$.variant') AS variant` +
	` FROM session_v2 WHERE id = '%s'`

// modelLeftAtVariant names the model of a session that stands on a variant,
// empty for any other session. A run without a model goes on with the
// session's own, at the variant an earlier turn picked, and only a model named
// without a variant takes that back (2.6.4).
func (r *runner) modelLeftAtVariant(sessionID string) string {
	native, err := validSessionID(sessionID)
	if err != nil {
		return ""
	}
	if _, ok := r.sessions.dbStamp(); !ok {
		return ""
	}
	out, err := r.sessions.query(fmt.Sprintf(sessionModelQuery, native))
	if err != nil {
		log.Printf("opencode assistant: the model of %s could not be read: %v", native, err)
		return ""
	}
	var rows []struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Variant  string `json:"variant"`
	}
	if json.Unmarshal(out, &rows) != nil || len(rows) == 0 || rows[0].Variant == "" || rows[0].Variant == defaultVariant {
		return ""
	}
	return modelName(rows[0].Provider, rows[0].Model)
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
// run writes no closing record at all. Records of a retry and of a wait for a
// subagent say nothing about the end, more steps follow them. It reads past
// anything it cannot decode, noting it in the server log.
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
	// sawStop is whether the newest step ended with a reason that does not
	// hand on into a tool call. Without it the process ended mid-turn.
	sawStop bool
	// failure is what the run's error record says, nil without one.
	failure error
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

// errorRecord is a run's last word on a turn that failed. Status is the
// provider's HTTP answer, where there was one.
type errorRecord struct {
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
		Status  int    `json:"status"`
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
	case "step_start":
		p.sawStop = false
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
		p.failure = failureOf(rec)
	case compactRecordType:
		p.readCompaction(line)
	}
	return nil
}

// failureOf reads an error record. A missing login, a model and a variant
// opencode does not have are refusals the cockpit words itself. Only the
// message tells the last two apart, so one this does not know is quoted like
// any other error, without the type, which is a name for programs. A provider
// that answers 403 knows who asks, so its own words help more than a login.
func failureOf(rec errorRecord) error {
	message := strings.TrimSpace(rec.Error.Message)
	if rec.Error.Type == "provider.auth" && rec.Error.Status != http.StatusForbidden ||
		strings.HasPrefix(message, "No model is available for session ") {
		return assistant.ErrNotLoggedIn
	}
	for _, prefix := range []string{"Model unavailable: ", "Invalid model reference: "} {
		if name, ok := strings.CutPrefix(message, prefix); ok && !strings.Contains(name, " ") {
			return assistant.UnknownModel(name)
		}
	}
	if pick, ok := strings.CutPrefix(message, "Variant unavailable for "); ok {
		if name, variant, ok := strings.Cut(pick, ": "); ok {
			return assistant.UnknownEffort(variant, name)
		}
	}
	if message == "" {
		message = rec.Error.Type
	}
	return assistant.Quote(errors.New("The coder could not finish this answer."), message)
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
	if p.failure != nil {
		return p.failure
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
// only cheaper to send. The summary a compaction writes is a message of its
// own type and no answer.
const usageQuery = `SELECT json_extract(data,'$.model.providerID') AS provider,` +
	` json_extract(data,'$.model.id') AS model,` +
	` COALESCE(json_extract(data,'$.tokens.input'),0)` +
	` + COALESCE(json_extract(data,'$.tokens.cache.read'),0)` +
	` + COALESCE(json_extract(data,'$.tokens.cache.write'),0) AS tokens` +
	` FROM session_message WHERE session_id = '%s' AND type = 'assistant'` +
	` ORDER BY seq DESC LIMIT 1`

// reportUsage sends what the finished run recorded about its context. A run
// that recorded nothing readable reports nothing, so the page keeps the last
// number it had instead of showing a guess. The model is named the way
// opencode names it everywhere else, provider/model, what --model takes and
// what the list shows, and the window is the bound of that model in the
// coder's cached list (modelWindow in models.go), the way claude's parser
// takes the window off the run's own result record; the table stands behind
// it for a model the list does not hold. A window nobody could resolve stays
// zero, so the tokens show without a fill rather than against a guess.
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
