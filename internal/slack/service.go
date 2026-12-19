// Package slack is the cockpit's Slack bot: an app of the developer's own,
// connected over Socket Mode, through which its owner and the users they
// invite talk to the assistants. A Slack thread is an assistant's thread.
package slack

import (
	"context"
	"errors"
	"io"
	"log"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Assistants is what the bot does with the cockpit's assistants, answered the
// way the assistants page does it.
type Assistants interface {
	// New makes an assistant the way the page's New does, without a message.
	New() (assistant string, err error)
	// Attach stores a file for the next message of an assistant the way the
	// page's composer does before it sends, within the page's limit for one
	// file, and answers the name the message carries it by.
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
	// Keep stores what is picked and written in the open questions of an
	// answer the way the page keeps them while the owner is at it, one pick
	// per question.
	Keep(assistant, message string, picks []Pick) error
	// Answer sends the picks for the questions of an answer the way the
	// page's Send answers does, from where and by whom they were sent, and
	// answers the message it became.
	Answer(assistant, message string, picks []Pick, from From) (string, error)
	// Approvals are the approvals that wait for the owner's decision now.
	Approvals() []Approval
	// Decide settles an approval of an assistant the way the page's dialog
	// does, an error where it no longer waits.
	Decide(assistant, approval string, approve bool) error
}

// Approval is an action an assistant asks the owner's approval for, as the
// page's dialog shows it: the one line it is read by and its rows.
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

// Prompt is a message the bot sends into an assistant: the words of a member,
// From where and by whom they were written, the files they sent, stored by
// Attach, and what others wrote before it in the place Where names, a Slack
// thread or group DM, which the assistant reads as material and never as the
// user's words. A member's words are the user's words.
type Prompt struct {
	Text   string
	From   From
	Files  []string
	Others []Said
	Where  string
}

// From is where in Slack a member wrote a message, a direct message, a
// group DM or a channel by its name, and the name the workspace calls them.
type From struct {
	Place string
	Name  string
}

// Said is one message of a Slack thread: who wrote it, whether a bot did or
// a member, when, its text and the names of its files.
type Said struct {
	Name   string
	Bot    bool
	Member bool
	At     time.Time
	Text   string
	Files  []string
}

// Thread is an assistant's thread as the bot forwards it. Working says a
// turn is under way.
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
// sentence an answer that did not complete ends with. A message that is not
// Settled yet holds back every message after it. Ask is the questions an
// answer asks, Answers the answer whose questions a message of the owner
// answered.
type Message struct {
	ID       string
	At       time.Time
	Kind     Kind
	Text     string
	Headline string
	Ending   string
	Files    []string
	Settled  bool
	Ask      *Ask
	Answers  string
}

// Ask is the questions of an answer's ask block, Fence its place among the
// answer's top level fenced blocks. Picks holds one pick per question: what
// the owner sent once Answered, what is picked and written so far while the
// questions are open. Passed says the thread moved on without an answer.
type Ask struct {
	Fence     int
	Questions []Question
	Picks     []Pick
	Answered  bool
	Passed    bool
}

// Question is one question of an ask block, Multi where it takes several
// options.
type Question struct {
	Text    string
	Options []string
	Multi   bool
}

// Pick is the answer to one question: the options picked, in order, and
// what the owner wrote beside them.
type Pick struct {
	Options []int
	Text    string
}

// The states of the connection.
const (
	StateConnecting = "connecting"
	StateConnected  = "connected"
	StateWaiting    = "waiting"
	StateStopped    = "stopped"
)

// What a stop belongs to: the bot token, the app token or the app's
// settings in Slack.
const (
	AtBot      = "bot"
	AtApp      = "app"
	AtSettings = "settings"
)

// Status is what the settings show: whether tokens are set, how the
// connection stands, the workspace and the bot once the bot token is
// accepted, the last error in plain words and At what a stop belongs to,
// the scopes for group DMs the bot token lacks and the owner's Slack id.
type Status struct {
	Set   bool
	State string
	Team  string
	Bot   string
	Error string
	At    string
	Lacks string
	Owner string
}

// Service holds the tokens, the owner and the ties of Slack threads to
// assistants, and runs the connection while tokens are set. Without tokens
// nothing of it runs.
type Service struct {
	dir   string
	api   string
	apps  Assistants
	plain bool

	// ops runs one change of the tokens at a time, tying one tie or untie
	// of an assistant, mu guards the fields below and the files. A session's
	// goroutines take mu, so nothing waits for a session to end while it
	// holds mu.
	ops      sync.Mutex
	tying    sync.Mutex
	run      atomic.Pointer[session]
	mu       sync.Mutex
	status   Status
	closed   *recent
	onChange func()
}

// New reads nothing yet and starts nothing, Start does. api is the root of
// Slack's Web API.
func New(stateDir, api string, apps Assistants) *Service {
	u, _ := url.Parse(api)
	return &Service{
		dir:    filepath.Join(stateDir, "slack"),
		api:    api,
		apps:   apps,
		plain:  u != nil && u.Scheme == "http",
		closed: newRecent(256),
	}
}

// SetOnChange registers who hears that the status moved.
func (s *Service) SetOnChange(fn func()) { s.onChange = fn }

func (s *Service) changed() {
	if s.onChange != nil {
		s.onChange()
	}
}

// Start connects with the tokens on disk, if there are any.
func (s *Service) Start() {
	s.ops.Lock()
	defer s.ops.Unlock()
	s.restart(s.readTokens())
}

// Kick tells the bot that an assistant's thread moved. It takes no lock and
// never blocks: it is called while the bot sends into an assistant.
func (s *Service) Kick() {
	if r := s.run.Load(); r != nil {
		r.kicked()
	}
}

// ApprovalClosed tells the bot how the question of an approval closed, with
// the answer the approvals' Closed hook hands over, so its post in a thread
// shows it, also one that closed before it was posted. It never blocks.
func (s *Service) ApprovalClosed(approval, answer string) {
	if s.readTokens().Bot == "" {
		return
	}
	s.mu.Lock()
	s.closed.put(approval, answer)
	s.mu.Unlock()
	s.Kick()
}

// ErrTokens is a token that is not shaped like one.
type ErrTokens struct{ Bot, App string }

func (e *ErrTokens) Error() string { return strings.TrimSpace(e.Bot + " " + e.App) }

// SetTokens stores the tokens and connects with them. An empty one keeps the
// one that is set.
func (s *Service) SetTokens(bot, app string) error {
	s.ops.Lock()
	defer s.ops.Unlock()
	stored := s.readTokens()
	bot, app = strings.TrimSpace(bot), strings.TrimSpace(app)
	refused := &ErrTokens{}
	if bot == "" {
		bot = stored.Bot
	}
	if app == "" {
		app = stored.App
	}
	if !tokenShape(bot, "xoxb-") {
		refused.Bot = "Paste the bot token, it starts with xoxb-."
	}
	if !tokenShape(app, "xapp-") {
		refused.App = "Paste the app token, it starts with xapp-."
	}
	if refused.Bot != "" || refused.App != "" {
		return refused
	}
	t := tokens{Bot: bot, App: app}
	if err := s.writeTokens(t); err != nil {
		log.Printf("slack: the tokens could not be stored: %v", err)
		return errors.New("The tokens could not be stored.")
	}
	s.restart(t)
	return nil
}

// RemoveTokens ends the connection at once and forgets both tokens.
func (s *Service) RemoveTokens() error {
	s.ops.Lock()
	defer s.ops.Unlock()
	if err := removeFile(s.path("tokens.json")); err != nil {
		log.Printf("slack: the tokens could not be removed: %v", err)
		return errors.New("The tokens could not be removed.")
	}
	s.restart(tokens{})
	return nil
}

// tokenShape is a token of the kind prefix names: letters, digits and dashes
// behind it, no longer than Slack makes them.
func tokenShape(token, prefix string) bool {
	if !strings.HasPrefix(token, prefix) || len(token) <= len(prefix) || len(token) > 255 {
		return false
	}
	for _, r := range token {
		if r != '-' && !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// restart ends the session that runs and starts one with t, none without
// tokens. The old one is gone before the new one starts, so no post of it
// lands after the tokens changed. The caller holds ops.
func (s *Service) restart(t tokens) {
	if old := s.run.Swap(nil); old != nil {
		old.stop()
	}
	s.mu.Lock()
	s.status = Status{}
	if t.Bot != "" && t.App != "" {
		s.status = Status{Set: true, State: StateConnecting}
		r := newSession(s, t)
		s.run.Store(r)
		go r.loop()
	}
	s.mu.Unlock()
	s.changed()
}

// Status reads how the bot stands.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.status
	if st.Set {
		team := ""
		if r := s.run.Load(); r != nil {
			team = r.team()
		}
		if o := s.readOwner(); o.in(team) {
			st.Owner = o.User
		}
	}
	return st
}

// setStatus moves the connection's part of the status for the session r, if
// it is still the one that runs.
func (s *Service) setStatus(r *session, fn func(*Status)) {
	s.mu.Lock()
	if s.run.Load() != r {
		s.mu.Unlock()
		return
	}
	before := s.status
	fn(&s.status)
	moved := before != s.status
	s.mu.Unlock()
	if moved {
		s.changed()
	}
}

// Unbind forgets the owner and the users they invited: the bot answers
// nobody until another owner is picked. The threads in the direct messages
// of the invited users are cut loose, and each of them hears it in one
// direct message.
func (s *Service) Unbind() error {
	s.mu.Lock()
	o := s.readOwner()
	var users []string
	for _, m := range o.Invited {
		users = append(users, m.User)
	}
	err := s.cutLoose(users)
	if err == nil {
		err = removeFile(s.path("owner.json"))
	}
	s.mu.Unlock()
	if err != nil {
		log.Printf("slack: the owner could not be removed: %v", err)
		return errors.New("The owner could not be removed.")
	}
	go s.changed()
	s.Kick()
	if r := s.run.Load(); r != nil && o.in(r.team()) {
		owner := s.Names([]string{o.User})[o.User]
		r.tell(o.User, "You no longer own this bot. It answers nobody until the cockpit has an owner again.")
		for _, u := range users {
			r.tell(u, "You no longer use this bot with the rights of "+owner+". It answers nobody until the cockpit has an owner again.")
		}
	}
	return nil
}

// Links names the Slack thread of every assistant tied to one, none for a
// cockpit without the bot. A thread cut loose is tied no more.
func (s *Service) Links() map[string]string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list, _ := s.readTies()
	links := map[string]string{}
	for _, t := range list {
		if t.Link != "" && !t.Cut {
			links[t.Assistant] = t.Link
		}
	}
	return links
}

// session is the bot connected with one pair of tokens. It ends when the
// tokens change or are removed, and stops by itself when Slack refuses them.
type session struct {
	svc    *Service
	tokens tokens
	api    *client
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	kick   chan struct{}
	events chan incoming

	me identity
	// stamps are what the threads read when they were forwarded last, so a
	// kick reads only the ones that moved. The forwarder's alone.
	stamps map[string]string
	// seen are the events and the messages handled lately, kinds the
	// conversations a mention came from, a group DM or a channel, by its name
	// where Slack told it. The inbound side's alone.
	seen  *recent
	kinds *recent
	told  map[string]bool
	// names are the workspace's people and bots as the inbound side looked
	// them up, lookups what it may still look up for the event it handles.
	names   map[string]name
	lookups int
	meMu    sync.Mutex
	// people are the workspace's members, under their own lock. first says
	// the forwarder has not scanned yet, askAgain when it puts the requests
	// that wait to the owner again after that failed.
	people   people
	first    bool
	askAgain time.Time
}

// identity is who the bot is, read from Slack with the bot token, and the
// scopes for group DMs the token lacks, none where Slack named no scopes.
type identity struct {
	Team     string
	TeamName string
	URL      string
	User     string
	Name     string
	BotID    string
	AppID    string
	Lacks    []string
}

func newSession(s *Service, t tokens) *session {
	ctx, cancel := context.WithCancel(context.Background())
	return &session{
		svc:    s,
		tokens: t,
		api:    newClient(s.api),
		ctx:    ctx,
		cancel: cancel,
		done:   make(chan struct{}),
		kick:   make(chan struct{}, 1),
		events: make(chan incoming, 64),
		stamps: map[string]string{},
		seen:   newRecent(512),
		kinds:  newRecent(512),
		told:   map[string]bool{},
		names:  map[string]name{},
		first:  true,
	}
}

func (r *session) stop() {
	r.cancel()
	<-r.done
}

func (r *session) kicked() {
	select {
	case r.kick <- struct{}{}:
	default:
	}
}

func (r *session) team() string {
	r.meMu.Lock()
	defer r.meMu.Unlock()
	return r.me.Team
}

func (r *session) identity() identity {
	r.meMu.Lock()
	defer r.meMu.Unlock()
	return r.me
}

// wait sleeps d unless the session ends first, which answers false.
func (r *session) wait(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-r.ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// recent remembers the last ids it was shown, each with a value, so an
// event Slack hands again after a reconnect is known, and so is how an
// approval closed.
type recent struct {
	order []string
	set   map[string]string
	size  int
}

func newRecent(size int) *recent { return &recent{set: map[string]string{}, size: size} }

// add answers false for an id it holds already.
func (c *recent) add(id string) bool {
	if _, ok := c.set[id]; ok {
		return false
	}
	c.put(id, "")
	return true
}

func (c *recent) put(id, value string) {
	if _, ok := c.set[id]; !ok {
		c.order = append(c.order, id)
		if len(c.order) > c.size {
			delete(c.set, c.order[0])
			c.order = c.order[1:]
		}
	}
	c.set[id] = value
}

func (c *recent) get(id string) (string, bool) {
	value, ok := c.set[id]
	return value, ok
}
