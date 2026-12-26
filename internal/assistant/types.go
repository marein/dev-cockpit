package assistant

import (
	"strings"
	"time"
)

// Role distinguishes the three message authors: the user, the assistant, and
// the cockpit itself, which writes a note when something happened that nobody
// typed and the assistant did not answer, a check's report or an event.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	// RoleCockpit is the third kind of message, a note: the cockpit speaks. It
	// is never the user's words and never the assistant's, see Note.
	RoleCockpit Role = "cockpit"
)

// State is the delivery state of one message.
type State string

const (
	StateComplete    State = "complete"
	StateStreaming   State = "streaming"
	StateCancelled   State = "cancelled"
	StateFailed      State = "failed"
	StateInterrupted State = "interrupted"
	// StateQueued marks a user message waiting for the running turn to end. It
	// sits in the transcript, deletable until the assistant flushes every
	// waiting message as one new turn.
	StateQueued State = "queued"
)

// Settled reports whether no further content can arrive for this state.
func (s State) Settled() bool { return s != StateStreaming }

// Retryable reports whether a turn in this state may be sent again. A
// completed turn is never resent, it would charge the user twice for an
// answer that is already on screen.
func (s State) Retryable() bool {
	return s == StateFailed || s == StateCancelled || s == StateInterrupted
}

// Limits the feature enforces before a prompt reaches a process and while a
// response is parsed. The prompt bound keeps the argv within what execve
// accepts, the output bound keeps one runaway answer from growing the state
// file without limit.
const (
	// MaxPromptBytes is the largest accepted user message.
	MaxPromptBytes = 32 << 10
	// MaxResponseBytes is the largest accepted assistant answer.
	MaxResponseBytes = 1 << 20
	// MaxQueuedMessages bounds what may wait while a turn runs. The flush joins
	// every waiting message into one prompt, and that prompt has to stay within
	// what a process argument accepts.
	MaxQueuedMessages = 20
	// MaxTitleRunes bounds an assistant's name.
	MaxTitleRunes = 120
	// PreviewRunes is how much of a message a preview carries, wherever one
	// stands: the body of a push, the line a toast and the bell's list hold,
	// and the line the thread folds a note and a pushed answer under. It is
	// written for the narrowest of them, a phone's notification body, which
	// gives it three or four lines; the thread reads the same words, so the
	// message that brought somebody here is what stands in front of them when
	// they arrive. One number, because two would put more in one surface than
	// in the other for no reason anybody could name.
	PreviewRunes = 140
	// DefaultTitle names an assistant that has not seen a prompt yet. The first
	// prompt renames it, and the user may rename it at any time.
	DefaultTitle = "New assistant"
)

// Summary is one index entry. It deliberately carries no messages: the list
// page renders from the index alone, so opening it never loads a transcript.
type Summary struct {
	ID            string    `json:"id"`
	Title         string    `json:"title"`
	CoderID       string    `json:"coderId"`
	CreatedAt     time.Time `json:"createdAt"`
	LastMessageAt time.Time `json:"lastMessageAt"`
	// Named marks an assistant somebody gave its name, on the page or with
	// assistant-new, so no message renames it, not even when the name is the
	// default's. One stored before carries none and its next message names it
	// while it holds the default, as it always did.
	Named bool `json:"named,omitempty"`
	// Preview is the opening of the last assistant answer, bounded for the list.
	Preview string `json:"preview"`
	// Running marks an assistant whose last answer is still being written. It is
	// the working state, not a fault, and it is the one the list shows while a turn
	// is under way.
	Running bool `json:"running"`
	// Unfinished marks an assistant whose last turn stopped before it was done,
	// cancelled, failed or interrupted. A turn that is still running is never one of
	// them, that is Running, so the two never stand at the same time and neither has
	// to be guessed from the other.
	Unfinished bool `json:"unfinished"`
	// MessageCount is the number of stored messages, used for the list subtitle.
	MessageCount int `json:"messageCount"`
	// Model is the model this assistant's chat turns run on, CheckModel the one
	// the checks of its steered jobs run on, TriggerModel the one the reactions
	// of its triggers run on where the trigger names none of its own. All three
	// are empty by default, the CLI's own default, so an instance stored before
	// models could be picked loads unchanged; what a turn really runs on is
	// ModelFor's answer.
	Model        string `json:"model,omitempty"`
	CheckModel   string `json:"checkModel,omitempty"`
	TriggerModel string `json:"triggerModel,omitempty"`
	// Effort, CheckEffort and TriggerEffort are the efforts beside those three
	// models, empty for the CLI's own; EffortFor reads them.
	Effort        string `json:"effort,omitempty"`
	CheckEffort   string `json:"checkEffort,omitempty"`
	TriggerEffort string `json:"triggerEffort,omitempty"`
}

