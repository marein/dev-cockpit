package slack

import (
	"errors"
	"log"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/markdown"
)

// SetOwner makes a member of the bot's workspace the owner. The owner before
// and the new one hear it in one direct message.
func (s *Service) SetOwner(user string) error {
	r, err := s.pickable(user)
	if err != nil {
		return err
	}
	before, err := s.core.SetOwner(user, r.Team())
	if err != nil {
		return err
	}
	go s.changed()
	s.Kick()
	r.tell(user, "You own this bot now. A message here starts a new assistant in your cockpit, a reply in its thread goes to that assistant.")
	if before != "" {
		r.tell(before, "You no longer own this bot. Your messages to it now wait for an approval.")
	}
	return nil
}

// Invite gives a member of the bot's workspace the owner's rights. They hear
// it in one direct message that names whose cockpit they reach.
func (s *Service) Invite(user string) error {
	r, err := s.pickable(user)
	if err != nil {
		return err
	}
	o, err := s.core.Invite(user, r.Team())
	if err != nil {
		return err
	}
	go s.changed()
	r.tell(user, "You now use this bot with the rights of its owner, "+s.nameOf(o.User)+". A message here starts a new assistant in their cockpit, a reply in its thread goes to that assistant.")
	return nil
}

// Invited are the users the owner invited as Slack has them now.
func (s *Service) Invited() []Person {
	members := s.core.Owner().Members(s.team())
	var users []string
	for _, m := range members[min(1, len(members)):] {
		users = append(users, m.User)
	}
	return s.Faces(users)
}

// Remove takes an invited user's rights away, they hear it in a message.
func (s *Service) Remove(user string) error {
	o, err := s.core.Remove(user)
	if err != nil {
		return err
	}
	go s.changed()
	s.Kick()
	if r := s.run.Load(); r != nil && o.In(r.Team()) {
		r.tell(user, "You no longer use this bot with the rights of "+s.nameOf(o.User)+". Your messages to it now wait for an approval.")
	}
	return nil
}

func (r *session) OpenDM(user string) (string, error) {
	var open struct {
		Channel struct {
			ID string `json:"id"`
		} `json:"channel"`
	}
	if err := r.api.call(r.ctx, "conversations.open", r.tokens.Bot, url.Values{"users": {user}}, &open); err != nil {
		return "", err
	}
	if !slackID(open.Channel.ID) {
		return "", errors.New("Slack did not open a direct message.")
	}
	return open.Channel.ID, nil
}

// tell posts one sentence to a user in their direct message with the bot.
func (r *session) tell(user, words string) {
	if r.ctx.Err() != nil {
		return
	}
	dm, err := r.OpenDM(user)
	if err == nil {
		_, err = r.Post(chatbot.Tie{Channel: dm}, chatbot.Piece{Text: markdown.MrkdwnEscape(words)})
	}
	if err != nil {
		log.Printf("slack: %s could not be told: %v", user, err)
	}
}

// request hands the core a message of somebody who is not a member.
func (r *session) request(ev event, root string, from string) {
	me := r.identity()
	r.lookups = lookupsPerEvent
	n := name{}
	if slackID(ev.User) {
		n = r.person(ev.User)
	} else {
		n = r.botName(ev.BotID, ev.Username)
	}
	q := chatbot.Request{Team: me.Team, Channel: ev.Channel, Thread: root, TS: ev.TS, From: from, Name: n.text,
		Bot: n.bot || ev.BotID != "" || ev.Subtype == "bot_message", Group: ev.ChannelType == "mpim", Text: r.readable(ev.Text), At: tsTime(ev.TS)}
	for _, f := range ev.Files {
		if label := f.label(); label != "" && len(q.Files) < chatbot.MaxFiles {
			q.Files = append(q.Files, label)
		}
	}
	r.bot.Request(q)
}

// ShowRequest shows a request with its text quoted whole. A direct message
// of somebody else has no link, a member cannot open it. A text too long for
// a message offers Decline alone, so Approve never hands over what the
// member did not see. Where coders are offered, Approve picks one of them.
func (r *session) ShowRequest(dm, ts string, q chatbot.Request, decided string, coders []chatbot.Coder) (string, error) {
	who, decided := markdown.MrkdwnEscape(q.Name), markdown.MrkdwnEscape(decided)
	if q.Bot {
		who += " (a bot)"
	}
	where, plain, link := "in <#"+q.Channel+">", "in a channel", threadLink(r.identity().URL, q.Channel, q.Thread)
	switch {
	case strings.HasPrefix(q.Channel, "D"):
		where, plain, link = "in a direct message to the bot", "in a direct message to the bot", ""
	case q.Group:
		where, plain = "in a group DM", "in a group DM"
	}
	blocks := []block{section(chatbot.Cut("*"+who+"* asks you "+where+":", sectionLimit))}
	whole := true
	if text := strings.TrimSpace(q.Text); text != "" {
		lines := strings.Split(markdown.MrkdwnEscape(text), "\n")
		for i, line := range lines {
			lines[i] = "> " + line
		}
		var quoted []block
		quoted, whole = sections([]string{strings.Join(lines, "\n")}, maxBlocks-4)
		blocks = append(blocks, quoted...)
	}
	if len(q.Files) > 0 {
		files := "Files: " + markdown.MrkdwnEscape(strings.Join(q.Files, ", "))
		whole = whole && utf8.RuneCountInString(files) <= sectionLimit
		blocks = append(blocks, contextLine(chatbot.Cut(files, sectionLimit)))
	}
	if decided != "" {
		if link != "" {
			decided += " <" + link + "|Open the thread>"
		}
		blocks = append(blocks, contextLine(decided))
		return r.send(dm, "", ts, chatbot.Cut(decided+" "+who+" asked "+plain+".", 3000), blocks)
	}
	var buttons []block
	switch {
	case whole && len(coders) == 0:
		buttons = append(buttons, button("Approve", chatbot.ActGrant, q.ID, "primary"))
	case whole:
		for _, co := range coders {
			buttons = append(buttons, button("Approve with "+co.Name, chatbot.ActGrant+chatbot.Act("-"+co.ID), q.ID, ""))
		}
	default:
		blocks = append(blocks, contextLine("Too long to show in full, so it cannot be approved."))
	}
	buttons = append(buttons, button("Decline", chatbot.ActRefuse, q.ID, "danger"))
	if link != "" {
		buttons = append(buttons, block{"type": "button", "text": plainText("Open the thread", 75), "url": link, "action_id": "request-open"})
	}
	blocks = append(blocks, actions("request", buttons...))
	return r.send(dm, "", ts, chatbot.Cut(who+" asks you "+plain+".", 3000), blocks)
}

func (r *session) Grant(q chatbot.Request, by, words string, asked chatbot.Said, coder string) chatbot.Sent {
	ev := event{Channel: q.Channel, TS: q.TS}
	if q.Thread != q.TS {
		ev.ThreadTS = q.Thread
	}
	if q.Group {
		ev.ChannelType = "mpim"
	}
	return r.converse(waiting{Event: ev, Root: q.Thread, Text: words, Mention: true, By: by, Asked: &asked}, coder)
}
