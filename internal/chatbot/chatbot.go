// Package chatbot is what the cockpit's chat bots share: threads tied to
// assistants, the owner and invited users, requests of others, questions and
// approvals as buttons, the coder of a new assistant, and what an assistant
// posts sent to its thread. A platform connects, reads and formats behind
// Platform.
package chatbot

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"strings"
	"sync"
	"time"
)

// Assistants is what a bot does with the cockpit's assistants, answered the
// way the assistants page does it.
type Assistants interface {
	// New makes an assistant on a coder the way the page's New does, without
	// a message.
	New(coder string) (assistant string, err error)
	// Coders are the installed coders the page's New offers, in its order.
	Coders() []Coder
	// Attach stores a file for the next message the way the page's composer
	// does, within its limit, and answers the name the message carries.
	Attach(assistant, name string, size int64, src io.Reader) (string, error)
	// Send sends a message into an assistant as if typed on its page.
	Send(assistant string, p Prompt) (message string, err error)
	// File is the file a link of an assistant's answer names, its real path
	// inside that assistant's workspace, an error for anything else.
	File(assistant, link string) (string, error)
	// Read is an assistant's thread, false once it is gone.
	Read(assistant string) (Thread, bool)
	// Title is what the page calls an assistant.
	Title(assistant string) string
	// Stamps names every assistant with a value that moves whenever its
	// thread does.
	Stamps() map[string]string
	// Keep stores the picks of open questions the way the page keeps them,
	// one per question.
	Keep(assistant, message string, picks []Pick) error
	// Answer sends the picks the way the page's Send answers does and
	// answers the message it became.
	Answer(assistant, message string, picks []Pick, from From) (string, error)
	// Hear transcribes a voice message the way the composer's talk button
	// does, an error saying in one sentence why it cannot.
	Hear(ctx context.Context, clip []byte) (string, error)
	// Approvals are the approvals that wait for the owner's decision now.
	Approvals() []Approval
	// Decide settles an approval the way the page's dialog does.
	Decide(assistant, approval string, approve bool) error
}

// Approval is an action that waits for the owner's approval, as the page's
// dialog shows it.
type Approval struct {
	ID        string
	Assistant string
	What      string
	Rows      []Row
}

// Row is one row of an approval: a label and its value, Code where the value
// is code or a command, Note where it is a warning or a note without a label,
// Cut where the value is only the start of what the action takes.
type Row struct {
	Label string
	Value string
	Code  bool
	Note  bool
	Cut   bool
}

// Prompt is a member's message for an assistant, the user's words. Others
// is what others wrote before it in the place Where names, which the
// assistant reads as material, never as the user's words.
type Prompt struct {
	Text   string
	From   From
	Files  []string
	Others []Said
	Where  string
}

// From is where on a platform a member wrote a message and their name,
// Voice where the message is the transcript of what they said.
type From struct {
	Place string
	Name  string
	Voice bool
}

// Said is one message of a thread as the assistant reads it.
type Said struct {
	Name   string
	Bot    bool
	Member bool
	At     time.Time
	Text   string
	Files  []string
}

// Thread is an assistant's thread, Working while a turn runs.
type Thread struct {
	Working  bool
	Messages []Message
}

// Kind is who a message speaks for.
type Kind int

const (
	// KindAnswer is the assistant's own words.
	KindAnswer Kind = iota
	// KindNote is the cockpit writing into the thread: a check's report, a
	// compose run or an approval that ended, a compaction.
	KindNote
	// KindTyped is a message the owner wrote in the cockpit.
	KindTyped
)

// Message is one message of an assistant's thread. Headline is the line a
// note is read by and the event a pushed answer reacted to, Ending the
// sentence an unfinished answer ends with. A message not Settled yet holds
// back every message after it. Answers is the answer whose questions a
// message of the owner answered. Source names the place off the page a
// message of the owner was written, empty for one typed in the cockpit, and
// Guest who wrote it there where that is a guest of the owner's. Quotes are
// the passages a message of the owner quotes, shown above its text, Files its
// attachments.
type Message struct {
	ID       string
	At       time.Time
	Kind     Kind
	Text     string
	Headline string
	Ending   string
	Files    []File
	Settled  bool
	Ask      *Ask
	Answers  string
	Source   string
	Guest    string
	Quotes   []Quote
}

// File is a file of a message, Path its path, absolute or relative to the
// assistant's workspace.
type File struct{ Name, Path string }

// Quote is a passage a message quotes. Of names its author or file, Reply is
// empty for a quote without one. All three are plain text.
type Quote struct{ Of, Text, Reply string }

// Written is the head of a message of the owner: where it was written, and
// by whom for a guest's.
func Written(m Message) string {
	if m.Guest != "" {
		return "Written by " + m.Guest + " through " + m.Source
	}
	if m.Source != "" {
		return "Written in " + m.Source
	}
	return "Written in the cockpit"
}

// Ask is the questions of an answer's ask block, Fence its place among the
// answer's top level fenced blocks. Picks holds what is picked so far, what
// was sent once Answered. Passed says the thread moved on without an answer.
type Ask struct {
	Fence     int
	Questions []Question
	Picks     []Pick
	Answered  bool
	Passed    bool
}

// Question is one question of an ask block, Multi for several options.
type Question struct {
	Text    string
	Options []string
	Multi   bool
}

// Pick is the answer to one question, the options picked and a text.
type Pick struct {
	Options []int
	Text    string
}

