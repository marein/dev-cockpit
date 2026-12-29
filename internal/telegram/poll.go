package telegram

import (
	"context"
	"errors"
	"log"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/statefile"
)

const (
	backoffFloor = time.Second
	backoffCeil  = time.Minute
	// limitCeil bounds what a poll waits when Telegram asks to: the owner's
	// messages come in through it.
	limitCeil = 5 * time.Minute
	// pollSeconds is how long one getUpdates waits for an update. The call
	// gets pollWait, so a quiet poll always answers before its own deadline.
	pollSeconds = 50
	pollWait    = (pollSeconds + 20) * time.Second
	// albumSeconds is how long a poll waits for the rest of an album.
	albumSeconds = 1
	// maxOpened bounds the topics kept that a message of the main chat opened.
	maxOpened = 50
)

// stopped is a failure no retry mends, worded for the settings: a refused
// token, a webhook that takes the updates. at names what it belongs to. The
// session stops until the token changes or the settings check again.
type stopped struct{ words, at string }

func (e *stopped) Error() string { return e.words }

var (
	errWebhook = &stopped{words: "The bot has a webhook, so its messages go elsewhere. Delete the webhook, then check again.", at: AtBot}
	errToken   = &stopped{words: "Telegram refused the token. Paste a new one.", at: AtToken}
	errRival   = errors.New("Another program reads this bot's messages. One bot serves one cockpit, stop the other program.")
)

// session is the bot polled with one token, the core's platform. It ends
// when the token changes or is removed, and stops by itself when Telegram
// refuses it.
type session struct {
	svc    *Service
	api    *client
	bot    *chatbot.Bot
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	meMu sync.Mutex
	me   identity
	// names are the users the bot read lately, by id. The inbound side
	// writes them, the forwarder reads them, under namesMu.
	namesMu sync.Mutex
	names   map[string]string
	// answering is the click that waits for its answer, the poll loop's
	// alone.
	answering string
}

// identity is who the bot is: its id, which every tie and the owner are
// kept under, its username and whether Telegram says topics are on in its
// direct messages.
type identity struct {
	ID       string
	Username string
	Topics   bool
}

func newSession(s *Service, token string) *session {
	ctx, cancel := context.WithCancel(context.Background())
	r := &session{svc: s, api: newClient(s.api, token), ctx: ctx, cancel: cancel, done: make(chan struct{}), names: map[string]string{}}
	r.bot = s.core.Bot(ctx, r)
	return r
}

func (r *session) stop() {
	release := r.bot.Settle()
	r.cancel()
	release()
	<-r.done
}

func (r *session) Team() string { return r.identity().ID }

func (r *session) identity() identity {
	r.meMu.Lock()
	defer r.meMu.Unlock()
	return r.me
}

// loop is the session's life: who the bot is, then one getUpdates after the
// other until the session ends or Telegram refuses the token. The wait
// between two failed attempts grows, an answer resets it. A single failed
// poll shows nothing: a short loss of the network retries at once and the
// settings keep saying connected.
func (r *session) loop() {
	defer close(r.done)
	wait := backoffFloor
	for {
		err := r.identify()
		if err == nil {
			break
		}
		if !r.failed(err, &wait, true) {
			return
		}
	}
	me := r.identity()
	r.svc.setStatus(r, func(st *Status) { st.Bot, st.NoTopics = me.Username, !me.Topics })
	finished := make(chan struct{})
	go func() { r.bot.Forward(); close(finished) }()
	defer func() { r.cancel(); <-finished }()
	offset := r.offset(me.ID)
	stood, misses := false, 0
	for {
		seconds := pollSeconds
		if misses > 0 || !stood {
			seconds = 0
		}
		updates, err := r.poll(offset, seconds)
		if r.ctx.Err() != nil {
			return
		}
		if err != nil {
			misses++
			if !r.failed(err, &wait, misses > 1 || !stood) {
				return
			}
			continue
		}
		wait, misses = backoffFloor, 0
		if !stood {
			log.Printf("telegram: polling as @%s", me.Username)
			stood = true
			r.bot.Kick()
		}
		r.svc.setStatus(r, func(st *Status) { st.State, st.Error, st.At = StateConnected, "", "" })
		updates = slices.DeleteFunc(r.gather(updates, offset), func(u update) bool { return u.ID < offset })
		for len(updates) > 0 {
			n := album(updates)
			r.handle(updates[:n])
			offset = updates[n-1].ID + 1
			r.keepOffset(me.ID, offset)
			updates = updates[n:]
			if r.ctx.Err() != nil {
				return
			}
		}
	}
}

// gather waits a moment for the rest of an album whose first files ended
// the updates, since Telegram hands each file of it as an update of its
// own. It asks from the same offset, so nothing is confirmed before it was
// handled.
func (r *session) gather(updates []update, offset int64) []update {
	for len(updates) > 0 && len(updates) < 100 {
		last := updates[len(updates)-1].Message
		if last == nil || last.Album == "" {
			break
		}
		more, err := r.poll(offset, albumSeconds)
		if err != nil || len(more) <= len(updates) {
			break
		}
		updates = more
	}
	return updates
}

