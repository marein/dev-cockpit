package slack

import (
	"encoding/json"
	"errors"
	"log"
	"math/rand/v2"
	"net/url"
	"slices"
	"strings"
	"time"
)

// stopped is a failure no retry mends, worded for the settings: a refused
// token, Socket Mode switched off. at names what it belongs to, the bot
// token, the app token or the app's settings. The session stops until the
// tokens change.
type stopped struct{ words, at string }

func (e *stopped) Error() string { return e.words }

// groupScopes are what group DMs take of a bot token: mpim:history reads
// their messages and carries their events, mpim:read tells a mention there
// from one in a channel.
var groupScopes = []string{"mpim:history", "mpim:read"}

// refresh is Slack asking for a new connection, which follows at once.
var errRefresh = errors.New("Slack asked for a new connection.")

const (
	backoffFloor = time.Second
	backoffCeil  = time.Minute
	pingEvery    = idle / 3
)

// envelope is one message of Socket Mode.
type envelope struct {
	Type           string          `json:"type"`
	EnvelopeID     string          `json:"envelope_id"`
	Reason         string          `json:"reason"`
	Payload        json.RawMessage `json:"payload"`
	ConnectionInfo struct {
		AppID string `json:"app_id"`
	} `json:"connection_info"`
}

// loop is the session's life: who the bot is, then one connection after the
// other until the session ends or Slack refuses the tokens. Every wait
// between two attempts grows, a connection that stood resets it.
func (r *session) loop() {
	defer close(r.done)
	wait := backoffFloor
	for {
		err := r.identify()
		if err == nil {
			break
		}
		if !r.failed(err, &wait) {
			return
		}
	}
	me := r.identity()
	r.svc.setStatus(r, func(st *Status) { st.Team, st.Bot, st.Lacks = me.TeamName, me.Name, strings.Join(me.Lacks, " and ") })
	finished := make(chan struct{}, 2)
	go func() { r.forward(); finished <- struct{}{} }()
	go func() { r.inbound(); finished <- struct{}{} }()
	defer func() { r.cancel(); <-finished; <-finished }()
	for {
		stood, err := r.connect()
		if r.ctx.Err() != nil {
			return
		}
		if stood {
			wait = backoffFloor
		}
		if errors.Is(err, errRefresh) {
			continue
		}
		if !r.failed(err, &wait) {
			return
		}
	}
}

// failed shows err in the settings and waits before the next attempt, false
// when there is none: the session ended or Slack refused for good.
func (r *session) failed(err error, wait *time.Duration) bool {
	if r.ctx.Err() != nil {
		return false
	}
	var final *stopped
	if errors.As(err, &final) {
		log.Printf("slack: stopped, %s", final.words)
		r.svc.setStatus(r, func(st *Status) { st.State, st.Error, st.At = StateStopped, final.words, final.at })
		r.cancel()
		return false
	}
	words := err.Error() + " Trying again."
	r.svc.setStatus(r, func(st *Status) { st.State, st.Error, st.At = StateWaiting, words, "" })
	delay := *wait
	var slow *limited
	if errors.As(err, &slow) {
		delay = max(delay, slow.wait)
	}
	*wait = min(*wait*2, backoffCeil)
	return r.wait(delay + time.Duration(rand.Int64N(int64(delay/5)+1)))
}

// identify reads who the bot is with the bot token, and the app it belongs
// to where Slack says so.
func (r *session) identify() error {
	var who struct {
		URL    string `json:"url"`
		Team   string `json:"team"`
		TeamID string `json:"team_id"`
		User   string `json:"user"`
		UserID string `json:"user_id"`
		BotID  string `json:"bot_id"`
	}
	held, err := r.api.scoped(r.ctx, "auth.test", r.tokens.Bot, nil, &who)
	if err != nil {
		if refusedToken(err) {
			return &stopped{words: "Slack refused the bot token. Paste a new one.", at: AtBot}
		}
		return err
	}
	if !slackID(who.TeamID) || !slackID(who.UserID) {
		return &stopped{words: "Slack knows no bot user for this token. Paste the Bot User OAuth Token.", at: AtBot}
	}
	me := identity{Team: who.TeamID, TeamName: oneLine(who.Team, 80), URL: teamURL(who.URL), User: who.UserID, Name: oneLine(who.User, 80), BotID: who.BotID}
	for _, scope := range groupScopes {
		if held != nil && !slices.Contains(held, scope) {
			me.Lacks = append(me.Lacks, scope)
		}
	}
	if slackID(who.BotID) {
		var bot struct {
			Bot struct {
				AppID string `json:"app_id"`
			} `json:"bot"`
		}
		if err := r.api.call(r.ctx, "bots.info", r.tokens.Bot, url.Values{"bot": {who.BotID}}, &bot); err == nil && slackID(bot.Bot.AppID) {
			me.AppID = bot.Bot.AppID
		}
	}
	r.meMu.Lock()
	r.me = me
	r.meMu.Unlock()
	return nil
}

