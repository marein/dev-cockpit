package browserextension

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/statefile"
)

// A browser holds its connection by polling, the next poll follows an answer
// at once, so one whose poll stands or ended moments ago is connected.
// Nothing is stored: a restart drops every connection and the browsers poll
// again.
type Control struct {
	mu    sync.Mutex
	links map[string]*link
	now   func() time.Time
}

// Below the half minute after which Chrome ends a service worker waiting for
// a fetch.
const PollWait = 25 * time.Second

// Long enough for an answer and the next poll, and for a background the
// browser ended to come back on its alarm.
const staleAfter = 75 * time.Second

// Commands to one browser wait in the order they came, the extension runs
// one at a time.
const maxQueued = 8

var (
	ErrNotConnected = errors.New("No browser has Control on. Ask the user to switch it on in the extension's panel.")
	ErrOff          = errors.New("The browser switched Control off before it answered.")
	ErrNoAnswer     = errors.New("The browser did not answer in time.")
	errBusy         = fmt.Errorf("The browser has %d commands waiting. Try again once they ran.", maxQueued)
)

type Tab struct {
	ID    int    `json:"id"`
	URL   string `json:"url"`
	Owner string `json:"owner,omitempty"`
}

// An element is named by its number in the tab's last read or by a selector,
// never both. Text is what a type puts in, it is never logged, or what a wait
// looks for. Wait is how long a wait looks, in milliseconds.
type Command struct {
	ID       string `json:"id"`
	Op       string `json:"op"`
	URL      string `json:"url,omitempty"`
	Owner    string `json:"owner,omitempty"`
	Tab      int    `json:"tab,omitempty"`
	Entry    int    `json:"entry,omitempty"`
	Selector string `json:"selector,omitempty"`
	Text     string `json:"text,omitempty"`
	Clear    bool   `json:"clear,omitempty"`
	Keys     []Key  `json:"keys,omitempty"`
	Gone     bool   `json:"gone,omitempty"`
	Wait     int    `json:"wait,omitempty"`
	Up       bool   `json:"up,omitempty"`
}

const (
	OpOpen       = "open"
	OpRead       = "read"
	OpClick      = "click"
	OpType       = "type"
	OpPress      = "press"
	OpScreenshot = "screenshot"
	OpTabs       = "tabs"
	OpClose      = "close"
	OpWait       = "wait"
	OpConsole    = "console"
	OpScroll     = "scroll"
)

// A tab of the asking assistant as the browser shows it. A tab on a page of
// the cockpit, or of a server that did not tell, comes without its title.
type ShownTab struct {
	ID      int    `json:"id"`
	URL     string `json:"url"`
	Title   string `json:"title,omitempty"`
	Owner   string `json:"owner,omitempty"`
	Cockpit bool   `json:"cockpit,omitempty"`
	Loading bool   `json:"loading,omitempty"`
}

// Where a scroll left the page or the element that scrolls, in CSS pixels.
type Scroll struct {
	Top    int `json:"top"`
	Height int `json:"height"`
	View   int `json:"view"`
	Moved  int `json:"moved"`
}

// An entry of a tab's console as the panel lists it, or with Mark the page
// going to another address. Time is in Unix milliseconds.
type ConsoleEntry struct {
	Mark    bool   `json:"mark,omitempty"`
	Level   string `json:"level,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Message string `json:"message,omitempty"`
	Stack   string `json:"stack,omitempty"`
	Method  string `json:"method,omitempty"`
	URL     string `json:"url,omitempty"`
	Status  int    `json:"status,omitempty"`
	Time    int64  `json:"time,omitempty"`
}

// An element of a page as the extension names it: its kind (link, button,
// field, a role or a tag) and what it shows. A password field reports
// whether it holds a value, never the value.
type PageEntry struct {
	Kind     string `json:"kind"`
	Name     string `json:"name,omitempty"`
	Href     string `json:"href,omitempty"`
	Value    string `json:"value,omitempty"`
	Checked  bool   `json:"checked,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
	Filled   *bool  `json:"filled,omitempty"`
}

type Result struct {
	Error   string      `json:"error,omitempty"`
	Tab     int         `json:"tab,omitempty"`
	URL     string      `json:"url,omitempty"`
	Title   string      `json:"title,omitempty"`
	Text    string      `json:"text,omitempty"`
	Entries []PageEntry `json:"entries,omitempty"`
	Cut     bool        `json:"cut,omitempty"`
	// What a click, a type or a key reached, and where the tab stands after.
	Element *PageEntry `json:"element,omitempty"`
	Covered *PageEntry `json:"covered,omitempty"`
	Typed   int        `json:"typed,omitempty"`
	Focus   *PageEntry `json:"focus,omitempty"`
	Loading bool       `json:"loading,omitempty"`
	Quiet   bool       `json:"quiet,omitempty"`
	Gone    bool       `json:"gone,omitempty"`
	// Whether a wait saw what it looked for, and after how long.
	Met    bool       `json:"met,omitempty"`
	Waited int        `json:"waited,omitempty"`
	Tabs   []ShownTab `json:"tabs,omitempty"`
	Scroll *Scroll    `json:"scroll,omitempty"`
	// The newest entries of a console, and how many came before them.
	Console []ConsoleEntry `json:"console,omitempty"`
	Earlier int            `json:"earlier,omitempty"`
	Picture []byte         `json:"-"`
}

