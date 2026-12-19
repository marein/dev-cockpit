package slack

import (
	"errors"
	"log"
	"net/url"
	"slices"
	"strings"

	"github.com/marein/dev-cockpit/internal/markdown"
)

// The words a refused tie or untie answers with.
var (
	errNoLink      = errors.New("Paste the link of a Slack message or thread.")
	errOtherTeam   = errors.New("That link is from another Slack workspace.")
	errNotMember   = errors.New("The bot is not a member of that conversation.")
	errNoScope     = errors.New("The bot lacks the scope to read that conversation. Update the app with the current manifest.")
	errNoMessage   = errors.New("That message does not exist.")
	errArchived    = errors.New("That conversation is archived.")
	errTiedAlready = errors.New("This assistant is already tied to a Slack thread.")
	errNotTied     = errors.New("This assistant is not tied to a Slack thread.")
)

// ErrTaken is a Slack thread another assistant answers in, Leaves names it
// and Name is what the page calls it.
type ErrTaken struct{ Leaves, Name string }

func (e *ErrTaken) Error() string { return "That thread is tied to the assistant " + e.Name + "." }

// Tying says whether the bot ties an assistant to a Slack thread now. set is
// false where Slack is not set up at all, why is the reason it cannot, empty
// where it can.
func (s *Service) Tying() (set bool, why string) {
	if s == nil {
		return false, ""
	}
	st := s.Status()
	switch {
	case !st.Set:
		return false, ""
	case st.State != StateConnected:
		return true, "Slack is not connected"
	case st.Owner == "":
		return true, "Slack has no owner"
	}
	return true, ""
}

// ready is the session that ties and the owner it ties for, a refusal in the
// words Tying has while it cannot.
func (s *Service) ready() (*session, owner, error) {
	if _, why := s.Tying(); why != "" {
		return nil, owner{}, errors.New(why + ".")
	}
	r := s.run.Load()
	o := s.readOwner()
	if r == nil || !o.in(r.team()) {
		return nil, owner{}, errors.New("Slack is not connected.")
	}
	return r, o, nil
}

// TieDirect ties an assistant to a new thread in the owner's direct message
// with the bot. The thread opens with a message naming the assistant with a
// link to its page, and from then on everything the assistant posts lands
// there. Nothing it wrote before follows. It answers the thread's link.
func (s *Service) TieDirect(assistant, page string) (string, error) {
	s.tying.Lock()
	defer s.tying.Unlock()
	r, o, err := s.ready()
	if err != nil {
		return "", err
	}
	if s.tiedAt(assistant) >= 0 {
		return "", errTiedAlready
	}
	var open struct {
		Channel struct {
			ID string `json:"id"`
		} `json:"channel"`
	}
	if err := r.api.call(r.ctx, "conversations.open", r.tokens.Bot, url.Values{"users": {o.User}}, &open); err != nil || !slackID(open.Channel.ID) {
		log.Printf("slack: the direct message with the owner could not be opened: %v", err)
		return "", errors.New("Slack did not open a direct message with the owner.")
	}
	words := "This thread is tied to the assistant " + markdown.MrkdwnLink(page, markdown.MrkdwnEscape(s.apps.Title(assistant))) +
		". A reply here goes to it, and it posts here."
	ts, err := r.post(open.Channel.ID, "", piece{text: words})
	if err != nil {
		log.Printf("slack: the first message of a thread could not be posted: %v", err)
		return "", errors.New("The first message could not be posted. " + err.Error())
	}
	me := r.identity()
	t := tie{Team: me.Team, Channel: open.Channel.ID, Thread: ts, Assistant: assistant, Link: threadLink(me.URL, open.Channel.ID, ts), Seen: ts, With: o.User}
	if err := s.tie(t, ""); err != nil {
		return "", err
	}
	log.Printf("slack: the assistant %s is tied to a new thread in the owner's direct message", assistant)
	return t.Link, nil
}