// failed waits before the next attempt, false when there is none: the
// session ended or Telegram refused for good. show puts err in the settings,
// a stop always shows. The cause of a lost call goes to the log alone.
func (r *session) failed(err error, wait *time.Duration, show bool) bool {
	if r.ctx.Err() != nil {
		return false
	}
	var final *stopped
	if errors.As(err, &final) {
		log.Printf("telegram: stopped, %s", final.words)
		r.svc.setStatus(r, func(st *Status) { st.State, st.Error, st.At = StateStopped, final.words, final.at })
		r.cancel()
		return false
	}
	var lost *unreachable
	if errors.As(err, &lost) {
		log.Printf("telegram: a call got no answer, %s", lost.why)
	} else {
		log.Printf("telegram: a call failed, %v", err)
	}
	if show {
		words := err.Error() + " Trying again."
		r.svc.setStatus(r, func(st *Status) { st.State, st.Error, st.At = StateWaiting, words, "" })
	}
	delay := *wait
	if e := refusal(err); e != nil && e.wait > 0 {
		delay = max(delay, min(e.wait, limitCeil))
	}
	*wait = min(*wait*2, backoffCeil)
	return r.wait(delay + time.Duration(rand.Int64N(int64(delay/5)+1)))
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

// identify reads who the bot is and whether a webhook takes its updates.
func (r *session) identify() error {
	var who struct {
		ID       int64  `json:"id"`
		IsBot    bool   `json:"is_bot"`
		Username string `json:"username"`
		Topics   bool   `json:"has_topics_enabled"`
	}
	if err := r.api.call(r.ctx, "getMe", struct{}{}, &who); err != nil {
		if refusedToken(err) {
			return errToken
		}
		return err
	}
	if !who.IsBot || who.ID <= 0 || !username(who.Username) {
		return errToken
	}
	var hook struct {
		URL string `json:"url"`
	}
	if err := r.api.call(r.ctx, "getWebhookInfo", struct{}{}, &hook); err != nil {
		return err
	}
	if hook.URL != "" {
		return errWebhook
	}
	r.meMu.Lock()
	r.me = identity{ID: strconv.FormatInt(who.ID, 10), Username: who.Username, Topics: who.Topics}
	r.meMu.Unlock()
	return nil
}

// username is a Telegram username: letters, digits and underscores.
func username(name string) bool {
	if len(name) < 3 || len(name) > 64 {
		return false
	}
	for _, c := range name {
		if c != '_' && !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z') && !(c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// poll waits up to wait seconds for the updates from offset on. The first
// poll and the one after a failure answer at once, so the settings show at
// once that Telegram takes the polls again. A conflict is a second poller or
// a webhook set since the start.
func (r *session) poll(offset int64, wait int) ([]update, error) {
	ctx, cancel := context.WithTimeout(r.ctx, pollWait)
	defer cancel()
	var updates []update
	err := r.api.do(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": wait, "allowed_updates": []string{"message", "callback_query"}}, &updates)
	switch {
	case err == nil:
		return updates, nil
	case refusedToken(err):
		return nil, errToken
	case says(err, "webhook"):
		return nil, errWebhook
	}
	if e := refusal(err); e != nil && e.code == http.StatusConflict {
		return nil, errRival
	}
	return nil, err
}

// updateState is how far the bot read its updates, kept under the bot's id
// so another bot starts at its own beginning, and the topics messages of the
// main chat opened, so a message handled again opens none twice.
type updateState struct {
	Bot    string    `json:"bot"`
	Offset int64     `json:"offset"`
	At     time.Time `json:"at,omitzero"`
	Opened []opened  `json:"opened,omitempty"`
}

// keptUpdates is how long Telegram keeps an update nobody confirmed. An
// offset older than that protects nothing, and after a week without updates
// Telegram may count on from a lower id the old offset would pass over.
const keptUpdates = 24 * time.Hour

type opened struct {
	Chat    string `json:"chat"`
	Message string `json:"message"`
	Thread  string `json:"thread"`
}

func (r *session) readUpdates(bot string) updateState {
	var st updateState
	statefile.Load(r.svc.path("updates.json"), &st)
	if st.Bot != bot {
		return updateState{Bot: bot}
	}
	return st
}

func (r *session) writeUpdates(st updateState) {
	if err := statefile.Write(r.svc.path("updates.json"), 0o600, st); err != nil {
		log.Printf("telegram: the update offset could not be stored: %v", err)
	}
}

func (r *session) offset(bot string) int64 {
	st := r.readUpdates(bot)
	if time.Since(st.At) > keptUpdates {
		return 0
	}
	return st.Offset
}

func (r *session) keepOffset(bot string, offset int64) {
	st := r.readUpdates(bot)
	st.Offset, st.At = offset, time.Now()
	r.writeUpdates(st)
}

// openedFor is the topic a message of the main chat opened, empty for none.
func (r *session) openedFor(chat, message string) string {
	st := r.readUpdates(r.Team())
	if i := slices.IndexFunc(st.Opened, func(o opened) bool { return o.Chat == chat && o.Message == message }); i >= 0 {
		return st.Opened[i].Thread
	}
	return ""
}

func (r *session) keepOpened(chat, message, thread string) {
	st := r.readUpdates(r.Team())
	st.Opened = append(st.Opened, opened{Chat: chat, Message: message, Thread: thread})
	st.Opened = st.Opened[max(0, len(st.Opened)-maxOpened):]
	r.writeUpdates(st)
}