// Platform is a chat platform's side of one connection. A thread is named
// by a tie's Channel and Thread, a post by the ref the platform answered.
type Platform interface {
	// Team is the workspace the bot is in, empty where the platform has none.
	Team() string
	// Name and Place are a user and a tie's thread as a head line names them.
	Name(user string) string
	Place(t Tie) string
	// Compose turns an assistant's message into posts, none to show nothing,
	// its files in pieces of their own. The same message gives the same pieces
	// even when a file is gone: a retry goes on at the piece that failed.
	Compose(m Message) []Piece
	// Escape escapes text for the platform's markup, so it shows as written.
	Escape(text string) string
	Post(t Tie, p Piece) (string, error)
	// Share sends files as one message. behind are the paths of the files it
	// neither sent nor named in that message.
	Share(t Tie, paths []string) (behind []string, err error)
	// Mark puts the mark that a turn runs on a post, or takes it away.
	Mark(t Tie, ref string, on bool) error
	// ShowAsk posts questions where ref is empty, else updates ref where its
	// look moved from shape, and answers the post and its look now.
	ShowAsk(t Tie, ref, message string, ask Ask, shape string) (string, string, error)
	PostApproval(t Tie, a Approval) (string, error)
	// ShowClosed shows how a post that takes no more clicks closed.
	ShowClosed(t Tie, ref, line, words string) error
	OpenDM(user string) (string, error)
	// ShowRequest posts a request into a member's direct message dm, or puts
	// ref in place, decided the way the words say, open while they are empty.
	// Approve picks one of coders where the request would start an assistant
	// whose coder is not decided.
	ShowRequest(dm, ref string, q Request, decided string, coders []Coder) (string, error)
	// Grant hands an approved request to its thread's assistant as by's turn,
	// a new one on coder where the thread has none, and answers where it went.
	Grant(q Request, by, words string, asked Said, coder string) Sent
	// AskCoder posts the buttons to pick the coder of a thread's new
	// assistant, one per coder of coders, and answers the post.
	AskCoder(t Tie, coders []Coder) (string, error)
	// Resume hands a message that waited for its coder, the record Turn.Hold
	// kept of it, to the core again with the coder a member picked.
	Resume(message json.RawMessage, coder string)
	// Say answers in a thread with one plain sentence.
	Say(channel, thread, words string)
	// Note and Refuse answer whoever clicked alone, Refuse that only o decides.
	Note(c Click, words string)
	Refuse(c Click, o Owner)
	// Words opens the form for a note or one's own words.
	Words(c Click, t Tie, ask Ask) error
	// Judge says what a failed call means and how long the platform asks to
	// wait, zero where it does not say. Halt ends the connection on FaultStop.
	Judge(err error) (Fault, time.Duration)
	Halt()
}

// Piece is one post in the platform's markup, Head and Tail small lines.
// Files are sent as one message, the rest of their piece is empty.
// Quotes stand above Text, for a platform that shows them outside its markup:
// Of and Text of each are plain text, its Reply is markup.
type Piece struct {
	Head, Text, Tail string
	Quotes           []Quote
	Files            []File
}

// Fault is what a failed call means: a later try may mend it, the thread is
// lost, the call is refused for good, the bot's credential is refused.
type Fault int

const (
	FaultAgain Fault = iota
	FaultLost
	FaultRefused
	FaultStop
)

// Act is what a button of a bot does, the id it carries: pick the option
// that follows the id, send the answers, open the form for own words, settle
// an approval, decide a request of somebody else, start a waiting message's
// assistant on the coder that follows the id.
type Act string

const (
	ActStart   Act = "coder-start-"
	ActPick    Act = "ask-pick-"
	ActSend    Act = "ask-send"
	ActWords   Act = "ask-words"
	ActApprove Act = "approval-approve"
	ActDecline Act = "approval-decline"
	ActGrant   Act = "request-approve"
	ActRefuse  Act = "request-decline"
)

// Click is a click on a button of a bot: the platform's ID of it, who
// clicked, the post Ref it stands on, what it does, the id it carries, an
// answer's, an approval's, a request's or a waiting message's, and Option,
// "<question>-<option>" of a pick, the coder of a start or of a request's
// approval.
type Click struct {
	ID, User, Channel, Thread, Ref string
	Act                            Act
	Value, Option                  string
}

// Core holds a platform's ties, owner and requests in the platform's own
// directory. A Bot runs it, one per connection.
type Core struct {
	name   string
	thread string
	dir    string
	apps   Assistants

	// mu guards the files and what follows. A bot's goroutines take it, so
	// nothing waits for a connection to end while it holds mu.
	mu     sync.Mutex
	closed *Recent
	pauses map[string]pause
	// hearing counts the messages on their way to an assistant by thread, heard
	// says one ended its way since the last scan.
	hearing map[string]int
	heard   bool
}

// New reads nothing yet. name is the platform's and thread its word for a
// thread, as the log and the messages say them.
func New(name, thread, dir string, apps Assistants) *Core {
	return &Core{name: name, thread: thread, dir: dir, apps: apps, closed: NewRecent(256), hearing: map[string]int{}}
}

func (c *Core) logf(format string, args ...any) {
	log.Printf(strings.ToLower(c.name)+": "+format, args...)
}

// Closed notes how the question of an approval closed, so its post shows
// it, also one that closed before it was posted.
func (c *Core) Closed(approval, answer string) {
	c.mu.Lock()
	c.closed.Put(approval, answer)
	c.mu.Unlock()
}
