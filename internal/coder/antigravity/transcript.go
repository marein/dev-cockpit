package antigravity

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

// agy writes a conversation step by step into
// brain/<id>/.system_generated/logs/transcript_full.jsonl, one JSON line per
// step once the step is done or canceled: the person's message (USER_INPUT,
// its words between <USER_REQUEST> tags), the model's answer
// (PLANNER_RESPONSE, its text and the tool calls it makes), a tool's result
// and the reports of work a turn left in the background (SYSTEM_MESSAGE),
// which wake the model. An answer without a tool call ends the turn, a
// canceled one carries the status CANCELED, Escape and Ctrl+C alike.
// created_at is when a step began, in whole seconds. transcript.jsonl beside
// it cuts long texts, the full one keeps them. All verified on 1.5.30.

const (
	transcriptFile      = "transcript_full.jsonl"
	transcriptLineLimit = 1 << 20
	transcriptTailBytes = 512 << 10
	stepUser            = "USER_INPUT"
	stepAnswer          = "PLANNER_RESPONSE"
	stepReport          = "SYSTEM_MESSAGE"
	statusCanceled      = "CANCELED"
	statusError         = "ERROR"
	questionTool        = "ask_question"
	requestOpen         = "<USER_REQUEST>"
	requestClose        = "</USER_REQUEST>"
)

type step struct {
	Index     *int       `json:"step_index"`
	Type      string     `json:"type"`
	Status    string     `json:"status"`
	CreatedAt string     `json:"created_at"`
	Content   string     `json:"content"`
	Model     string     `json:"model"`
	ToolCalls []toolCall `json:"tool_calls"`
}

type toolCall struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

// words answers what a person wrote, without what agy sends the model beside
// it: the local time, a changed setting, the names of uploaded pictures.
func (s step) words() string {
	content := s.Content
	if open := strings.Index(content, requestOpen); open >= 0 {
		if end := strings.LastIndex(content, requestClose); end > open {
			content = content[open+len(requestOpen) : end]
		}
	}
	return strings.TrimSpace(content)
}

// ended says the step ended its turn early.
func (s step) ended() bool {
	return s.Status == statusCanceled || s.Status == statusError
}

func (s step) id() string {
	if s.Index == nil {
		return ""
	}
	return "s" + strconv.Itoa(*s.Index)
}

func (s step) at() time.Time {
	at, _ := coder.ParseTimestamp(s.CreatedAt)
	return at
}

// spokenAt is the latest moment a step may have begun: agy dates it in whole
// seconds, and a step of a terminal's life must never read as older than the
// terminal, which the manager takes for a turn a previous life left open.
func (s step) spokenAt() time.Time {
	at := s.at()
	if at.IsZero() || at.Nanosecond() != 0 {
		return at
	}
	return at.Add(time.Second - time.Nanosecond)
}

// transcriptPath is where agy keeps the transcript of a conversation. The id
// comes from outside, so it has to be one agy mints before it names a file.
func transcriptPath(root, sessionID string) (string, error) {
	id, err := validSessionID(sessionID)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, brainDir, id, ".system_generated", "logs", transcriptFile), nil
}

// openTranscript opens a transcript at its end when tail is set: only the
// last turns matter there, and a conversation whose tools printed a lot runs
// to many megabytes. The first line after the seek is a fragment and dropped.
func openTranscript(path string, tail int64) (*bufio.Reader, func(), error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, coder.NoRecordYet("This session has no record yet.")
	}
	if err != nil {
		return nil, nil, err
	}
	cut := false
	if info, err := f.Stat(); err == nil && tail > 0 && info.Size() > tail {
		_, err := f.Seek(info.Size()-tail, io.SeekStart)
		cut = err == nil
	}
	reader := bufio.NewReaderSize(f, 64<<10)
	if cut {
		_, _ = coder.ReadLine(reader, transcriptLineLimit)
	}
	return reader, func() { _ = f.Close() }, nil
}