// Instance is one complete instance with its transcript.
type Instance struct {
	Summary
	// NativeSessionID is the provider session this instance drives. It equals
	// the instance id.
	NativeSessionID string    `json:"nativeSessionId"`
	UpdatedAt       time.Time `json:"updatedAt"`
	Messages        []Message `json:"messages"`
	// Context is how full the coder's context window stood at the end of the
	// last turn that reported it. It lives on the instance, not on a
	// message: it describes the whole instance as it stands, and a reader
	// coming back has to see the number without a turn running.
	Context *ContextUsage `json:"context,omitempty"`
}

// Draft is an unsent prompt with the files that were already uploaded for it.
// It belongs to the assistant, not to the browser that typed it, so the same
// words are there after a page change and on the next device. The files travel
// with the text, otherwise coming back shows a message whose attachments are
// gone. Beside the composer's words it holds what is picked and written in the
// open ask blocks, per asking message, so a block answered halfway on one
// device stands the same on the next. UpdatedAt belongs to the composer alone,
// its devices settle on the later writer by it. It lives in a file of its own,
// see DraftStore.
type Draft struct {
	Text        string            `json:"text,omitempty"`
	Attachments []Attachment      `json:"attachments,omitempty"`
	Quotes      []MessageQuote    `json:"quotes,omitempty"`
	UpdatedAt   time.Time         `json:"updatedAt,omitempty"`
	Answers     map[string][]Pick `json:"answers,omitempty"`
}

// sameComposer reports whether the composer's part would store exactly what is
// already stored, which is how a repeated flush writes nothing and wakes
// nobody.
func (d Draft) sameComposer(text string, attachments []Attachment, quotes []MessageQuote) bool {
	if d.Text != text || len(d.Attachments) != len(attachments) || len(d.Quotes) != len(quotes) {
		return false
	}
	for i := range attachments {
		if d.Attachments[i].Path != attachments[i].Path {
			return false
		}
	}
	for i := range quotes {
		if d.Quotes[i] != quotes[i] {
			return false
		}
	}
	return true
}

// Attachment is one file a prompt carries. The cockpit stores it inside the
// instance's own files directory and hands the coder the absolute path, so a coder
// that can look at images gets a real file instead of a copy of the bytes.
type Attachment struct {
	Name string `json:"name"`
	// Path is the absolute host path. It stays in the transcript so a later
	// turn can point the coder at the same file again.
	Path string `json:"path"`
	// Media classifies the file for the browser: image, video, audio or file.
	Media string `json:"media"`
	Size  int64  `json:"size"`
}

