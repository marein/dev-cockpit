// Package telegram is the cockpit's Telegram bot: a bot of the developer's
// own, made at BotFather, whose updates the cockpit long polls, through
// which its owner talks to the assistants. A topic of the owner's direct
// message with the bot is an assistant's thread.
package telegram

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"log"
	"net/url"
	"path/filepath"
	"regexp"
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

// What a stop belongs to: the token, or the bot's settings in Telegram.
const (
	AtToken = "token"
	AtBot   = "bot"
)

// linkLife is how long a binding link opens the bot to its first owner.
const linkLife = 10 * time.Minute

// Status is what the settings show. At is what a stop belongs to, NoTopics
// says Telegram reports the bot's topic mode off.
type Status struct {
	Set       bool
	State     string
	Bot       string
	Error     string
	At        string
	NoTopics  bool
	Owner     string
	Link      string
	LinkUntil time.Time
}

// Person is the owner as Telegram names them now, by their user id.
type Person struct {
	User   string
	Name   string
	Handle string
}

// Service holds the token and runs the bot while one is set. Without a
// token nothing of it runs.
type Service struct {
	dir  string
	api  string
	apps chatbot.Assistants
	core *chatbot.Core

	// ops runs one change of the token at a time and tying one tie or untie
	// of an assistant. mu guards the status and the binding code, which lives
	// in memory alone.
	ops      sync.Mutex
	tying    sync.Mutex
	run      atomic.Pointer[session]
	mu       sync.Mutex
	status   Status
	code     string
	until    time.Time
	expiry   *time.Timer
	faces    map[string]face
	onChange func()
}

type face struct {
	who   Person
	until time.Time
}