type Browser struct {
	TokenID string
	Name    string
	Tabs    []Tab
}

type call struct {
	cmd    Command
	answer chan Result
}

type link struct {
	token   Token
	on      time.Time
	seen    time.Time
	polls   int
	tabs    []Tab
	queue   []*call
	pending map[string]*call
	wake    chan struct{}
	done    chan struct{}
}

func NewControl() *Control {
	return &Control{links: map[string]*link{}, now: time.Now}
}

// Callers hold c.mu.
func (c *Control) live(l *link) bool {
	now := c.now()
	if l.token.Expired(now) {
		return false
	}
	return l.polls > 0 || len(l.pending) > 0 || now.Sub(l.seen) < staleAfter
}

// Callers hold c.mu.
func (c *Control) attach(t Token, on time.Time, tabs []Tab) *link {
	l := c.links[t.ID]
	if l == nil || !c.live(l) {
		if l != nil {
			c.dropLocked(t.ID)
		}
		l = &link{pending: map[string]*call{}, wake: make(chan struct{}, 1), done: make(chan struct{})}
		c.links[t.ID] = l
	}
	now := c.now()
	if on.IsZero() || on.After(now) {
		on = now
	}
	l.token, l.on, l.seen, l.tabs = t, on, now, tabs
	return l
}

// on is when the user switched Control on in that browser: the browser
// switched on last acts. A command goes out only to a poll whose caller still
// waits, else it stays first in line for the next.
func (c *Control) Poll(ctx context.Context, t Token, on time.Time, tabs []Tab) (Command, bool, error) {
	c.mu.Lock()
	l := c.attach(t, on, tabs)
	l.polls++
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		l.polls--
		l.seen = c.now()
		c.mu.Unlock()
	}()
	wait := min(PollWait, t.ExpiresAt.Sub(c.now()))
	if wait <= 0 {
		return Command{}, false, ErrExpired
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		c.mu.Lock()
		select {
		case <-l.done:
			c.mu.Unlock()
			return Command{}, false, ErrOff
		default:
		}
		if len(l.queue) > 0 && ctx.Err() == nil {
			next := l.queue[0]
			l.queue = l.queue[1:]
			l.pending[next.cmd.ID] = next
			c.mu.Unlock()
			return next.cmd, true, nil
		}
		c.mu.Unlock()
		select {
		case <-l.wake:
		case <-l.done:
		case <-timer.C:
			return Command{}, false, nil
		case <-ctx.Done():
			return Command{}, false, nil
		}
	}
}

func (c *Control) SetTabs(tokenID string, tabs []Tab) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if l := c.links[tokenID]; l != nil && c.live(l) {
		l.tabs = tabs
	}
}

func (c *Control) Off(tokenID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dropLocked(tokenID)
}

// Callers hold c.mu.
func (c *Control) dropLocked(tokenID string) {
	if l := c.links[tokenID]; l != nil {
		close(l.done)
		delete(c.links, tokenID)
	}
}

func (c *Control) Acting() (Browser, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var last *link
	for _, l := range c.links {
		if c.live(l) && (last == nil || l.on.After(last.on)) {
			last = l
		}
	}
	if last == nil {
		return Browser{}, false
	}
	return Browser{TokenID: last.token.ID, Name: last.token.Name, Tabs: append([]Tab(nil), last.tabs...)}, true
}

func (c *Control) Do(ctx context.Context, tokenID string, cmd Command) (Result, error) {
	c.mu.Lock()
	l := c.links[tokenID]
	if l == nil || !c.live(l) {
		c.mu.Unlock()
		return Result{}, ErrNotConnected
	}
	if len(l.queue) >= maxQueued {
		c.mu.Unlock()
		return Result{}, errBusy
	}
	cmd.ID = statefile.NewID()
	one := &call{cmd: cmd, answer: make(chan Result, 1)}
	l.queue = append(l.queue, one)
	select {
	case l.wake <- struct{}{}:
	default:
	}
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(l.pending, cmd.ID)
		for i, queued := range l.queue {
			if queued == one {
				l.queue = append(l.queue[:i], l.queue[i+1:]...)
				break
			}
		}
		c.mu.Unlock()
	}()
	select {
	case r := <-one.answer:
		return r, nil
	case <-l.done:
		return Result{}, ErrOff
	case <-ctx.Done():
		return Result{}, ErrNoAnswer
	}
}

// The extension asks right before a command acts in a page: a caller that gave
// up, Off, a revoke and an expiry each end the wait.
func (c *Control) Waits(tokenID, id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.links[tokenID]
	if l == nil || !c.live(l) {
		return false
	}
	_, ok := l.pending[id]
	return ok
}

func (c *Control) Answer(tokenID, id string, r Result) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.links[tokenID]
	if l == nil {
		return false
	}
	one, ok := l.pending[id]
	if !ok {
		return false
	}
	delete(l.pending, id)
	l.seen = c.now()
	one.answer <- r
	return true
}
