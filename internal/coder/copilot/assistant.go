package copilot

import (
	"encoding/json"
	"errors"
	"log"
	"strings"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/clirun"
)

// assistantFlags are the flags this runner cannot work without.
var assistantFlags = []string{"--prompt", "--output-format", "--session-id", "--resume", "--allow-all-tools"}

// runner holds the store itself, not the repository interface: a turn's context
// reading is not on copilot's output at all, it stands in the session's own
// event log, and reading that is this store's job.
type runner struct {
	sessions *sessionRepository
}

// AssistantRunner returns the conversation capability, or nil when the
// installed copilot cannot do what a turn needs. A pass holds for the process,
// a miss is probed again after a pause, see coder.CapabilityProbe.
func (p *Coder) AssistantRunner() assistant.Runner {
	if !p.assistantProbe.Passed() {
		return nil
	}
	return p.runner
}

func (p *Coder) probeAssistant() bool {
	if missing := missingAssistantFlags(); len(missing) > 0 {
		log.Printf("copilot conversations disabled, the installed CLI has no %s", strings.Join(missing, ", "))
		return false
	}
	p.runner = &runner{sessions: p.sessions}
	return true
}

func missingAssistantFlags() []string {
	help := clirun.Run("copilot", "--help")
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
// is a directory copilot has never seen, and the answer to its trust prompt
// is written ahead of the turn the way it is written ahead of a terminal.
func (r *runner) TrustWorkdir(dir string) error {
	return runtime{}.TrustWorkdir(dir)
}

// Command builds one non-interactive copilot turn. A conversation has the same tools as a
// coder terminal, including the ones that change files and run commands. A
// non-interactive run cannot ask for a decision, so the approval flags carry
// what an interactive session would confirm; without them every tool that
// needs a decision fails instead of doing the work.
//
// The prompt is the value of -p and never a positional, which is what keeps a
// prompt starting with a dash text: copilot's -p takes an argument it requires,
// so it consumes the next word whatever it looks like (measured on GitHub
// Copilot CLI 1.0.78, `copilot -p --output-format json` takes the flag itself as
// the prompt). An end of options separator would therefore become the prompt, so
// this argv deliberately carries none. A model the turn names rides behind
// --model and an effort behind --reasoning-effort, and nothing else about the
// command moves for them.
func (r *runner) Command(req assistant.TurnRequest) (assistant.Command, error) {
	args := []string{"-p", req.Prompt}
	if req.Resume {
		args = append(args, "--resume", req.SessionID)
	} else {
		args = append(args, "--session-id", req.SessionID)
		if name := assistant.SessionName(req.Title); name != "" {
			args = append(args, "--name", name)
		}
	}
	// --allow-all-paths lifts copilot's path verification, which checks every
	// path against the working directory and its trusted folders. An
	// assistant turn has to reach the projects, the cockpit binary and its
	// own workspace, none of which live in its working directory, so every
	// turn carries the flag.
	args = append(args,
		"--allow-all-tools",
		"--allow-all-urls",
		"--allow-all-paths",
		"--output-format", "json",
		"--log-level", "none",
		"--no-color",
	)
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if req.Effort != "" {
		args = append(args, "--reasoning-effort", req.Effort)
	}
	return assistant.Command{Name: "copilot", Args: args}, nil
}

// compactCommand is what copilot compacts a session on. It is read as the
// command only as the whole prompt, anything in front of it makes it words.
const compactCommand = "/compact"

func (r *runner) CompactCommand(req assistant.TurnRequest) (assistant.Command, error) {
	req.Prompt = compactCommand
	return r.Command(req)
}

// Parse reads copilot's JSONL output. It is called again when a turn is picked
// up after a restart, so it carries no state from the start of the turn.
func (r *runner) Parse(sessionID string, events chan<- assistant.Event) assistant.Parser {
	return &copilotParser{sessionID: sessionID, events: events, sessions: r.sessions, delivered: map[string]bool{}}
}

// copilotParser turns the documented JSONL events into conversation events. It
// reads past anything it cannot decode, noting it in the server log; what
// stays strict is what the turn's outcome hangs on, the result record and
// Finish.
type copilotParser struct {
	sessionID string
	events    chan<- assistant.Event
	sessions  *sessionRepository
	// delivered tracks which assistant messages already arrived as deltas, so
	// the final full message record is not appended a second time. A provider
	// version that stops sending deltas still produces the complete answer.
	delivered map[string]bool
	sawResult bool
	// sentText is whether this turn has put any text out, and lastMessageID
	// which message that text belonged to. copilot carries the id on every
	// record and moves it when it starts a new message, so the seam between two
	// markdown blocks is read out of the output and never derived from the text.
	sentText      bool
	lastMessageID string
}

// copilotHead is the first pass over a record: only what routes it. Everything
// else is decoded per type, so a record whose payload has a shape this version
// does not know cannot fail records of every other type with it.
type copilotHead struct {
	Type string `json:"type"`
}

// copilotDataRecord carries the message and tool payloads, the records that
// stream an answer.
type copilotDataRecord struct {
	Data struct {
		MessageID    string `json:"messageId"`
		DeltaContent string `json:"deltaContent"`
		Content      string `json:"content"`
		ToolName     string `json:"toolName"`
	} `json:"data"`
}

// copilotCompactionRecord is how a compaction ended (GitHub Copilot CLI
// 1.0.114): applied, nothing to compact, or the error that stopped it.
type copilotCompactionRecord struct {
	Data struct {
		Success       bool   `json:"success"`
		OutcomeReason string `json:"outcomeReason"`
		Error         string `json:"error"`
	} `json:"data"`
}

// copilotResultRecord is the record that closes a turn.
type copilotResultRecord struct {
	SessionID string `json:"sessionId"`
	ExitCode  *int   `json:"exitCode"`
}

func (p *copilotParser) Line(line []byte) error {
	var head copilotHead
	if err := json.Unmarshal(line, &head); err != nil {
		p.skipUnreadable(line, err)
		return nil
	}
	switch head.Type {
	case "assistant.message_delta", "assistant.message", "tool.execution_start":
		var rec copilotDataRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			p.skipUnreadable(line, err)
			return nil
		}
		switch head.Type {
		case "assistant.message_delta":
			if rec.Data.DeltaContent == "" {
				return nil
			}
			p.delivered[rec.Data.MessageID] = true
			p.emitText(rec.Data.MessageID, rec.Data.DeltaContent)
		case "assistant.message":
			if rec.Data.Content == "" || p.delivered[rec.Data.MessageID] {
				return nil
			}
			p.delivered[rec.Data.MessageID] = true
			p.emitText(rec.Data.MessageID, rec.Data.Content)
		case "tool.execution_start":
			p.events <- assistant.Event{Kind: assistant.EventTool, Text: rec.Data.ToolName}
		}
	case "session.compaction_complete":
		var rec copilotCompactionRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			p.skipUnreadable(line, err)
			return nil
		}
		report := &assistant.CompactReport{Reason: rec.Data.Error}
		switch {
		case rec.Data.Success:
			report.Outcome = assistant.CompactApplied
		case rec.Data.OutcomeReason == "nothing_to_compact":
			report.Outcome = assistant.CompactNothing
		}
		p.events <- assistant.Event{Kind: assistant.EventCompact, Compact: report}
	case "result":
		var rec copilotResultRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			// The one record the outcome hangs on. Skipping it leaves sawResult
			// unset, so Finish names the broken turn; inventing an outcome out
			// of a line nobody could read would be worse.
			p.skipUnreadable(line, err)
			return nil
		}
		p.sawResult = true
		if rec.SessionID != "" && rec.SessionID != p.sessionID {
			log.Printf("copilot assistant: expected session %s, got %s", p.sessionID, rec.SessionID)
			return errors.New("The coder answered in a different conversation, so this turn was dropped.")
		}
		if rec.ExitCode != nil && *rec.ExitCode != 0 {
			return errors.New("The coder could not finish this answer.")
		}
	}
	return nil
}