// New reads nothing yet and starts nothing, Start does. api is the root of
// the Bot API.
func New(stateDir, api string, apps chatbot.Assistants) *Service {
	dir := filepath.Join(stateDir, "telegram")
	return &Service{dir: dir, api: api, apps: apps, core: chatbot.New("Telegram", "topic", dir, apps), faces: map[string]face{}}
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

// Start polls with the token on disk, if there is one.
func (s *Service) Start() {
	s.ops.Lock()
	defer s.ops.Unlock()
	s.restart(s.readToken())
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

// ApprovalClosed tells the bot how an approval closed, also before it
// polls, so one a restart took shows it expired. It never blocks.
func (s *Service) ApprovalClosed(approval, answer string) {
	if s.readToken() == "" {
		return
	}
	s.core.Closed(approval, answer)
	s.Kick()
}

// tokenShape is a token the way BotFather hands it out: the bot's id, a
// colon and the secret.
var tokenShape = regexp.MustCompile(`^[0-9]{1,20}:[A-Za-z0-9_-]{20,100}$`)

// ErrToken is a token that is not shaped like one.
var ErrToken = errors.New("Paste the token BotFather sent, like 123456789:AAH…")

// SetToken stores the token and polls with it. An empty one keeps the one
// that is set.
func (s *Service) SetToken(token string) error {
	s.ops.Lock()
	defer s.ops.Unlock()
	if token = strings.TrimSpace(token); token == "" {
		token = s.readToken()
	}
	if !tokenShape.MatchString(token) {
		return ErrToken
	}
	if err := statefile.Write(s.path("token.json"), 0o600, stored{Token: token}); err != nil {
		log.Printf("telegram: the token could not be stored: %v", err)
		return errors.New("The token could not be stored.")
	}
	s.restart(token)
	return nil
}

// RemoveToken stops polling at once and forgets the token.
func (s *Service) RemoveToken() error {
	s.ops.Lock()
	defer s.ops.Unlock()
	if err := statefile.Remove(s.path("token.json")); err != nil {
		log.Printf("telegram: the token could not be removed: %v", err)
		return errors.New("The token could not be removed.")
	}
	s.restart("")
	return nil
}

// restart ends the session that runs and starts one with token, none
// without. The old one is gone before the new one starts, so nothing of it
// lands after the token changed. The caller holds ops.
func (s *Service) restart(token string) {
	if old := s.run.Swap(nil); old != nil {
		old.stop()
	}
	s.mu.Lock()
	s.status = Status{}
	s.dropCode()
	if token != "" {
		s.status = Status{Set: true, State: StateConnecting}
		r := newSession(s, token)
		s.run.Store(r)
		go r.loop()
	}
	s.mu.Unlock()
	s.changed()
}

func (s *Service) Status() Status {
	s.mu.Lock()
	st := s.status
	if s.code != "" && time.Now().Before(s.until) && st.Bot != "" {
		st.Link, st.LinkUntil = "https://t.me/"+st.Bot+"?start="+s.code, s.until
	}
	s.mu.Unlock()
	if st.Set {
		if o := s.core.Owner(); o.In(s.team()) {
			st.Owner = o.User
		}
	}
	return st
}

// team is the bot of the session that runs, empty while none does.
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

// MakeLink makes the code of a binding link, good for linkLife and spent by
// the first Start that brings it. It lives in memory alone.
func (s *Service) MakeLink() error {
	st := s.Status()
	switch {
	case !st.Set || st.State != StateConnected || st.Bot == "":
		return errors.New("Connect the bot first.")
	case st.Owner != "":
		return errors.New("The bot has an owner. Unbind first.")
	}
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return errors.New("No link could be made.")
	}
	s.mu.Lock()
	s.dropCode()
	s.code, s.until = base64.RawURLEncoding.EncodeToString(raw), time.Now().Add(linkLife)
	s.expiry = time.AfterFunc(linkLife, s.changed)
	s.mu.Unlock()
	go s.changed()
	return nil
}

// dropCode forgets the binding code. The caller holds mu.
func (s *Service) dropCode() {
	if s.expiry != nil {
		s.expiry.Stop()
	}
	s.code, s.until, s.expiry = "", time.Time{}, nil
}

// spend answers whether code is the binding code that waits, and spends it.
func (s *Service) spend(code string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.code == "" || time.Now().After(s.until) || subtle.ConstantTimeCompare([]byte(code), []byte(s.code)) != 1 {
		return false
	}
	s.dropCode()
	return true
}

// Unbind forgets the owner, who hears it.
func (s *Service) Unbind() error {
	o, err := s.core.Unbind()
	if err != nil {
		return err
	}
	go s.changed()
	s.Kick()
	if o.User == "" {
		return nil
	}
	if r := s.run.Load(); r != nil && o.In(r.Team()) {
		r.tell(o.User, "You no longer own this bot. It answers nobody until the cockpit has an owner again.")
	}
	log.Printf("telegram: the owner %s is unbound", o.User)
	return nil
}

// Owner is the owner as Telegram names them, read at most every half minute.
func (s *Service) Owner(user string) Person {
	s.mu.Lock()
	f, ok := s.faces[user]
	s.mu.Unlock()
	if ok && time.Now().Before(f.until) {
		return f.who
	}
	who := Person{User: user, Name: user}
	if r := s.run.Load(); r != nil {
		who = r.person(user)
	}
	s.mu.Lock()
	clear(s.faces)
	s.faces[user] = face{who: who, until: time.Now().Add(30 * time.Second)}
	s.mu.Unlock()
	return who
}

// Links names the topic of every assistant tied to one, none for a cockpit
// without the bot.
func (s *Service) Links() map[string]string {
	if s == nil {
		return nil
	}
	return s.core.Links()
}

// stored is the bot's token, a bearer credential, in a file of its own that
// only the cockpit's user reads. It leaves it only towards Telegram.
type stored struct {
	Token string `json:"token"`
}

func (s *Service) path(name string) string { return filepath.Join(s.dir, name) }

func (s *Service) readToken() string {
	var t stored
	statefile.Load(s.path("token.json"), &t)
	return t.Token
}

// topicLink is the address that opens a topic of the direct message with
// the bot, for the user of that direct message alone.
func topicLink(bot, thread string) string {
	if bot == "" || thread == "" {
		return ""
	}
	return "https://t.me/" + url.PathEscape(bot) + "/" + thread
}
