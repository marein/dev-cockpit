package chatbot

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/statefile"
)

// HeadlineRunes bounds the one line over a message.
const HeadlineRunes = 300

// MaxFiles is how many files one message carries, either way.
const MaxFiles = 10

// Member is a user who acts with a bot, the owner or a user the owner
// invited, by their id in the workspace they were picked in. Names are read
// from the platform, never stored.
type Member struct {
	User string `json:"user"`
	Team string `json:"team"`
}

// Owner is the bot's owner and the users they invited, who may do all the
// owner may.
type Owner struct {
	Member
	Invited []Member `json:"invited,omitempty"`
}

// In says whether o owns the bot in the workspace team. A bot that does not
// know its workspace yet keeps the owner it has.
func (o Owner) In(team string) bool { return o.User != "" && (team == "" || team == o.Team) }

// May is the one answer to who acts with the bot in the workspace team.
func (o Owner) May(user, team string) (Member, bool) {
	if !o.In(team) || user == "" {
		return Member{}, false
	}
	if user == o.User {
		return o.Member, true
	}
	for _, m := range o.Invited {
		if m.User == user && m.Team == o.Team {
			return m, true
		}
	}
	return Member{}, false
}

// Members are everybody who acts with the bot in the workspace team.
func (o Owner) Members(team string) []Member {
	if !o.In(team) {
		return nil
	}
	return append([]Member{o.Member}, slices.DeleteFunc(slices.Clone(o.Invited), func(m Member) bool { return m.Team != o.Team })...)
}

// Tie is one thread of the platform and the assistant that answers in it.
// Seen is the newest message of the thread already handled, so a message
// handed twice starts nothing twice. Sent is the last message of the
// assistant that reached the thread whole, Part how many pieces of the one
// after it did (PartOf), so a restart sends nothing twice and loses nothing.
// Behind are the files of that message not sent, its last piece names them.
// Skip are messages that came from this thread and never go back. Prompt is
// the message the working mark belongs on, Working the one it stands on.
// Asks and Approvals are its posts whose look still changes. With is the
// member in whose direct message the thread stands, Cut says they lost their
// rights. Tied is the cockpit's message that tied a thread with a past: the
// bot's messages before it are not the assistant's words. Note is what an
// untied thread hears last. Wait is the first message of a thread that has
// no assistant yet, while it waits for a member to pick the coder.
type Tie struct {
	Team      string    `json:"team"`
	Channel   string    `json:"channel"`
	Thread    string    `json:"thread"`
	Assistant string    `json:"assistant"`
	Link      string    `json:"link,omitempty"`
	Seen      string    `json:"seen"`
	Sent      string    `json:"sent,omitempty"`
	SentAt    time.Time `json:"sentAt,omitzero"`
	Part      int       `json:"part,omitempty"`
	PartOf    string    `json:"partOf,omitempty"`
	Behind    []string  `json:"behind,omitempty"`
	Skip      []string  `json:"skip,omitempty"`
	Prompt    string    `json:"prompt,omitempty"`
	Working   string    `json:"working,omitempty"`
	Asks      []Shown   `json:"asks,omitempty"`
	Approvals []Shown   `json:"approvals,omitempty"`
	With      string    `json:"with,omitempty"`
	Cut       bool      `json:"cut,omitempty"`
	Tied      string    `json:"tied,omitempty"`
	Note      string    `json:"note,omitempty"`
	Wait      *Wait     `json:"wait,omitempty"`
}

// Shown is a post of questions, by the answer's id, or of an approval, whose
// look follows what changes: Shape what it shows now, Done that it shows its
// end, Line the line it is read by once it closed.
type Shown struct {
	ID    string `json:"id"`
	TS    string `json:"ts"`
	Shape string `json:"shape,omitempty"`
	Done  bool   `json:"done,omitempty"`
	Line  string `json:"line,omitempty"`
}

func (t Tie) key() string { return t.Team + "/" + t.Channel + "/" + t.Thread }

type tieList struct {
	Threads []Tie `json:"threads"`
}

// Request is a message to the bot of somebody who may not act with it,
// which waits for the approval of a member, and Asked the direct messages
// that put it to the members.
type Request struct {
	ID      string    `json:"id"`
	Team    string    `json:"team"`
	Channel string    `json:"channel"`
	Thread  string    `json:"thread"`
	TS      string    `json:"ts"`
	From    string    `json:"from"`
	Name    string    `json:"name"`
	Bot     bool      `json:"bot,omitempty"`
	Group   bool      `json:"group,omitempty"`
	Text    string    `json:"text"`
	Files   []string  `json:"files,omitempty"`
	At      time.Time `json:"at"`
	Asked   []Asked   `json:"asked,omitempty"`
}