func eachStep(reader *bufio.Reader, visit func(step)) error {
	for {
		raw, err := coder.ReadLine(reader, transcriptLineLimit)
		if len(raw) > 0 {
			var s step
			if json.Unmarshal(raw, &s) == nil {
				visit(s)
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// indexGrace is how long a turn the transcript reads as open stands against
// agy's index: agy writes the person's message a moment before its index
// says the run started, 0.2 s measured on 1.5.30.
const indexGrace = 2 * time.Second

// SessionActivity reports what a conversation last said and whether its turn
// is over, read from the end of its transcript. A turn canceled before its
// answer began leaves no step there, only agy's index says it is over. A turn
// that ended while work it left in the background runs is not over either,
// agy's index says so once it caught up with the turn's end.
func (p *Coder) SessionActivity(sessionID string, entries, budget int) (coder.Activity, error) {
	path, err := transcriptPath(p.sessions.root, sessionID)
	if err != nil {
		return coder.Activity{}, err
	}
	reader, done, err := openTranscript(path, transcriptTailBytes)
	if err != nil {
		return coder.Activity{}, err
	}
	defer done()
	activity, err := readActivity(reader, entries, budget)
	if err != nil || activity.Empty {
		return activity, err
	}
	index := p.sessions.readSummaries()[strings.TrimSpace(sessionID)]
	if index.idle {
		if index.pending {
			activity.Finished, activity.InToolCall = false, false
		} else if !activity.Finished && p.sessions.now().Sub(activity.LastMessageAt) > indexGrace {
			activity.Finished, activity.InToolCall = true, false
		}
	}
	return activity, nil
}

// TurnWaiting reports whether agy's index still marks the conversation not
// fully idle, either because the index has not caught up with the turn's end
// yet or because background work still runs after it.
func (p *Coder) TurnWaiting(sessionID string) bool {
	return p.sessions.readSummaries()[strings.TrimSpace(sessionID)].pending
}

// readActivity renders the steps, keeping the last entries lines and spending
// at most budget runes, see coder.ActivityBounds. A turn is open from the
// person's message or a report that wakes the model until an answer without a
// tool call or a step that was canceled or failed. A call is open until the
// next step, the tool's result.
func readActivity(reader *bufio.Reader, entries, budget int) (coder.Activity, error) {
	keep, line := coder.ActivityBounds(entries, budget)
	var lines, tools []string
	say := func(text string) {
		lines = append(lines, text)
		if len(lines) > keep {
			lines = lines[len(lines)-keep:]
		}
	}
	flushTools := func() {
		if len(tools) > 0 {
			say("coder ran " + strings.Join(tools, ", "))
			tools = nil
		}
	}
	finished, empty, inTool := true, true, false
	var spokeAt time.Time
	err := eachStep(reader, func(s step) {
		switch s.Type {
		case stepUser:
			flushTools()
			if text := s.words(); text != "" {
				say("user: " + coder.OneLine(text))
			}
			finished, inTool = false, false
		case stepReport:
			finished, inTool = false, false
		case stepAnswer:
			if text := strings.TrimSpace(s.Content); text != "" {
				flushTools()
				say("coder: " + coder.OneLine(text))
			}
			for _, call := range s.ToolCalls {
				tools = append(tools, call.Name)
			}
			inTool = len(s.ToolCalls) > 0
			finished = !inTool
		default:
			if !inTool {
				return
			}
			inTool = false
		}
		if s.ended() {
			finished, inTool = true, false
		}
		empty = false
		spokeAt = s.spokenAt()
	})
	if err != nil {
		return coder.Activity{}, err
	}
	flushTools()
	return coder.Activity{
		Text:          coder.SpendActivityBudget(lines, line, budget),
		Finished:      finished,
		InToolCall:    !finished && inTool,
		LastMessageAt: spokeAt,
		Empty:         empty,
	}, nil
}

// SessionConversation hands over what was said in a conversation with its
// structure standing, for the copy view. A coder turn holds the answers and
// tool calls from one message of the person to the next, a tool call is the
// line that names the tool and what it was about.
func (p *Coder) SessionConversation(sessionID string) ([]coder.Message, error) {
	path, err := transcriptPath(p.sessions.root, sessionID)
	if err != nil {
		return nil, err
	}
	reader, done, err := openTranscript(path, 0)
	if err != nil {
		return nil, err
	}
	defer done()
	var b coder.TurnBuilder
	err = eachStep(reader, func(s step) {
		switch s.Type {
		case stepUser:
			b.CloseTurn()
			if text := s.words(); text != "" {
				b.Add(coder.Message{Role: coder.RoleUser, Parts: []coder.Part{{Kind: coder.PartText, Text: text}}}, s.id(), s.at())
			}
		case stepAnswer:
			if text := strings.TrimSpace(s.Content); text != "" {
				b.AddPart(s.id(), s.at(), coder.Part{Kind: coder.PartText, Text: text})
			}
			for _, call := range s.ToolCalls {
				b.AddPart(s.id(), s.at(), coder.Part{Kind: coder.PartTool, Tool: call.Name, Text: coder.ToolLine(call.Name, call.Args)})
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return b.Messages(), nil
}

// answerModel is the slug of the model an answer step ran on, as agy names it
// in the transcript. It is empty when the step is not found there.
func answerModel(root, conversationID string, index *int) string {
	if index == nil {
		return ""
	}
	path, err := transcriptPath(root, conversationID)
	if err != nil {
		return ""
	}
	reader, done, err := openTranscript(path, transcriptTailBytes)
	if err != nil {
		return ""
	}
	defer done()
	model := ""
	_ = eachStep(reader, func(s step) {
		if s.Type != stepAnswer || s.Index == nil || *s.Index != *index {
			return
		}
		if name, err := assistant.CleanModel(s.Model); err == nil {
			model = name
		}
	})
	return model
}

// lastModel is the slug of the model the newest answer step ran on, as agy
// names it in the transcript. It reads the tail first and falls back to the
// full transcript when long tool output pushed the newest answer past the tail.
func lastModel(root, conversationID string) string {
	if root == "" {
		return ""
	}
	path, err := transcriptPath(root, conversationID)
	if err != nil {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	if info.Size() > transcriptTailBytes {
		if model := scanLastModel(path, transcriptTailBytes); model != "" {
			return model
		}
	}
	return scanLastModel(path, 0)
}

func scanLastModel(path string, tail int64) string {
	reader, done, err := openTranscript(path, tail)
	if err != nil {
		return ""
	}
	defer done()
	model := ""
	_ = eachStep(reader, func(s step) {
		if s.Type != stepAnswer {
			return
		}
		if name, err := assistant.CleanModel(s.Model); err == nil && name != "" {
			model = name
		}
	})
	return model
}

// questionPending says the newest step of a conversation is an answer that
// put a question to the person, which stands until its result is written.
// Only the end of the transcript is read.
func questionPending(root, conversationID string) bool {
	path, err := transcriptPath(root, conversationID)
	if err != nil {
		return false
	}
	reader, done, err := openTranscript(path, questionTailBytes)
	if err != nil {
		return false
	}
	defer done()
	var last step
	if eachStep(reader, func(s step) { last = s }) != nil {
		return false
	}
	if last.Type != stepAnswer || last.ended() {
		return false
	}
	for _, call := range last.ToolCalls {
		if call.Name == questionTool {
			return true
		}
	}
	return false
}

// questionTailBytes is how much of a transcript the question check reads: the
// status line asks on every run while a tool works, and the step that asks
// is the newest one.
const questionTailBytes = 64 << 10