// emitText sends one piece of assistant text, with the block separator in front
// of it when it belongs to another message than the text that went out before.
// The first message of a turn gets nothing in front of it and the last gets
// nothing behind it, and a version that stops carrying the id keeps the plain
// appended answer it had.
func (p *copilotParser) emitText(messageID, text string) {
	if p.sentText && messageID != p.lastMessageID {
		p.events <- assistant.Event{Kind: assistant.EventDelta, Text: assistant.BlockSeparator}
	}
	p.lastMessageID = messageID
	p.sentText = true
	p.events <- assistant.Event{Kind: assistant.EventDelta, Text: text}
}

// skipUnreadable notes a line this parser could not decode and lets the turn
// read on. The line travels into the log in shortened form, so the next time a
// record like it arrives the log says what it was. Ending the turn here would
// kill a conversation over a record copilot sends in passing while the run
// itself carries on to its result.
func (p *copilotParser) skipUnreadable(line []byte, err error) {
	log.Printf("copilot assistant: unreadable output record: %v: %s", err, assistant.UnreadableLine(line))
}

func (p *copilotParser) Finish() error {
	// The context reading is read here and nowhere else: copilot writes it into
	// the session's event log when the run shuts down, and a turn is one
	// non-interactive run, so the record exists exactly once per turn and only
	// after the process is gone. Nothing of it reaches standard output.
	p.reportUsage()
	if !p.sawResult {
		return errors.New("The coder stopped before it finished the answer.")
	}
	return nil
}