type Asked struct {
	User string `json:"user"`
	DM   string `json:"dm"`
	TS   string `json:"ts"`
}

func (q Request) key() string { return q.Team + "/" + q.Channel + "/" + q.TS }

// requestList holds the requests that wait, and Decided the keys of the last
// ones a member decided, so a message handed again asks no second time.
type requestList struct {
	Waiting []Request `json:"waiting"`
	Decided []string  `json:"decided,omitempty"`
}

func (c *Core) path(name string) string { return filepath.Join(c.dir, name) }

func (c *Core) Owner() Owner {
	var o Owner
	statefile.Load(c.path("owner.json"), &o)
	return o
}

func (c *Core) writeOwner(o Owner) error {
	return statefile.Write(c.path("owner.json"), 0o600, o)
}

// readTies reads threads or untied, the ties the cockpit untied for the
// forwarder to close, apart so a thread moved to another assistant is tied
// again at once. A file it could not read answers an error, so a write never
// replaces ties it did not see.
func (c *Core) readTies(name string) ([]Tie, error) {
	var list tieList
	err := statefile.Read(c.path(name), &list)
	return list.Threads, err
}

func (c *Core) writeTies(name string, list []Tie) error {
	return statefile.Write(c.path(name), 0o600, tieList{Threads: list})
}

func (c *Core) find(key string) (Tie, bool) {
	c.mu.Lock()
	list, err := c.readTies(threads)
	c.mu.Unlock()
	if err != nil {
		c.logf("the threads could not be read: %v", err)
	}
	i := slices.IndexFunc(list, func(t Tie) bool { return t.key() == key })
	if i < 0 {
		return Tie{}, false
	}
	return list[i], true
}

func (c *Core) change(key string, fn func(*Tie)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	list, err := c.readTies(threads)
	if i := slices.IndexFunc(list, func(t Tie) bool { return t.key() == key }); err == nil && i >= 0 {
		fn(&list[i])
		_ = c.writeTies(threads, list)
	}
}

const (
	threads = "threads.json"
	untied  = "untied.json"
)

func (c *Core) readRequests() (requestList, error) {
	var list requestList
	err := statefile.Read(c.path("requests.json"), &list)
	return list, err
}

func (c *Core) writeRequests(list requestList) error {
	return statefile.Write(c.path("requests.json"), 0o600, list)
}

// After says the message ref a comes later than b, every message when b is
// empty. Refs are decimal numbers the platform counts up, with a fraction
// after a dot where it has one.
func After(a, b string) bool {
	if b == "" {
		return true
	}
	as, af, _ := strings.Cut(a, ".")
	bs, bf, _ := strings.Cut(b, ".")
	x, _ := strconv.ParseInt(as, 10, 64)
	y, _ := strconv.ParseInt(bs, 10, 64)
	if x != y {
		return x > y
	}
	width := max(len(af), len(bf))
	return af+strings.Repeat("0", width-len(af)) > bf+strings.Repeat("0", width-len(bf))
}

// Flat is s on one line and whole, a run of control characters one space.
func Flat(s string) string {
	return strings.TrimSpace(strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f }), " "))
}

// OneLine is Flat bounded to limit runes.
func OneLine(s string, limit int) string {
	s = Flat(s)
	if runes := []rune(s); len(runes) > limit {
		s = string(runes[:limit])
	}
	return strings.TrimSpace(s)
}

// Cut keeps the first limit characters of text, the last of them an
// ellipsis where text is longer.
func Cut(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit-1]) + "…"
}

// Recent remembers the last ids it was shown, each with a value.
type Recent struct {
	order []string
	set   map[string]string
	size  int
}

func NewRecent(size int) *Recent { return &Recent{set: map[string]string{}, size: size} }

// Add answers false for an id it holds already.
func (c *Recent) Add(id string) bool {
	if _, ok := c.set[id]; ok {
		return false
	}
	c.Put(id, "")
	return true
}

func (c *Recent) Put(id, value string) {
	if _, ok := c.set[id]; !ok {
		c.order = append(c.order, id)
		if len(c.order) > c.size {
			delete(c.set, c.order[0])
			c.order = c.order[1:]
		}
	}
	c.set[id] = value
}

func (c *Recent) Get(id string) (string, bool) {
	value, ok := c.set[id]
	return value, ok
}
