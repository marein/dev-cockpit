package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/clirun"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/ollama"
)

// assistantFlags are the flags this runner cannot work without. Their presence is
// checked once against --help; a claude version that lost one of them loses
// conversation support only, its terminal integration is untouched.
var assistantFlags = []string{"--print", "--output-format", "--include-partial-messages", "--verbose", "--session-id", "--resume", "--permission-mode"}

// toolApprovalFlags are what a turn asks the user its tool approvals with. A
// claude without them runs its turns as before, where such a call is denied.
// The prompt tool flag stands in --help only inside another flag's text, which
// is all a substring check needs.
var toolApprovalFlags = []string{"--mcp-config", "--permission-prompt-tool", "--disallowedTools"}

type runner struct {
	sessions coder.SessionRepository
	launcher *ollama.Client
	launched *ollamaSessions
	// asksTools says the CLI has every flag of toolApprovalFlags.
	asksTools bool
}

// disableCron keeps claude's own scheduler out of a turn. Its jobs run only
// while claude does, and a turn's claude exits after the answer.
const disableCron = "CLAUDE_CODE_DISABLE_CRON=1"

const upgradeRequired = "Upgrade required"

const upgradeFailed = "error running upgrade"

var signinRequired = []string{"requires sign in", "signed in to Ollama", "ollama.com/connect"}

var errLauncherSignin = errors.New("Ollama is not signed in on this machine. Run ollama signin in a terminal and send this again.")

func launcherPlanRefusal(model string) error {
	name := strings.TrimSpace(model)
	if name == "" {
		name = "This model"
	}
	return fmt.Errorf("%s needs a paid Ollama plan, pick another model at the ring.", name)
}

// AssistantRunner returns the conversation capability, or nil when the
// installed claude cannot do what a turn needs. A pass holds for the process,
// a miss is probed again after a pause, see coder.CapabilityProbe.
func (p *Coder) AssistantRunner() assistant.Runner {
	if !p.assistantProbe.Passed() {
		return nil
	}
	return p.runner
}

func (p *Coder) probeAssistant() bool {
	help := clirun.Run("claude", "--help")
	if help.Err != nil && help.Stdout == "" {
		log.Printf("claude conversations disabled, the installed CLI has no a usable --help output")
		return false
	}
	text := help.Stdout + help.Stderr
	if missing := missingFlags(text, assistantFlags); len(missing) > 0 {
		log.Printf("claude conversations disabled, the installed CLI has no %s", strings.Join(missing, ", "))
		return false
	}
	asksTools := len(missingFlags(text, toolApprovalFlags)) == 0
	if !asksTools {
		log.Printf("claude tool approvals disabled, the installed CLI has no %s", strings.Join(missingFlags(text, toolApprovalFlags), ", "))
	}
	p.runner = &runner{sessions: p.sessions, launcher: p.launcher, launched: p.launched, asksTools: asksTools}
	return true
}

func missingFlags(help string, flags []string) []string {
	var missing []string
	for _, flag := range flags {
		if !strings.Contains(help, flag) {
			missing = append(missing, flag)
		}
	}
	return missing
}

func (r *runner) SessionExists(sessionID string) bool {
	for _, s := range r.sessions.List() {
		if s.SessionID == sessionID {
			return true
		}
	}
	return false
}

func (r *runner) DeleteSession(sessionID string) error {
	return r.sessions.DeleteSession(sessionID)
}

// TrustWorkdir implements assistant.WorkdirTruster: an assistant's workspace
// is a directory claude has never seen, and the answer to its trust dialog is
// written ahead of the turn the way it is written ahead of a terminal.
func (r *runner) TrustWorkdir(dir string) error {
	return runtime{}.TrustWorkdir(dir)
}