// Diagnose reads what copilot said when it never got going. A run without a
// login writes nothing to standard output at all and prints its whole complaint
// on standard error, so the general path is the only one there is here. A
// model copilot does not have goes the same way, one line on standard error
// and only ephemeral records on standard output, and that line names the
// refusal; so does an effort the model does not take. The effort is read
// first: one of its lines opens the way the model's line does.
func (p *copilotParser) Diagnose(err error, stderr string) error {
	if assistant.LooksLikeLogin(stderr) {
		return assistant.ErrNotLoggedIn
	}
	if effort, model, ok := effortRefusal(stderr); ok {
		return assistant.UnknownEffort(effort, model)
	}
	if name, ok := modelRefusal(stderr); ok {
		return assistant.UnknownModel(name)
	}
	return nil
}

// effortRefusal reads the lines copilot prints for an effort it refuses,
// measured on GitHub Copilot CLI 1.0.128: `Error: Reasoning effort "xhigh"
// is not supported for model "mai-code-1.1-flash".`, `Error: Model "auto"
// does not support reasoning effort configuration (requested: "high").` and
// the argument parser's `error: invalid value 'x' for '--reasoning-effort
// <level>'`. Its runtime also carries single quoted sentences, `Model 'm'
// does not support reasoning effort 'x'.` among them, so either quote is
// read. It answers the level and the model out of their quotes, either empty
// where the line names none, the run's own pick stands in for it; false where
// standard error carries no such line, which leaves the turn to fail with
// copilot's last line quoted.
func effortRefusal(stderr string) (effort, model string, ok bool) {
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "Error: Reasoning effort "):
			quoted := quotedValues(line)
			return at(quoted, 0), at(quoted, 1), true
		case strings.HasPrefix(line, "Error: Model ") && strings.Contains(line, "reasoning effort"):
			quoted := quotedValues(line)
			return at(quoted, 1), at(quoted, 0), true
		case strings.HasPrefix(line, "error: invalid value ") && strings.Contains(line, "--reasoning-effort"):
			return at(quotedValues(line), 0), "", true
		}
	}
	return "", "", false
}

// quotedValues are the stretches of text between pairs of double quotes, or
// of single quotes in a line without a pair of double ones.
func quotedValues(text string) []string {
	quote := "\""
	if strings.Count(text, quote) < 2 {
		quote = "'"
	}
	parts := strings.Split(text, quote)
	var out []string
	for i := 1; i < len(parts); i += 2 {
		out = append(out, parts[i])
	}
	return out
}

func at(values []string, i int) string {
	if i < len(values) {
		return values[i]
	}
	return ""
}

// modelRefusal reads the line copilot prints for a model it does not have,
// `Error: Model "no-such-model" from --model flag is not available.` (GitHub
// Copilot CLI 1.0.88, 1.0.128 drops `from --model flag`), and answers the
// name between its quotes; false where
// standard error carries no such line. A line about an effort is never read
// as one: worded in a way effortRefusal does not know, it would name a model
// copilot has.
func modelRefusal(stderr string) (string, bool) {
	for _, line := range strings.Split(stderr, "\n") {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), "Error: Model ")
		if !ok || strings.Contains(strings.ToLower(rest), "effort") {
			continue
		}
		name := rest
		if quoted, ok := strings.CutPrefix(rest, "\""); ok {
			name, _, _ = strings.Cut(quoted, "\"")
		}
		return strings.TrimSpace(name), true
	}
	return "", false
}

// reportUsage sends what the finished run recorded about its context. A run
// that recorded nothing readable reports nothing, so the page keeps the last
// number it had instead of showing a guess.
func (p *copilotParser) reportUsage() {
	if p.sessions == nil {
		return
	}
	usage, ok := p.sessions.contextUsage(p.sessionID)
	if !ok {
		return
	}
	p.events <- assistant.Event{Kind: assistant.EventUsage, Usage: &usage}
}