// connect holds one Socket Mode connection until it ends. stood says it got
// as far as Slack's hello. Every envelope is acknowledged the moment it
// arrives, before anything acts on it, or Slack sends it again.
func (r *session) connect() (bool, error) {
	var opened struct {
		URL string `json:"url"`
	}
	if err := r.api.call(r.ctx, "apps.connections.open", r.tokens.App, nil, &opened); err != nil {
		switch {
		case codeOf(err) == "missing_scope":
			return false, &stopped{words: "The app token lacks the scope connections:write. Generate one with it and paste it.", at: AtApp}
		case refusedToken(err):
			return false, &stopped{words: "Slack refused the app token. Paste a new one.", at: AtApp}
		}
		return false, err
	}
	conn, err := dialSocket(r.ctx, opened.URL, r.svc.plain)
	if err != nil {
		return false, err
	}
	defer conn.close()
	done := make(chan struct{})
	defer close(done)
	pinged := make(chan error, 1)
	go func() {
		ping := time.NewTicker(pingEvery)
		defer ping.Stop()
		for {
			select {
			case <-r.ctx.Done():
				conn.close()
				return
			case <-done:
				return
			case <-ping.C:
				if err := conn.ping(); err != nil {
					pinged <- err
					conn.close()
					return
				}
			}
		}
	}()
	stood := false
	for {
		data, err := conn.read()
		if err != nil {
			// A failed ping closed the connection, so its error is the
			// reason, not the read's.
			select {
			case err = <-pinged:
			default:
			}
			return stood, r.brokeOff(err)
		}
		var env envelope
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		if env.EnvelopeID != "" {
			ack, _ := json.Marshal(map[string]string{"envelope_id": env.EnvelopeID})
			if err := conn.send(ack); err != nil {
				return stood, r.brokeOff(err)
			}
		}
		switch env.Type {
		case "hello":
			me := r.identity()
			if app := env.ConnectionInfo.AppID; app != "" && me.AppID != "" && app != me.AppID {
				return stood, &stopped{words: "The app token belongs to another Slack app than the bot token.", at: AtApp}
			}
			if !stood {
				log.Printf("slack: connected to %s as %s", me.TeamName, me.Name)
			}
			stood = true
			r.svc.setStatus(r, func(st *Status) {
				st.State, st.Error, st.At, st.Team, st.Bot, st.Lacks = StateConnected, "", "", me.TeamName, me.Name, strings.Join(me.Lacks, " and ")
			})
			r.kicked()
		case "disconnect":
			if env.Reason == "link_disabled" {
				return stood, &stopped{words: "Socket Mode is off in the app's settings. Turn it on, then check again.", at: AtSettings}
			}
			return stood, errRefresh
		case "events_api", "interactive":
			in := incoming{}
			if env.Type == "events_api" {
				in.event = &callback{}
				err = json.Unmarshal(env.Payload, in.event)
			} else {
				in.click = &interaction{}
				err = json.Unmarshal(env.Payload, in.click)
			}
			if err != nil {
				continue
			}
			select {
			case r.events <- in:
			case <-r.ctx.Done():
				return stood, errLost
			}
		}
	}
}

// brokeOff writes what broke a connection to the journal, the settings show
// only that it broke off. A session that ends writes nothing.
func (r *session) brokeOff(cause error) error {
	if r.ctx.Err() == nil {
		log.Printf("slack: the connection broke off, %v", cause)
	}
	return errLost
}

// teamURL is the workspace's address as auth.test answers it, kept only as
// an http or https address the thread links can stand on.
func teamURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return ""
	}
	return strings.TrimRight(u.String(), "/") + "/"
}

// slackID is an id the way Slack makes them: capitals and digits.
func slackID(id string) bool {
	if id == "" || len(id) > 32 {
		return false
	}
	for _, r := range id {
		if !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// flat is s on one line and whole, a run of control characters one space.
func flat(s string) string {
	return strings.TrimSpace(strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f }), " "))
}

// oneLine is a name Slack answered, on one line and bounded.
func oneLine(s string, limit int) string {
	s = flat(s)
	if runes := []rune(s); len(runes) > limit {
		s = string(runes[:limit])
	}
	return strings.TrimSpace(s)
}