// Command builds one non-interactive claude turn. The first turn creates the
// session under the assistant's own id and names it after the assistant, so
// claude's own session list shows it under that name; every later turn resumes
// that exact id.
//
// A conversation has the same tools as a coder terminal, including the ones that
// change files and run commands, and the same automatic approval the cockpit
// starts its terminals with. A non-interactive turn cannot ask, so without it
// every tool that needs a decision would fail instead of doing the work.
//
// The assistant's own wrapper is pre-approved, in both spellings a turn uses,
// so the cockpit's commands never wait on the auto mode classifier; everything
// else still goes through it. The rule names this workspace's wrapper by its
// absolute path and nothing wider, because another assistant's wrapper acts as
// that assistant. --allowedTools is variadic and would take the words behind
// it, so every rule is passed in the equals form, one flag per rule: that form
// takes exactly its own value, and repeating the flag adds to the list.
//
// A call that would still stop on a permission dialog, a connector tool the
// organization wants approved first among them, is not denied silently: the
// turn hands it to the cockpit's tool approval server, which asks the user,
// see toolApproval.
//
// Every flag comes first and the prompt goes last, behind endOfOptions: it is
// claude's positional argument, so that separator is the one thing that keeps a
// prompt somebody typed from being read as an option. A model the turn names
// rides behind --model and an effort behind --effort, and nothing else about
// the command moves for them. claude sends a level as far as the model takes
// it, see claudeEfforts, so an effort never ends a turn on its own; through
// Ollama the level reaches the server, and a server that refuses it ends the
// turn with its own words, quoted like every API error.
func (r *runner) Command(req assistant.TurnRequest) (assistant.Command, error) {
	args := []string{"-p"}
	if req.Resume {
		args = append(args, "--resume", req.SessionID)
	} else {
		args = append(args, "--session-id", req.SessionID)
		if name := assistant.SessionName(req.Title); name != "" {
			args = append(args, "--name", name)
		}
	}
	args = append(args,
		"--permission-mode", "auto",
	)
	args = append(args, allowedTools(req.Workdir)...)
	if r.asksTools {
		args = append(args, toolApproval(req.Workdir)...)
	}
	args = append(args,
		"--output-format", "stream-json",
		"--include-partial-messages",
		"--verbose",
	)
	ollamaName, viaOllama := ollamaPick(req.Model)
	if req.Model != "" && !viaOllama {
		args = append(args, "--model", req.Model)
	}
	if req.Effort != "" {
		args = append(args, "--effort", req.Effort)
	}
	args = append(args, endOfOptions, req.Prompt)
	env := []string{disableCron}
	if !viaOllama {
		r.launched.forget(req.SessionID)
		return assistant.Command{Name: "claude", Args: args, Env: env}, nil
	}
	if !ollama.Available() {
		return assistant.Command{}, ollama.ErrMissing
	}
	r.launched.remember(req.SessionID, ollamaName)
	if host := r.launcher.Host(); host != "" {
		env = append(env, ollamaHostEnv+"="+host)
	}
	if window := r.launcher.ServedWindow(ollamaName); window > 0 && os.Getenv(maxContextEnv) == "" {
		env = append(env, maxContextEnv+"="+strconv.Itoa(window))
	}
	return assistant.Command{Name: ollama.Executable, Args: append(ollamaLaunch(ollamaName), args...), Env: env}, nil
}

// compactCommand is what claude compacts a session on. It is read as the
// command only as the whole prompt, anything in front of it makes it words.
const compactCommand = "/compact"

// nothingToCompact is how claude words a session that holds nothing to
// compact, as the status record's error and as an assistant record of its
// own: "Error: No messages to compact" up to 2.1.329, "Not enough messages to
// compact." from 2.1.330, the latter also right after a compaction.
var nothingToCompact = regexp.MustCompile(`(?i)\bmessages to compact\b`)

// claudeStatusRecord is how a compaction ended by claude's status record
// (2.1.329 on): compact_result is success or failed, compact_error says why.
type claudeStatusRecord struct {
	CompactResult string `json:"compact_result"`
	CompactError  string `json:"compact_error"`
}

func (r *runner) CompactCommand(req assistant.TurnRequest) (assistant.Command, error) {
	req.Prompt = compactCommand
	return r.Command(req)
}

func (r *runner) pickedModel(sessionID string) string {
	if name := r.launched.modelOf(sessionID); name != "" {
		return ollama.Prefix + name
	}
	return ""
}

// allowedTools is one --allowedTools per spelling of the turn's own wrapper,
// each a Bash rule over the command and whatever arguments follow it.
func allowedTools(workdir string) []string {
	var args []string
	for _, spelling := range assistant.WrapperSpellings(workdir) {
		args = append(args, "--allowedTools=Bash("+spelling+":*)")
	}
	return args
}

