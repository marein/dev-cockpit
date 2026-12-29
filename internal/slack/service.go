// Package slack is the cockpit's Slack bot: an app of the developer's own,
// connected over Socket Mode, through which its owner and the users they
// invite talk to the assistants. A Slack thread is an assistant's thread.
package slack

import (
	"context"
	"errors"
	"log"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/statefile"
)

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

// Status is what the settings show. At is what a stop belongs to, Lacks the
// scopes for group DMs the bot token lacks.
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

// Service holds the tokens and runs the connection while tokens are set.
// Without tokens nothing of it runs.
type Service struct {
	dir   string
	api   string
	apps  chatbot.Assistants
	core  *chatbot.Core
	plain bool

	// ops runs one change of the tokens at a time and tying one tie or untie
	// of an assistant. mu guards the status.
	ops      sync.Mutex
	tying    sync.Mutex
	run      atomic.Pointer[session]
	mu       sync.Mutex
	status   Status
	onChange func()
}

// New reads nothing yet and starts nothing, Start does. api is the root of
// Slack's Web API.
func New(stateDir, api string, apps chatbot.Assistants) *Service {
	u, _ := url.Parse(api)
	dir := filepath.Join(stateDir, "slack")
	return &Service{dir: dir, api: api, apps: apps, core: chatbot.New("Slack", "thread", dir, apps), plain: u != nil && u.Scheme == "http"}
}

func (s *Service) SetOnChange(fn func()) { s.onChange = fn }

// Coder is the coder new assistants of the bot run on, empty to ask.
func (s *Service) Coder() string { return s.core.Coder() }

// SetCoder fixes the coder of new assistants, empty asks every time.
func (s *Service) SetCoder(coder string) error {
	if err := s.core.SetCoder(coder); err != nil {
		return err
	}
	s.changed()
	return nil
}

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

// Settle is the bot's before the process ends, see chatbot.Bot.
func (s *Service) Settle() (release func()) {
	if r := s.run.Load(); r != nil {
		return r.bot.Settle()
	}
	return func() {}
}

// Kick tells the bot that an assistant's thread moved. It never blocks.
func (s *Service) Kick() {
	if r := s.run.Load(); r != nil {
		r.bot.Kick()
	}
}

// ApprovalClosed tells the bot how an approval closed, with the answer the
// approvals' Closed hook hands over. It never blocks.
func (s *Service) ApprovalClosed(approval, answer string) {
	if s.readTokens().Bot == "" {
		return
	}
	s.core.Closed(approval, answer)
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
	if err := statefile.Remove(s.path("tokens.json")); err != nil {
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

func (s *Service) Status() Status {
	s.mu.Lock()
	st := s.status
	s.mu.Unlock()
	if st.Set {
		if o := s.core.Owner(); o.In(s.team()) {
			st.Owner = o.User
		}
	}
	return st
}

// team is the workspace of the session that runs, empty while none does.
func (s *Service) team() string {
	if r := s.run.Load(); r != nil {
		return r.Team()
	}
	return ""
}

// setStatus moves the status for the session r while it is the one that runs.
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

// Unbind forgets the owner and the users they invited, each hears it.
func (s *Service) Unbind() error {
	o, err := s.core.Unbind()
	if err != nil {
		return err
	}
	go s.changed()
	s.Kick()
	if r := s.run.Load(); r != nil && o.In(r.Team()) {
		owner := s.nameOf(o.User)
		r.tell(o.User, "You no longer own this bot. It answers nobody until the cockpit has an owner again.")
		for _, m := range o.Invited {
			r.tell(m.User, "You no longer use this bot with the rights of "+owner+". It answers nobody until the cockpit has an owner again.")
		}
	}
	return nil
}

// Links names the Slack thread of every assistant tied to one, none for a
// cockpit without the bot.
func (s *Service) Links() map[string]string {
	if s == nil {
		return nil
	}
	return s.core.Links()
}

// session is the bot connected with one pair of tokens, the core's platform.
// It ends when the tokens change or are removed, and stops by itself when
// Slack refuses them.
type session struct {
	svc    *Service
	tokens tokens
	api    *client
	bot    *chatbot.Bot
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	events chan incoming

	me identity
	// seen are the events and messages handled lately, kinds what a mention's
	// conversation is. The inbound side's alone.
	seen  *chatbot.Recent
	kinds *chatbot.Recent
	// names cache the inbound side's lookups, lookups bounds them per event.
	names   map[string]name
	lookups int
	meMu    sync.Mutex
	// people are the workspace's members, under their own lock.
	people people
}

// identity is who the bot is, and the scopes for group DMs the token lacks.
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
	r := &session{
		svc:    s,
		tokens: t,
		api:    newClient(s.api),
		ctx:    ctx,
		cancel: cancel,
		done:   make(chan struct{}),
		events: make(chan incoming, 64),
		seen:   chatbot.NewRecent(512),
		kinds:  chatbot.NewRecent(512),
		names:  map[string]name{},
	}
	r.bot = s.core.Bot(ctx, r)
	return r
}

func (r *session) stop() {
	release := r.bot.Settle()
	r.cancel()
	release()
	<-r.done
}

func (r *session) Team() string { return r.identity().Team }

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

// tokens are the bot's two bearer credentials, in a file of their own that
// only the cockpit's user reads. They leave it only towards Slack.
type tokens struct {
	Bot string `json:"bot"`
	App string `json:"app"`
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
