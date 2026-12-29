package slack

import (
	"errors"
	"log"
	"net/url"
	"strings"

	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/markdown"
)

// The words a refused tie or untie answers with.
var (
	errNoLink    = errors.New("Paste the link of a Slack message or thread.")
	errOtherTeam = errors.New("That link is from another Slack workspace.")
	errNotMember = errors.New("The bot is not a member of that conversation.")
	errNoScope   = errors.New("The bot lacks the scope to read that conversation. Update the app with the current manifest.")
	errNoMessage = errors.New("That message does not exist.")
	errArchived  = errors.New("That conversation is archived.")
)

// Tying says whether Slack is set up and why it ties no thread now, empty
// where it does.
func (s *Service) Tying() (set bool, why string) {
	if s == nil {
		return false, ""
	}
	st := s.Status()
	if !st.Set {
		return false, ""
	}
	return true, s.core.Why(st.State == StateConnected, st.Owner)
}

// ready is the session that ties assistant and the owner it ties for.
func (s *Service) ready(assistant string) (*session, chatbot.Owner, error) {
	if _, why := s.Tying(); why != "" {
		return nil, chatbot.Owner{}, errors.New(why + ".")
	}
	r, o := s.run.Load(), s.core.Owner()
	switch {
	case r == nil || !o.In(r.Team()):
		return nil, o, errors.New("Slack is not connected.")
	case s.core.Tied(assistant):
		return nil, o, errors.New("This assistant is already tied to a Slack thread.")
	}
	return r, o, nil
}

// TieDirect ties an assistant to a new thread in the owner's direct message,
// opened by a message that links the assistant's page.
func (s *Service) TieDirect(assistant, page string) (string, error) {
	s.tying.Lock()
	defer s.tying.Unlock()
	r, o, err := s.ready(assistant)
	if err != nil {
		return "", err
	}
	dm, err := r.OpenDM(o.User)
	if err != nil {
		log.Printf("slack: the direct message with the owner could not be opened: %v", err)
		return "", errors.New("Slack did not open a direct message with the owner.")
	}
	words := "This thread is tied to the assistant " + markdown.MrkdwnLink(page, markdown.MrkdwnEscape(s.apps.Title(assistant))) +
		". A reply here goes to it, and it posts here."
	ts, err := r.Post(chatbot.Tie{Channel: dm}, chatbot.Piece{Text: words})
	if err != nil {
		log.Printf("slack: the first message of a thread could not be posted: %v", err)
		return "", errors.New("The first message could not be posted. " + err.Error())
	}
	me := r.identity()
	t := chatbot.Tie{Team: me.Team, Channel: dm, Thread: ts, Assistant: assistant, Link: threadLink(me.URL, dm, ts), Seen: ts, With: o.User}
	if err := s.core.Tie(t, ""); err != nil {
		return "", err
	}
	s.Kick()
	log.Printf("slack: the assistant %s is tied to a new thread in the owner's direct message", assistant)
	return t.Link, nil
}

// TieLink ties an assistant to the Slack thread of the message a link names,
// in a conversation the bot is a member of. A thread that goes to another
// assistant moves only where leaves names that one, ErrTaken asks first.
func (s *Service) TieLink(assistant, link, leaves string) (string, error) {
	s.tying.Lock()
	defer s.tying.Unlock()
	r, _, err := s.ready(assistant)
	if err != nil {
		return "", err
	}
	me := r.identity()
	at, err := parseLink(link, me)
	if err != nil {
		return "", err
	}
	with, err := r.member(at.Channel)
	if err != nil {
		return "", err
	}
	root, err := r.root(at)
	if err != nil {
		return "", err
	}
	t := chatbot.Tie{Team: me.Team, Channel: at.Channel, Thread: root, Assistant: assistant, Link: threadLink(me.URL, at.Channel, root), With: with}
	moved, err := s.core.Free(t, leaves)
	if err != nil {
		return "", err
	}
	words := "This thread is now tied to the assistant *" + markdown.MrkdwnEscape(s.apps.Title(assistant)) + "*"
	if moved {
		words += ", no longer to *" + markdown.MrkdwnEscape(s.apps.Title(leaves)) + "*"
	}
	if t.Tied, err = r.Post(t, chatbot.Piece{Text: words + "."}); err != nil {
		log.Printf("slack: the first message of a tied thread could not be posted: %v", err)
		r.bot.Failed(t.Channel, t.Thread, err)
		return "", errors.New("The thread could not be tied. " + err.Error())
	}
	if err := s.core.Tie(t, leaves); err != nil {
		return "", err
	}
	s.Kick()
	log.Printf("slack: the assistant %s is tied to a Slack thread of a link", assistant)
	return t.Link, nil
}

