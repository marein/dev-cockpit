package slack

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/marein/dev-cockpit/internal/statefile"
)

// tokens are the bot's two bearer credentials. They live in a file of their
// own, readable by the cockpit's user alone, and leave it only towards Slack.
type tokens struct {
	Bot string `json:"bot"`
	App string `json:"app"`
}

// member is a Slack user who may act with the bot, by their Slack id, in the
// workspace they were picked in: the owner, or a user the owner invited.
// Names are read from Slack, never stored.
type member struct {
	User string `json:"user"`
	Team string `json:"team"`
}

// owner is the Slack user picked as the bot's owner and the users invited,
// who may do in Slack all the owner may.
type owner struct {
	member
	Invited []member `json:"invited,omitempty"`
}

// in says whether o owns the bot in the workspace team. An owner bound in
// another workspace owns nothing there, a bot that does not know its
// workspace yet keeps the owner it has.
func (o owner) in(team string) bool { return o.User != "" && (team == "" || team == o.Team) }

// may is the one answer to who acts with the bot in the workspace team: the
// owner and the users they invited there, nobody while the bot has no owner
// there.
func (o owner) may(user, team string) (member, bool) {
	if !o.in(team) || user == "" {
		return member{}, false
	}
	if user == o.User {
		return o.member, true
	}
	for _, m := range o.Invited {
		if m.User == user && m.Team == o.Team {
			return m, true
		}
	}
	return member{}, false
}

// members are everybody who acts with the bot in the workspace team.
func (o owner) members(team string) []member {
	if !o.in(team) {
		return nil
	}
	return append([]member{o.member}, slices.DeleteFunc(slices.Clone(o.Invited), func(m member) bool { return m.Team != o.Team })...)
}

// tie is one Slack thread and the assistant that answers in it. Seen is the
// newest Slack message of the thread already handled, so a message Slack
// hands twice starts nothing twice. Sent is the last message of the assistant
// that reached the thread whole, Part how many pieces of the one after it did
// (PartOf), so a restart in between sends nothing twice and loses nothing.
// Skip are the assistant's messages that came from this thread and go back to
// it never. Prompt is the Slack message the working mark belongs on, Working
// the one it stands on. Asks are the questions it posted that still take
// answers, or did and show it, the newest maxAsks, Approvals the approvals
// it posted that have not shown how they closed. With is the member whose
// direct message with the bot the thread stands in, Cut says that member
// lost their rights: the forwarder closes what the thread shows and lets it
// go. Tied is the cockpit's message that tied a thread with a past to the
// assistant: the bot's messages before it are not the assistant's words.
// Note is what an untied thread hears last.
type tie struct {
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
	Skip      []string  `json:"skip,omitempty"`
	Prompt    string    `json:"prompt,omitempty"`
	Working   string    `json:"working,omitempty"`
	Asks      []shown   `json:"asks,omitempty"`
	Approvals []shown   `json:"approvals,omitempty"`
	With      string    `json:"with,omitempty"`
	Cut       bool      `json:"cut,omitempty"`
	Tied      string    `json:"tied,omitempty"`
	Note      string    `json:"note,omitempty"`
}

// shown is a message of the bot that shows something which changes after it
// was posted: the questions of an answer by the answer's id, an approval by
// its id. TS is the message, Shape what it shows now, Done that it shows its
// end and changes no more, Line the line it is read by once it closed.
type shown struct {
	ID    string `json:"id"`
	TS    string `json:"ts"`
	Shape string `json:"shape,omitempty"`
	Done  bool   `json:"done,omitempty"`
	Line  string `json:"line,omitempty"`
}

func (t tie) key() string { return t.Team + "/" + t.Channel + "/" + t.Thread }

type tieList struct {
	Threads []tie `json:"threads"`
}

func (s *Service) path(name string) string { return filepath.Join(s.dir, name) }

func (s *Service) readTokens() tokens {
	var t tokens
	statefile.Load(s.path("tokens.json"), &t)
	return t
}

func (s *Service) writeTokens(t tokens) error {
	return statefile.Write(s.path("tokens.json"), 0o600, t)
}

func (s *Service) readOwner() owner {
	var o owner
	statefile.Load(s.path("owner.json"), &o)
	return o
}

func (s *Service) writeOwner(o owner) error {
	return statefile.Write(s.path("owner.json"), 0o600, o)
}

// readTies is the list a read, modify and write starts from. A file that is
// there but could not be read answers an error, so a write never replaces
// ties it did not see.
func (s *Service) readTies() ([]tie, error) {
	var list tieList
	if err := statefile.Read(s.path("threads.json"), &list); err != nil {
		return nil, err
	}
	return list.Threads, nil
}

func (s *Service) writeTies(list []tie) error {
	return statefile.Write(s.path("threads.json"), 0o600, tieList{Threads: list})
}

// readUntied are the ties the cockpit untied, which the forwarder closes and
// lets go. They stand apart from the threads, so a thread moved to another
// assistant is tied again at once.
func (s *Service) readUntied() ([]tie, error) {
	var list tieList
	if err := statefile.Read(s.path("untied.json"), &list); err != nil {
		return nil, err
	}
	return list.Threads, nil
}

func (s *Service) writeUntied(list []tie) error {
	return statefile.Write(s.path("untied.json"), 0o600, tieList{Threads: list})
}

// changeTie applies fn to the tie under key and writes the list, false when
// the tie is gone or the file could not be read.
func (s *Service) changeTie(key string, fn func(*tie)) bool {
	list, err := s.readTies()
	if err != nil {
		return false
	}
	i := slices.IndexFunc(list, func(t tie) bool { return t.key() == key })
	if i < 0 {
		return false
	}
	fn(&list[i])
	return s.writeTies(list) == nil
}

// request is a message of somebody who may not act with the bot that
// mentions it, or a direct message of theirs to it, which waits for the
// approval of a member: where it was written, Group for a group DM, by whom,
// its text and the names of its files as Slack's text was, and the direct
// messages that put it to the members, once they are posted.
type request struct {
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
	Asked   []asked   `json:"asked,omitempty"`
}

// asked is the direct message that put a request to one member.
type asked struct {
	User string `json:"user"`
	DM   string `json:"dm"`
	TS   string `json:"ts"`
}

func (q request) key() string { return q.Team + "/" + q.Channel + "/" + q.TS }

// requestList holds the requests that wait, and Decided the keys of the last
// ones a member decided, so a message Slack hands again asks no second time.
type requestList struct {
	Waiting []request `json:"waiting"`
	Decided []string  `json:"decided,omitempty"`
}

func (s *Service) readRequests() (requestList, error) {
	var list requestList
	err := statefile.Read(s.path("requests.json"), &list)
	return list, err
}

func (s *Service) writeRequests(list requestList) error {
	return statefile.Write(s.path("requests.json"), 0o600, list)
}

func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