// TieLink ties an assistant to the Slack thread of the message a link names,
// in a direct message, a channel or a group DM the bot is a member of. A
// thread that goes to another assistant moves only where leaves names that
// one, which is untied, ErrTaken asks first. The thread before the tie is
// what the assistant reads with the first message from there.
func (s *Service) TieLink(assistant, link, leaves string) (string, error) {
	s.tying.Lock()
	defer s.tying.Unlock()
	r, _, err := s.ready()
	if err != nil {
		return "", err
	}
	if s.tiedAt(assistant) >= 0 {
		return "", errTiedAlready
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
	t := tie{Team: me.Team, Channel: at.Channel, Thread: root, Assistant: assistant, Link: threadLink(me.URL, at.Channel, root), With: with}
	s.mu.Lock()
	list, err := s.readTies()
	s.mu.Unlock()
	if err != nil {
		log.Printf("slack: the threads could not be read: %v", err)
		return "", errors.New("The Slack threads could not be read.")
	}
	moved := ""
	if i := slices.IndexFunc(list, func(x tie) bool { return x.key() == t.key() }); i >= 0 && s.alive(list[i]) {
		if list[i].Assistant != leaves {
			return "", &ErrTaken{Leaves: list[i].Assistant, Name: s.apps.Title(list[i].Assistant)}
		}
		moved = ", no longer to *" + markdown.MrkdwnEscape(s.apps.Title(leaves)) + "*"
	}
	words := "This thread is now tied to the assistant *" + markdown.MrkdwnEscape(s.apps.Title(assistant)) + "*" + moved + "."
	if t.Tied, err = r.post(t.Channel, t.Thread, piece{text: words}); err != nil {
		log.Printf("slack: the first message of a tied thread could not be posted: %v", err)
		return "", errors.New("The thread could not be tied. " + err.Error())
	}
	if err := s.tie(t, leaves); err != nil {
		return "", err
	}
	log.Printf("slack: the assistant %s is tied to a Slack thread of a link", assistant)
	return t.Link, nil
}

// Untie lets an assistant's Slack thread go: the thread hears one last note,
// its questions and approvals there show they closed, and a later message
// there starts a new assistant, as after a delete.
func (s *Service) Untie(assistant string) error {
	s.tying.Lock()
	defer s.tying.Unlock()
	words := "This thread is no longer tied to the assistant *" + markdown.MrkdwnEscape(s.apps.Title(assistant)) +
		"*. A new message to the bot here starts a new assistant."
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.readTies()
	if err != nil {
		log.Printf("slack: the threads could not be read: %v", err)
		return errors.New("The Slack thread could not be untied.")
	}
	var gone []tie
	list = slices.DeleteFunc(list, func(t tie) bool {
		if t.Assistant != assistant || t.Cut {
			return false
		}
		t.Note = words
		gone = append(gone, t)
		return true
	})
	if len(gone) == 0 {
		return errNotTied
	}
	if err := s.letGo(list, gone); err != nil {
		return errors.New("The Slack thread could not be untied.")
	}
	log.Printf("slack: the assistant %s is untied from its Slack thread", assistant)
	s.Kick()
	return nil
}

// tie stores t, in place of the tie of its thread where that went to the
// assistant leaves, which is let go. Nothing the assistant wrote before
// the tie reaches the thread: what follows the last message that is whole
// does.
func (s *Service) tie(t tie, leaves string) error {
	if thread, ok := s.apps.Read(t.Assistant); ok {
		for _, m := range thread.Messages {
			if !m.Settled {
				break
			}
			t.Sent, t.SentAt = m.ID, m.At
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.readTies()
	if err != nil {
		log.Printf("slack: the threads could not be read: %v", err)
		return errors.New("The Slack threads could not be read.")
	}
	var gone []tie
	if i := slices.IndexFunc(list, func(x tie) bool { return x.key() == t.key() }); i >= 0 {
		if s.alive(list[i]) && list[i].Assistant != leaves {
			return &ErrTaken{Leaves: list[i].Assistant, Name: s.apps.Title(list[i].Assistant)}
		}
		gone = append(gone, list[i])
		list = slices.Delete(list, i, i+1)
	}
	if err := s.letGo(append(list, t), gone); err != nil {
		return errors.New("The Slack thread could not be tied.")
	}
	s.Kick()
	return nil
}

// letGo writes the threads list and hands the ties gone to the forwarder,
// which closes what they show. The caller holds mu.
func (s *Service) letGo(list, gone []tie) error {
	if len(gone) > 0 {
		untied, err := s.readUntied()
		if err == nil {
			err = s.writeUntied(append(untied, gone...))
		}
		if err != nil {
			log.Printf("slack: the untied threads could not be stored: %v", err)
			return err
		}
	}
	if err := s.writeTies(list); err != nil {
		log.Printf("slack: the threads could not be stored: %v", err)
		return err
	}
	return nil
}

// tiedAt is the place of an assistant's live tie, -1 for none.
func (s *Service) tiedAt(assistant string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, _ := s.readTies()
	return slices.IndexFunc(list, func(t tie) bool { return t.Assistant == assistant && !t.Cut })
}

// alive says a tie still goes to an assistant that lives.
func (s *Service) alive(t tie) bool {
	_, ok := s.apps.Stamps()[t.Assistant]
	return ok && !t.Cut
}

// spot is where a link of Slack points: a conversation, a message in it and
// the thread that message stands in, where the link names one.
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