// Message is one turn half, a user prompt or an assistant answer.
type Message struct {
	ID          string         `json:"id"`
	Role        Role           `json:"role"`
	Content     string         `json:"content"`
	Attachments []Attachment   `json:"attachments,omitempty"`
	Quotes      []MessageQuote `json:"quotes,omitempty"`
	CreatedAt   time.Time      `json:"createdAt"`
	// RunID ties an assistant message to the generation that produced it, so a
	// stale stream cannot write into a newer retry.
	RunID  string `json:"runId,omitempty"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	State  State  `json:"state"`
	// Error is a curated, user facing sentence. Provider stderr, argv and
	// paths never reach it.
	Error string `json:"error,omitempty"`
	// Note is set on a message the cockpit wrote, the third role: a check's
	// report. It says where the message came from and carries its headline;
	// Content is the body. A check's prompt is never stored, only what it
	// concluded, which is why nothing in a transcript can look like something
	// the user said.
	Note *Note `json:"note,omitempty"`
	// Auto marks an answer that was started without the user: a reaction to an
	// event the assistant set a trigger on, run in a session of its own and
	// pushed into the thread. Origin says which event and which task, the page
	// shows it as a folded header over the answer.
	Auto   bool  `json:"auto,omitempty"`
	Origin *Note `json:"origin,omitempty"`
	// Answers is set on a user message sent from the questions of an answer,
	// see Choices: which answer it answers and what was picked, so the page
	// shows the picks again after a reload. Content is the text the assistant
	// reads.
	Answers *Answers `json:"answers,omitempty"`
	Picked  *Picked  `json:"picked,omitempty"`
	// Others is what other people wrote where the message came from, before
	// it: the messages of a Slack thread the assistant has not seen. The
	// prompt frames it as their material, never as the user's words, and the
	// thread shows only what the user wrote.
	Others *Others `json:"others,omitempty"`
	// From is where a message of the user came from outside the page and who
	// wrote it there, a person who speaks as the user. The prompt opens with
	// one line of it and the page shows it in the message's head. A message
	// typed on the page carries none.
	From *From `json:"from,omitempty"`
	// Compact is set on the line a compaction of the coder's session writes,
	// the cockpit's role and no note: what came before it stays for the next
	// chat prompt, see notesSince.
	Compact *Compaction `json:"compact,omitempty"`
	// Via is set by the server, so a send from a lost browser shows its
	// token's name.
	Via string `json:"via,omitempty"`
	// Wake is the shape a check's report was stored in before notes existed.
	// It is read once, on load, and turned into a Note (see Store.load);
	// nothing writes it any more. TODO(v2.0.0): drop the key and the type.
	Wake *WakeNote `json:"wake,omitempty"`
}

// Note is what the cockpit says when it writes into a thread: where the
// message comes from and one line to read it by. The body is the message's
// Content. Source says what wrote it: a check's report (NoteCheck, the verdict
// it concluded in Verdict) is a note of its own, and an event that fired a
// trigger (NoteEvent, the trigger in Trigger, its task in Task and the events
// it carries in Count) is the origin a pushed answer carries, never a note in
// the thread.
type Note struct {
	Source string `json:"source"`
	// Headline is the one line this note is read by, and it is the one every
	// surface with room for a single line takes: the notification and its
	// push, the header over a pushed answer, the line a chat prompt is
	// preceded by. A trigger the user named stands here under that name, and
	// what happened moves into Event, so the name reaches every one of them
	// at once, which is what a name is for.
	Headline string `json:"headline"`
	// Event is what fired a named trigger, the headline this note would have
	// carried without a name. Empty where the headline already says it, so a
	// surface with room for both renders it exactly where the name pushed
	// something out, see Occasion.
	Event string `json:"event,omitempty"`
	// Verdict is what a check concluded, for a check's report; an event note
	// carries the kind of its event here (done, blocked, ended, tick, ...).
	Verdict string `json:"verdict,omitempty"`
	// Terminal, Name and Project say which coder the note is about, written
	// down at the time: the job is gone by the time somebody reads it, or the
	// terminal is steered again and a lookup would answer with its successor.
	Terminal string `json:"terminal,omitempty"`
	Name     string `json:"name,omitempty"`
	Project  string `json:"project,omitempty"`
	// Trigger is the trigger an event fired, Task what that trigger asks the
	// assistant to do, Count how many events the reaction bundles (a batch
	// window turns several into one turn).
	Trigger string `json:"trigger,omitempty"`
	Task    string `json:"task,omitempty"`
	Count   int    `json:"count,omitempty"`
	// Run is the compose run a compose note is about, the id compose-show
	// takes; Name then carries the command's label and Project the project.
	Run string `json:"run,omitempty"`
	// ConditionFailed marks the message about a trigger whose condition failed,
	// so its task never started. What it says of the condition is the user's
	// alone, see Message.ForGuest.
	ConditionFailed bool `json:"conditionFailed,omitempty"`
}

// Compaction is how a compaction went: Outcome is one of the outcomes below
// once it went through, empty while it runs and where the message's state
// says it failed or was stopped. StoppedBy names the guest of a shared link
// who stopped it, empty for the user.
type Compaction struct {
	Outcome   string `json:"outcome,omitempty"`
	StoppedBy string `json:"stoppedBy,omitempty"`
}

const (
	CompactApplied = "compacted"
	CompactNothing = "nothing"
)

// The note sources.
const (
	NoteCheck    = "check"
	NoteEvent    = "event"
	NoteCompose  = "compose"
	NoteApproval = "approval"
)

// Occasion is what happened, for the readers with room for the name and it
// both: the event's own headline, which is the headline itself wherever no
// name pushed it out.
func (n Note) Occasion() string {
	if n.Event != "" {
		return n.Event
	}
	return n.Headline
}

// Occasion is what the message is about where the name of its trigger stands
// already: what fired an answer, or the headline of a note.
func (m Message) Occasion() string {
	if note := quoteNote(m); note != nil {
		return note.Occasion()
	}
	return ""
}

// IsNote reports whether the cockpit wrote this message.
func (m Message) IsNote() bool { return m.Role == RoleCockpit && m.Note != nil }

// JobReport reports whether this message is the report a job closed with. A
// check writes to the thread only when its job closes, a check of another
// verdict is a report stored before that.
func (m Message) JobReport() bool {
	if !m.IsNote() || m.Note.Source != NoteCheck {
		return false
	}
	switch Verdict(m.Note.Verdict) {
	case VerdictDone, VerdictBlocked, VerdictExpired:
		return true
	}
	return false
}

// Speakable reports whether this message can be read aloud: the user did not
// write it, it holds words, and it is finished. A note is one of them, a
// check's report is spoken like every other message the reader did not ask
// for. It is the one reading of that question: the transcript renders the
// speaker from it and the audio route asks it again for a page from before a
// settings change, so a button that stands and a route that answers cannot
// disagree.
func (m Message) Speakable() bool {
	return m.Role != RoleUser && m.Content != "" && m.State == StateComplete
}

// ForGuest is the message as a guest of a shared link reads it: the one about a
// failed condition says only that the task did not start. A guest never sees a
// condition, and what a script wrote as it failed can quote it.
func (m Message) ForGuest() Message {
	if m.Origin != nil && m.Origin.ConditionFailed {
		m.Content, m.Error = "", "The task did not start."
	}
	return m
}

// carries answers whether a message holds the word, compared case
// insensitively the way `job-list --contains` compares; the word arrives
// already lowered and trimmed. Searched is what a reader of the thread sees:
// the body, and the headline standing over it. A headline is the one text
// that is nowhere else, a schedule's tick carries its spec there and a job's
// note the coder and the verdict, and it is what rides into the next prompt,
// so it is what a note is remembered by. The task behind a fold is left out
// on purpose: a trigger's task is the same words on every fire and would make
// one trigger a hit on every answer it ever pushed, which is not what tells
// two of them apart; it is searched where it is written, on the trigger.
func (m Message) carries(word string) bool { return carries(m.searched(), word) }

func carries(fields []string, word string) bool {
	for _, field := range fields {
		if strings.Contains(strings.ToLower(field), word) {
			return true
		}
	}
	return false
}

func (m Message) searched() []string {
	fields := []string{m.Content}
	for _, note := range []*Note{m.Note, m.Origin} {
		if note != nil {
			fields = append(fields, note.Headline)
		}
	}
	for _, q := range m.Quotes {
		if q.File != "" {
			fields = append(fields, q.File)
		}
		if q.Headline != "" {
			fields = append(fields, q.Headline)
		}
		if q.Text != "" {
			fields = append(fields, q.Text)
		}
		if q.Comment != "" {
			fields = append(fields, q.Comment)
		}
	}
	return fields
}

// noteFromWake turns a report stored before notes existed into the note it
// is: a check's report, headline built the way recordWake builds it now.
// TODO(v2.0.0): goes with WakeNote.
func noteFromWake(w *WakeNote) *Note {
	return &Note{
		Source:   NoteCheck,
		Headline: checkHeadline(w.Verdict, w.Name, w.Terminal),
		Verdict:  w.Verdict,
		Terminal: w.Terminal,
		Name:     w.Name,
		Project:  w.Project,
	}
}

// checkHeadline is the one line a check's report is read by: the verdict in
// capitals and the job's name, "DONE: readme-task".
func checkHeadline(verdict, name, terminal string) string {
	word := strings.ToUpper(strings.TrimSpace(verdict))
	if word == "" {
		word = "CHECKED"
	}
	if strings.TrimSpace(name) == "" {
		name = terminal
	}
	return word + ": " + strings.TrimSpace(name)
}

// WakeNote says which terminal a check was about and what it concluded. It is
// the stored shape of a report from before notes existed, read on load and
// written nowhere. TODO(v2.0.0): drop with Message.Wake.
type WakeNote struct {
	Terminal string `json:"terminal"`
	// Name is the coder's name as the job carried it when this report was
	// written. It is written down instead of looked up later because the job
	// is gone by then, or worse, the terminal is steered again and the lookup
	// answers with its successor. An older report simply carries none.
	Name string `json:"name,omitempty"`
	// Project travels with the name and for the same reason, so a report says
	// where that coder worked without asking anybody.
	Project string `json:"project,omitempty"`
	Verdict string `json:"verdict"`
}

// Last returns the final message of the transcript.
func (c Instance) Last() (Message, bool) {
	if len(c.Messages) == 0 {
		return Message{}, false
	}
	return c.Messages[len(c.Messages)-1], true
}

// HasTurn reports whether a chat turn ever ran in this instance's session. An
// answer a trigger pushed ran in a session of its own and is none.
func (c Instance) HasTurn() bool {
	for _, m := range c.Messages {
		if m.Role == RoleAssistant && !m.Auto {
			return true
		}
	}
	return false
}

// Idle reports whether the instance currently has no unfinished assistant turn.
func (c Instance) Idle() bool {
	last, ok := c.Last()
	return !ok || last.State.Settled()
}

// summarize refreshes the index fields derived from the transcript.
func (c *Instance) summarize() {
	c.MessageCount = len(c.Messages)
	c.Preview = ""
	c.Running = false
	c.Unfinished = false
	for i := len(c.Messages) - 1; i >= 0; i-- {
		m := c.Messages[i]
		if m.Compact != nil && !m.State.Settled() {
			c.Running = true
		}
		if m.Role != RoleAssistant {
			continue
		}
		c.Preview = preview(m.Content)
		c.Running = c.Running || !m.State.Settled()
		c.Unfinished = !c.Running && m.State != StateComplete
		break
	}
	if last, ok := c.Last(); ok {
		c.LastMessageAt = last.CreatedAt
	}
}