// Untie lets an assistant's Slack thread go, with one last note there.
func (s *Service) Untie(assistant string) error {
	s.tying.Lock()
	defer s.tying.Unlock()
	words := "This thread is no longer tied to the assistant *" + markdown.MrkdwnEscape(s.apps.Title(assistant)) +
		"*. A new message to the bot here starts a new assistant."
	if err := s.core.Untie(assistant, words); err != nil {
		return err
	}
	s.Kick()
	return nil
}

// spot is where a link of Slack points.
type spot struct{ Channel, TS, Thread string }

// parseLink reads a link Slack's Copy link hands out, of a message or a
// reply, https://<workspace>.slack.com/archives/<channel>/p<ts> with
// thread_ts for a reply, or the web client's
// https://app.slack.com/client/<team>/<channel>/thread/<channel>-<ts>. A link
// of another workspace than the bot's is refused.
func parseLink(raw string, me identity) (spot, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return spot{}, errNoLink
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	var at spot
	switch {
	case len(parts) == 3 && parts[0] == "archives":
		team, err := url.Parse(me.URL)
		if err != nil || me.URL == "" || !strings.EqualFold(u.Host, team.Host) || u.Scheme != team.Scheme {
			return spot{}, errOtherTeam
		}
		at = spot{Channel: parts[1], TS: pTS(parts[2]), Thread: u.Query().Get("thread_ts")}
	case strings.EqualFold(u.Host, "app.slack.com") && len(parts) == 5 && parts[0] == "client" && parts[3] == "thread":
		if parts[1] != me.Team {
			return spot{}, errOtherTeam
		}
		channel, ts, _ := strings.Cut(parts[4], "-")
		if channel != parts[2] {
			return spot{}, errNoLink
		}
		at = spot{Channel: channel, TS: ts, Thread: ts}
	default:
		return spot{}, errNoLink
	}
	if !slackID(at.Channel) || !slackTS(at.TS) || (at.Thread != "" && !slackTS(at.Thread)) {
		return spot{}, errNoLink
	}
	return at, nil
}

// pTS is the ts of a link's p<digits>, the last six digits the fraction,
// empty for anything else.
func pTS(p string) string {
	digits, ok := strings.CutPrefix(p, "p")
	if !ok || len(digits) <= 6 || strings.Trim(digits, "0123456789") != "" {
		return ""
	}
	return digits[:len(digits)-6] + "." + digits[len(digits)-6:]
}

// member reads the conversation of a link: a direct message of the bot, a
// group DM it is in or a channel it is a member of, refused in plain words
// otherwise. A direct message answers whom the bot talks to there.
func (r *session) member(channel string) (string, error) {
	var info struct {
		Channel struct {
			IsIM       bool   `json:"is_im"`
			IsMpim     bool   `json:"is_mpim"`
			IsMember   bool   `json:"is_member"`
			IsArchived bool   `json:"is_archived"`
			User       string `json:"user"`
		} `json:"channel"`
	}
	if err := r.api.call(r.ctx, "conversations.info", r.tokens.Bot, url.Values{"channel": {channel}}, &info); err != nil {
		return "", readRefused(err)
	}
	c := info.Channel
	switch {
	case c.IsArchived:
		return "", errArchived
	case c.IsIM && slackID(c.User):
		return c.User, nil
	case c.IsIM, !c.IsMpim && !c.IsMember:
		return "", errNotMember
	}
	return "", nil
}

// root is the thread the message of a link stands in, its own where it
// starts none: Slack answers a thread from its start for any of its
// messages.
func (r *session) root(at spot) (string, error) {
	ts := at.TS
	if at.Thread != "" {
		ts = at.Thread
	}
	var page struct {
		Messages []reply `json:"messages"`
	}
	if err := r.api.call(r.ctx, "conversations.replies", r.tokens.Bot, url.Values{"channel": {at.Channel}, "ts": {ts}, "limit": {"1"}}, &page); err != nil {
		return "", readRefused(err)
	}
	if len(page.Messages) == 0 {
		return "", errNoMessage
	}
	first := page.Messages[0]
	switch {
	case slackTS(first.ThreadTS):
		return first.ThreadTS, nil
	case slackTS(first.TS):
		return first.TS, nil
	}
	return "", errNoMessage
}

// readRefused words why Slack let the bot not read a conversation.
func readRefused(err error) error {
	switch codeOf(err) {
	case "channel_not_found", "not_in_channel":
		return errNotMember
	case "missing_scope":
		return errNoScope
	case "message_not_found", "thread_not_found":
		return errNoMessage
	case "is_archived":
		return errArchived
	}
	return err
}