// toolApproval points the turn's permission prompts at the cockpit's tool
// approval server, configured inline beside whatever servers claude loads
// anyway. The model never sees that tool: it is the CLI's to call, and a turn
// calling it itself would only put questions before the user. Every flag
// takes its value in the equals form, --mcp-config is variadic.
func toolApproval(workdir string) []string {
	argv := assistant.ToolApprovalServer(workdir)
	config, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{
		assistant.ToolApprovalServerName: map[string]any{"type": "stdio", "command": argv[0], "args": argv[1:]},
	}})
	tool := "mcp__" + assistant.ToolApprovalServerName + "__" + assistant.ToolApprovalToolName
	return []string{"--mcp-config=" + string(config), "--permission-prompt-tool=" + tool, "--disallowedTools=" + tool}
}

// Parse reads claude's stream-json output. It is called again when a turn is
// picked up after a restart, so it carries no state from the start of the turn.
func (r *runner) Parse(sessionID string, events chan<- assistant.Event) assistant.Parser {
	window := func(model string) int {
		if r.launcher == nil {
			return 0
		}
		if name, ok := ollamaPick(model); ok {
			model = name
		}
		return r.launcher.Window(model)
	}
	return &claudeParser{sessionID: sessionID, events: events, window: window, picked: r.pickedModel(sessionID)}
}

// claudeParser turns the documented stream-json records into conversation events. It
// accepts assistant text and the final result, ignores documented progress
// records, and reads past anything it cannot decode, noting it in the server
// log. What stays strict is what the turn's outcome hangs on: the result
// record and Finish.
type claudeParser struct {
	sessionID string
	events    chan<- assistant.Event
	window    func(model string) int
	picked    string
	sawResult bool
	// sawDelta tracks whether the message being assembled streamed any text.
	// The assembled record repeats what the deltas already carried, so it only
	// speaks when they stayed silent, which is how a turn that never got to
	// stream (an API error, a refusal) still shows what happened.
	sawDelta bool
	// model and tokens are the context reading of the last assembled assistant
	// message. Later messages of the same turn overwrite it, so what is left at
	// the end is where the conversation stands.
	model  string
	tokens int
	// authFailed is set by the record claude sends when it was never logged in
	// on this machine. It is remembered instead of reported at once, because the
	// record that closes the turn is where a turn's outcome is decided.
	authFailed bool
	// modelUnknown is set by the API error record claude sends for a model it
	// does not know, remembered like authFailed and decided on the result.
	modelUnknown bool
	// apiError is claude's own sentence out of an API error record the cockpit
	// has no name for: a request the API refused. It is kept for the result
	// record the same way, and quoted behind the cockpit's sentence there, so
	// the user reads what claude said instead of being sent to the log.
	apiError string
	// sentText is whether this turn has put any text out, and blockPending
	// whether a content block boundary stands between that text and whatever
	// comes next. The stream names those boundaries itself, so the separator
	// between two markdown blocks is read out of the output and never derived
	// from the text.
	sentText     bool
	blockPending bool
}

// claudeHead is the first pass over a record: only what routes it. Everything
// else is decoded per type, because the same field name carries different
// shapes across types. A system record's message is a string where an
// assistant record's is an object, and one struct over every record let a
// permission denial claude sends in passing fail the whole line and kill a
// turn claude itself finished.
type claudeHead struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
}

// claudeStreamRecord is a stream_event record, the normal path of an answer.
type claudeStreamRecord struct {
	Event struct {
		Type  string `json:"type"`
		Delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
		ContentBlock struct {
			Type string `json:"type"`
			Name string `json:"name"`
		} `json:"content_block"`
	} `json:"event"`
}

// claudeAssistantRecord is the assembled message claude sends after its stream
// events. The content is read on its own, so a shape this version does not
// know costs nothing: the deltas are the normal path.
type claudeAssistantRecord struct {
	Message struct {
		Content json.RawMessage `json:"content"`
		Model   string          `json:"model"`
		Usage   claudeUsage     `json:"usage"`
	} `json:"message"`
	// ParentToolUseID is set on a record that belongs to a subagent claude
	// started inside this turn. Such a message has a context of its own, so its
	// usage says nothing about the conversation's.
	ParentToolUseID string `json:"parent_tool_use_id"`
	// Error names what an API error record is about, the field claude sets next
	// to is_api_error_message. It is the machine readable half of that record,
	// which is why it and not the text next to it decides anything; the text is
	// what the turn ends with where the error is one the cockpit has no
	// sentence of its own for.
	Error             looseString `json:"error"`
	IsAPIErrorMessage bool        `json:"is_api_error_message"`
}

// claudeResultRecord is the record that closes a turn.
type claudeResultRecord struct {
	IsError   bool   `json:"is_error"`
	SessionID string `json:"session_id"`
	// Result is the answer on a turn that worked and claude's account of the
	// failure on one that did not. It is read only on a failed turn, and only
	// to be quoted.
	Result string `json:"result"`
	// ModelUsage is what the result record says about every model the turn
	// used, keyed by the name claude called it. It carries the context window,
	// which is why the window a claude turn is measured against never has to be
	// guessed: the run reports it.
	ModelUsage map[string]struct {
		ContextWindow  int    `json:"contextWindow"`
		CanonicalModel string `json:"canonicalModel"`
	} `json:"modelUsage"`
}

// looseString is a field that is a string in the documented records but has
// arrived as an object in the wild. Any shape but a string reads as empty
// instead of failing the record, because a field this parser only compares
// must never decide whether a line is readable.
type looseString string

func (s *looseString) UnmarshalJSON(data []byte) error {
	var text string
	if json.Unmarshal(data, &text) == nil {
		*s = looseString(text)
	}
	return nil
}

// claudeUsage is the token part of an assistant message. What the context holds
// is everything that went in, cached or not: a cache read is context the model
// saw, it was only cheaper to send.
type claudeUsage struct {
	InputTokens              int `json:"input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
}

func (u claudeUsage) contextTokens() int {
	return u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens
}

// readCompactStatus reports the end of a compaction a status record names.
// A status record of a turn names none and reports nothing.
func (p *claudeParser) readCompactStatus(line []byte) {
	var rec claudeStatusRecord
	if err := json.Unmarshal(line, &rec); err != nil {
		p.skipUnreadable(line, err)
		return
	}
	report := &assistant.CompactReport{}
	switch {
	case rec.CompactResult == "success":
		report.Outcome = assistant.CompactApplied
	case rec.CompactResult != "failed":
		return
	case nothingToCompact.MatchString(rec.CompactError):
		report.Outcome = assistant.CompactNothing
	default:
		report.Reason = rec.CompactError
	}
	p.events <- assistant.Event{Kind: assistant.EventCompact, Compact: report}
}

func (p *claudeParser) Line(line []byte) error {
	var head claudeHead
	if err := json.Unmarshal(line, &head); err != nil {
		p.skipUnreadable(line, err)
		return nil
	}
	switch head.Type {
	case "system":
		switch head.Subtype {
		case "compact_boundary":
			p.events <- assistant.Event{Kind: assistant.EventCompact, Compact: &assistant.CompactReport{Outcome: assistant.CompactApplied}}
		case "status":
			p.readCompactStatus(line)
		}
		return nil
	case "stream_event":
		var rec claudeStreamRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			p.skipUnreadable(line, err)
			return nil
		}
		switch rec.Event.Type {
		case "message_start":
			p.sawDelta = false
		case "content_block_delta":
			if rec.Event.Delta.Type == "text_delta" && rec.Event.Delta.Text != "" {
				p.sawDelta = true
				p.emitText(rec.Event.Delta.Text)
			}
		case "content_block_start":
			// A block began, so whatever text comes next belongs to another one
			// than what went out before it. Which block it is does not matter,
			// a thinking or tool block between two text blocks is a boundary
			// all the same.
			p.blockPending = true
			if rec.Event.ContentBlock.Type == "tool_use" {
				p.events <- assistant.Event{Kind: assistant.EventTool, Text: rec.Event.ContentBlock.Name}
			}
		}
		return nil
	case "assistant":
		var rec claudeAssistantRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			p.skipUnreadable(line, err)
			return nil
		}
		// The failure the user can act on arrives here, on standard output: a
		// claude nobody logged in on this machine sends a record marked as an API
		// error carrying its own wording. That is not an answer, so it is noted
		// and nothing of it is streamed, and the turn is failed on the record
		// that closes it. A turn through Ollama does not use claude's login. There
		// the same value means a 401 or 403 of the Ollama server (Claude Code
		// 2.1.358), an API error like any other.
		if rec.Error == "authentication_failed" && p.picked == "" {
			p.authFailed = true
			return nil
		}
		// A model claude does not know arrives the same way, measured on
		// Claude Code 2.1.280 with `--model no-such-model`: the record names
		// it in its error field, its text is claude's own sentence about it,
		// and the result that follows is marked as an API error. The field
		// decides, the text is never read.
		if rec.Error == "model_not_found" {
			p.modelUnknown = true
			return nil
		}
		// Every other API error record carries claude's own words about what
		// went wrong. That is no answer either, so nothing of it is streamed;
		// it is what the failing result quotes.
		if rec.IsAPIErrorMessage {
			p.apiError = firstText(rec.Message.Content)
			return nil
		}
		// A subagent's message is not this conversation's context: it runs on a
		// window of its own, and its reading would understate the turn's.
		if tokens := rec.Message.Usage.contextTokens(); tokens > 0 && rec.ParentToolUseID == "" {
			p.model, p.tokens = rec.Message.Model, tokens
		}
		if p.sawDelta || len(rec.Message.Content) == 0 {
			return nil
		}
		if nothingToCompact.MatchString(firstText(rec.Message.Content)) {
			p.events <- assistant.Event{Kind: assistant.EventCompact, Compact: &assistant.CompactReport{Outcome: assistant.CompactNothing}}
		}
		var blocks []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(rec.Message.Content, &blocks); err != nil {
			return nil
		}
		for _, part := range blocks {
			// Every entry of the assembled content is a block of its own, the
			// same seam content_block_start marks on the streaming path.
			p.blockPending = true
			if part.Type == "text" && strings.TrimSpace(part.Text) != "" {
				p.emitText(part.Text)
			}
		}
		return nil
	case "result":
		var rec claudeResultRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			// The one record the outcome hangs on. Skipping it leaves sawResult
			// unset, so Finish names the broken turn; inventing an outcome out
			// of a line nobody could read would be worse.
			p.skipUnreadable(line, err)
			return nil
		}
		p.sawResult = true
		if rec.SessionID != "" && rec.SessionID != p.sessionID {
			log.Printf("claude assistant: expected session %s, got %s", p.sessionID, rec.SessionID)
			return errors.New("The coder answered in a different conversation, so this turn was dropped.")
		}
		// The reading goes out before the outcome is judged: a turn that failed
		// after it answered still consumed what it consumed, and the window it
		// was measured against is on this record.
		p.reportUsage(rec)
		if p.authFailed {
			return assistant.ErrNotLoggedIn
		}
		if p.modelUnknown {
			// The name is on standard error, where Diagnose reads it; the
			// cockpit knows what it passed anyway.
			return &assistant.Refusal{Kind: assistant.RefusalUnknownModel}
		}
		if rec.IsError || (head.Subtype != "" && head.Subtype != "success") {
			// The cockpit's sentence, with claude's own account quoted behind
			// it: the API error record's text where one came, else the result's
			// own, which repeats it on a failed turn.
			said := p.apiError
			if said == "" {
				said = rec.Result
			}
			return assistant.Quote(errors.New("The coder could not finish this answer."), said)
		}
		return nil
	}
	return nil
}

// firstText is the text of an assembled message's content, its text blocks
// joined, empty where it holds none or cannot be read: it is only ever quoted,
// so a shape this version does not know costs nothing.
func firstText(content json.RawMessage) string {
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(content, &blocks); err != nil {
		return ""
	}
	var parts []string
	for _, part := range blocks {
		if part.Type == "text" && strings.TrimSpace(part.Text) != "" {
			parts = append(parts, strings.TrimSpace(part.Text))
		}
	}
	return strings.Join(parts, " ")
}

// emitText sends one piece of assistant text, with the block separator in front
// of it when a block boundary stands between it and the text that went out
// before. The boundary is the stream's own, so the first block of a turn gets
// nothing in front of it, the last gets nothing behind it, and a block that
// carried no text at all (a tool call, a thinking block) leaves one seam and
// not two.
func (p *claudeParser) emitText(text string) {
	if p.sentText && p.blockPending {
		p.events <- assistant.Event{Kind: assistant.EventDelta, Text: assistant.BlockSeparator}
	}
	p.blockPending = false
	p.sentText = true
	p.events <- assistant.Event{Kind: assistant.EventDelta, Text: text}
}

// skipUnreadable notes a line this parser could not decode and lets the turn
// read on. The line travels into the log in shortened form, so the next time a
// record like it arrives the log says what it was. Ending the turn here is
// what this parser used to do, and that killed conversations over records
// claude sends in passing while claude itself carried on to a successful
// result.
func (p *claudeParser) skipUnreadable(line []byte, err error) {
	log.Printf("claude assistant: unreadable output record: %v: %s", err, assistant.UnreadableLine(line))
}

// reportUsage sends the context reading of this turn, once, on the record that
// closes it. The window comes from the run itself where the run says it, which
// is what keeps a model with an unusual window (a long context variant of a
// model whose plain form is far smaller) from being measured against the wrong
// number.
func (p *claudeParser) reportUsage(rec claudeResultRecord) {
	if p.tokens <= 0 {
		return
	}
	window := 0
	for name, model := range rec.ModelUsage {
		if model.ContextWindow <= 0 {
			continue
		}
		if name == p.model || model.CanonicalModel == p.model {
			window = model.ContextWindow
			break
		}
	}
	if window == 0 && p.window != nil && p.picked != "" {
		window = p.window(p.picked)
	}
	if window == 0 && p.window != nil {
		window = p.window(p.model)
	}
	if window == 0 {
		// The table is keyed by coder, because the same model does not have the
		// same window under every CLI. claude has no context tiers.
		window = assistant.ContextWindow("claude", p.model, "")
	}
	p.events <- assistant.Event{
		Kind:  assistant.EventUsage,
		Usage: &assistant.ContextUsage{Model: p.model, Tokens: p.tokens, Window: window},
	}
}

func (p *claudeParser) Finish() error {
	if !p.sawResult {
		return errors.New("The coder stopped before it finished the answer.")
	}
	return nil
}

// Diagnose has nothing left to name for a missing login: claude writes that into
// a record on standard output and leaves standard error empty, measured on a CLI
// that was never logged in, so Line already decided it. The pattern over
// standard error stays as a fallback for a version that starts writing it there
// after all. A model claude does not know is decided in Line the same way, by
// the record alone, and standard error only adds the name to that refusal, see
// unrecognizedModel. Nothing here looks at the raw output or at the result
// text: both carry the answer on a turn that worked, and a turn whose answer
// talks about logins is not a login failure.
func (p *claudeParser) Diagnose(err error, stderr string) error {
	if p.picked != "" && (strings.Contains(stderr, upgradeRequired) || strings.Contains(stderr, upgradeFailed)) {
		return launcherPlanRefusal(p.picked)
	}
	if p.picked != "" && slices.ContainsFunc(signinRequired, func(line string) bool { return strings.Contains(stderr, line) }) {
		return errLauncherSignin
	}
	if assistant.LooksLikeLogin(stderr) {
		return assistant.ErrNotLoggedIn
	}
	if p.modelUnknown {
		return assistant.UnknownModel(unrecognizedModel(stderr))
	}
	return nil
}

// unrecognizedModel reads the name out of the line claude writes to standard
// error for a model it does not recognize,
// `[claude-code:unrecognized_model] {"model":"no-such-model","query_source":"sdk"}`
// (Claude Code 2.1.280): a fixed tag and JSON behind it, so the name is read
// out of a field and not out of a sentence. The line does not say why a turn
// failed: claude also writes it when an Ollama model fails with a 401, 402 or
// 403 (2.1.358). The result is empty when the line is missing or holds no
// readable name.
func unrecognizedModel(stderr string) string {
	for _, line := range strings.Split(stderr, "\n") {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), "[claude-code:unrecognized_model]")
		if !ok {
			continue
		}
		var rec struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal([]byte(strings.TrimSpace(rest)), &rec)
		return strings.TrimSpace(rec.Model)
	}
	return ""
}
