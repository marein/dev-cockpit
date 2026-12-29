package slack

import (
	"encoding/json"
	"errors"
	"html"
	"log"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/markdown"
)

// callback is an Events API payload as Socket Mode hands it.
type callback struct {
	Type    string `json:"type"`
	EventID string `json:"event_id"`
	TeamID  string `json:"team_id"`
	Event   event  `json:"event"`
}

// event is a message or a mention of the Events API.
type event struct {
	Type        string          `json:"type"`
	Subtype     string          `json:"subtype"`
	Channel     string          `json:"channel"`
	ChannelType string          `json:"channel_type"`
	User        string          `json:"user"`
	BotID       string          `json:"bot_id"`
	Username    string          `json:"username"`
	Text        string          `json:"text"`
	Blocks      json.RawMessage `json:"blocks,omitempty"`
	TS          string          `json:"ts"`
	ThreadTS    string          `json:"thread_ts"`
	Files       []slackFile     `json:"files"`
}

// incoming is one envelope's payload, an event or an interaction.
type incoming struct {
	event *callback
	click *interaction
}

// inbound handles the events and the clicks one after the other, in the
// order Slack sent them, apart from the reader, so a slow handling never
// holds up a ping.
func (r *session) inbound() {
	for {
		select {
		case <-r.ctx.Done():
			return
		case in := <-r.events:
			if in.event != nil {
				r.handle(*in.event)
			} else {
				r.interact(*in.click)
			}
		}
	}
}

// handle acts on a direct message or a mention of the bot. A group DM hands
// every message as a message event, one whose text mentions the bot is a
// mention, and Slack may hand it as a mention event too: a message is handled
// once, by whichever event comes first. The bot's own messages come back as
// events and are passed over. A message of anybody but a member is a request.
func (r *session) handle(cb callback) {
	if cb.EventID != "" && !r.seen.Add(cb.EventID) {
		return
	}
	ev := cb.Event
	me := r.identity()
	direct := ev.Type == "message" && ev.ChannelType == "im"
	mention := (ev.Type == "app_mention" && !strings.HasPrefix(ev.Channel, "D")) ||
		(ev.Type == "message" && ev.ChannelType == "mpim" && mentions(ev.Text, me.User))
	if cb.Type != "event_callback" || !(direct || mention) || (cb.TeamID != "" && cb.TeamID != me.Team) {
		return
	}
	switch ev.Subtype {
	case "", "thread_broadcast", "file_share", "bot_message":
	default:
		return
	}
	if !slackID(ev.Channel) || !slackTS(ev.TS) || (ev.ThreadTS != "" && !slackTS(ev.ThreadTS)) {
		return
	}
	if ev.User == me.User || (ev.BotID != "" && ev.BotID == me.BotID) {
		return
	}
	bot := ev.BotID != "" || ev.Subtype == "bot_message"
	from := ev.User
	if !slackID(from) {
		from = ev.BotID
	}
	if !slackID(from) || (ev.User != "" && !slackID(ev.User)) || (ev.BotID != "" && !slackID(ev.BotID)) {
		return
	}
	if !r.seen.Add("message " + ev.Channel + " " + ev.TS) {
		return
	}
	root := ev.ThreadTS
	if root == "" {
		root = ev.TS
	}
	o := r.svc.core.Owner()
	if !o.In(me.Team) {
		r.bot.TellOnce(from, "a message of "+from+" starts nothing, the bot has no owner yet")
		return
	}
	defer r.bot.Hearing(ev.Channel, root)()
	by, member := o.May(ev.User, me.Team)
	member = member && !bot
	if mention && r.groupDM(ev) {
		ev.ChannelType = "mpim"
	}
	if mention && !r.canRead(ev, root, me) {
		r.bot.TellOnce("unread:"+ev.Channel, "a mention in "+ev.Channel+" starts nothing, the bot token lacks mpim:history to read it")
		return
	}
	ev.Text, ev.Blocks = withEmoji(ev.Text, ev.Blocks), nil
	if !member {
		r.request(ev, root, from)
		return
	}
	r.lookups = lookupsPerEvent
	text := ev.Text
	if mention {
		text = addressed(text, me)
	}
	text = r.readable(text)
	if strings.TrimSpace(text) == "" && len(ev.Files) == 0 {
		return
	}
	r.converse(waiting{Event: ev, Root: root, Text: text, Mention: mention, By: by.User}, "")
}

// mentions says a message's text mentions the user.
func mentions(text, user string) bool {
	return user != "" && (strings.Contains(text, "<@"+user+">") || strings.Contains(text, "<@"+user+"|"))
}

// place is where in Slack a message was written, the way its head line
// names it: a direct message, a group DM, or a channel by the name
// conversations.info told groupDM, "a channel" while the token may not
// read it.
func (r *session) place(ev event) string {
	switch {
	case ev.ChannelType == "im" || strings.HasPrefix(ev.Channel, "D"):
		return "a direct message"
	case r.groupDM(ev):
		return "a group DM"
	}
	if kind, _ := r.kinds.Get(ev.Channel); strings.HasPrefix(kind, "#") {
		return kind
	}
	return "a channel"
}

// channelName is a channel's name the way Slack makes them, letters, digits,
// dashes and underscores, so a name never carries words of its own into a
// head line.
var channelName = regexp.MustCompile(`^[\p{L}\p{M}\p{N}_-]{1,80}$`)

// groupDM says a mention comes from a group DM. A message event says so
// itself, a mention event does not: conversations.info tells, once per
// conversation, and one it does not open, a channel while the token lacks
// channels:read, counts as no group DM. A channel it opens leaves its name
// for place.
func (r *session) groupDM(ev event) bool {
	if ev.ChannelType == "mpim" {
		r.kinds.Put(ev.Channel, "mpim")
		return true
	}
	if kind, ok := r.kinds.Get(ev.Channel); ok {
		return kind == "mpim"
	}
	var info struct {
		Channel struct {
			IsMpim bool   `json:"is_mpim"`
			Name   string `json:"name"`
		} `json:"channel"`
	}
	err := r.api.call(r.ctx, "conversations.info", r.tokens.Bot, url.Values{"channel": {ev.Channel}}, &info)
	if err != nil && codeOf(err) != "missing_scope" {
		return false
	}
	kind := "channel"
	switch {
	case err == nil && info.Channel.IsMpim:
		kind = "mpim"
	case err == nil && channelName.MatchString(info.Channel.Name):
		kind = "#" + info.Channel.Name
	}
	r.kinds.Put(ev.Channel, kind)
	return kind == "mpim"
}

// canRead says the bot may read where a mention was made. A token without
// mpim:history reads no group DM, so a mention there starts nothing. A
// mention event does not say it comes from a group DM and such a token
// cannot ask, so it reads the mention's thread first: Slack refuses that
// with missing_scope in a group DM alone, the token reads every channel.
func (r *session) canRead(ev event, root string, me identity) bool {
	if !slices.Contains(me.Lacks, "mpim:history") {
		return true
	}
	if ev.ChannelType == "mpim" {
		return false
	}
	err := r.api.call(r.ctx, "conversations.replies", r.tokens.Bot, url.Values{"channel": {ev.Channel}, "ts": {root}, "limit": {"1"}}, nil)
	return codeOf(err) != "missing_scope"
}

// waiting is a member's message as the core keeps it while it waits for its
// coder: the event without its raw text and blocks, the thread's root, the
// readable text, whether it mentions the bot, who wrote it and an approved
// request.
type waiting struct {
	Event   event         `json:"event"`
	Root    string        `json:"root"`
	Text    string        `json:"text"`
	Mention bool          `json:"mention,omitempty"`
	By      string        `json:"by"`
	Asked   *chatbot.Said `json:"asked,omitempty"`
}

// Resume hands a message that waited for its coder to the core again.
func (r *session) Resume(message json.RawMessage, coder string) {
	var h waiting
	if err := json.Unmarshal(message, &h); err != nil {
		log.Printf("slack: a message that waited for its coder could not be read: %v", err)
		return
	}
	r.lookups = lookupsPerEvent
	r.converse(h, coder)
}

// converse hands a member's message to the core, a new assistant on coder
// where the thread has none. A mention in a thread brings what the thread
// holds that the assistant has not seen, and so does any message in a
// thread the cockpit tied to an assistant that saw none of it. A mention at
// the top of a group DM, where people talk at the top, brings what was said
// there since the newest thread there tied to an assistant.
func (r *session) converse(h waiting, coder string) chatbot.Sent {
	h.Event.Text = ""
	ev, root, mention := h.Event, h.Root, h.Mention
	hold, _ := json.Marshal(h)
	me := r.identity()
	read := func(p chatbot.Prior) ([]chatbot.Said, string, error) {
		var others []chatbot.Said
		var err error
		place := "thread"
		switch {
		case ev.ThreadTS != "" && (mention || (p.Goes && p.Seen == "")):
			others, err = r.unseen(ev.Channel, root, p.Seen, ev.TS, p.Goes, p.Tied)
		case mention && ev.ChannelType == "mpim" && !p.Goes:
			place = "group DM"
			others, err = r.unseen(ev.Channel, "", p.Since, ev.TS, false, "")
		}
		if err != nil {
			return nil, "", errors.New("The " + place + " could not be read. " + err.Error() + " Mention me again.")
		}
		return others, "Slack " + place, nil
	}
	return r.bot.Converse(chatbot.Turn{Team: me.Team, Channel: ev.Channel, Thread: root, At: ev.TS, Text: h.Text,
		From: chatbot.From{Place: r.place(ev), Name: r.person(h.By).text}, By: h.By, Direct: ev.ChannelType == "im",
		Link: threadLink(me.URL, ev.Channel, root), Asked: h.Asked, Coder: coder, Hold: hold, Read: read,
		Fetch: func(assistant string) ([]string, []string) { return r.fetch(assistant, ev.Files) }})
}

func (r *session) Say(channel, root, words string) {
	if _, err := r.Post(chatbot.Tie{Channel: channel, Thread: root}, chatbot.Piece{Text: markdown.MrkdwnEscape(words)}); err != nil {
		log.Printf("slack: a reply could not be posted: %v", err)
		r.bot.Failed(channel, root, err)
	}
}

func (r *session) Name(user string) string { return r.person(user).text }

func (r *session) Place(t chatbot.Tie) string { return r.place(event{Channel: t.Channel}) }

// threadLink is the address that opens a thread in Slack.
func threadLink(team, channel, ts string) string {
	if team == "" {
		return ""
	}
	return team + "archives/" + channel + "/p" + strings.Replace(ts, ".", "", 1)
}

var tsShape = regexp.MustCompile(`^[0-9]{1,12}\.[0-9]{1,9}$`)

// slackTS is a message's ts the way Slack writes it.
func slackTS(ts string) bool { return tsShape.MatchString(ts) }

var slackLink = regexp.MustCompile(`<([^<>|]*)(?:\|([^<>]*))?>`)

// fromSlack is a message's text the way it was typed: Slack's links back to
// Markdown, a mention to its name and the escaped marks to what they are.
func fromSlack(text string) string {
	text = slackLink.ReplaceAllStringFunc(text, func(m string) string {
		parts := slackLink.FindStringSubmatch(m)
		target, label := parts[1], parts[2]
		switch {
		case strings.HasPrefix(target, "@"), strings.HasPrefix(target, "#"):
			if label != "" {
				return target[:1] + label
			}
			return target
		case strings.HasPrefix(target, "!"):
			name, _, _ := strings.Cut(target[1:], "^")
			return "@" + name
		case strings.HasPrefix(target, "mailto:"):
			if label != "" {
				return label
			}
			return strings.TrimPrefix(target, "mailto:")
		case label == "" || label == target:
			return target
		}
		return "[" + label + "](" + target + ")"
	})
	return html.UnescapeString(text)
}

// interaction is a click on a button of the bot or a form of it sent.
type interaction struct {
	Type string `json:"type"`
	Team struct {
		ID string `json:"id"`
	} `json:"team"`
	User struct {
		ID string `json:"id"`
	} `json:"user"`
	TriggerID string `json:"trigger_id"`
	Container struct {
		ChannelID string `json:"channel_id"`
		MessageTS string `json:"message_ts"`
		ThreadTS  string `json:"thread_ts"`
	} `json:"container"`
	Message struct {
		TS       string `json:"ts"`
		ThreadTS string `json:"thread_ts"`
	} `json:"message"`
	Actions []struct {
		ActionID string `json:"action_id"`
		Value    string `json:"value"`
	} `json:"actions"`
	View struct {
		CallbackID      string `json:"callback_id"`
		PrivateMetadata string `json:"private_metadata"`
		State           struct {
			Values map[string]map[string]struct {
				Value string `json:"value"`
			} `json:"values"`
		} `json:"state"`
	} `json:"view"`
}

func (r *session) interact(in interaction) {
	me := r.identity()
	if (in.Team.ID != "" && in.Team.ID != me.Team) || !slackID(in.User.ID) {
		return
	}
	switch in.Type {
	case "view_submission":
		if in.View.CallbackID == askForm {
			r.formSent(in)
		}
	case "block_actions":
		if len(in.Actions) != 1 || !slackID(in.Container.ChannelID) || !slackTS(in.Container.MessageTS) {
			return
		}
		act, option := actOf(in.Actions[0].ActionID)
		thread := in.Container.ThreadTS
		if thread == "" {
			thread = in.Message.ThreadTS
		}
		r.lookups = lookupsPerEvent
		r.bot.Clicked(chatbot.Click{ID: in.TriggerID, User: in.User.ID, Channel: in.Container.ChannelID, Thread: thread,
			Ref: in.Container.MessageTS, Act: act, Value: in.Actions[0].Value, Option: option})
	}
}

// actOf is what a button's action id does and the option it carries after
// the act: a pick's "<question>-<option>", the coder of a start or of an
// approval of a request.
func actOf(action string) (chatbot.Act, string) {
	for _, act := range []chatbot.Act{chatbot.ActPick, chatbot.ActStart} {
		if option, ok := strings.CutPrefix(action, string(act)); ok {
			return act, option
		}
	}
	if coder, ok := strings.CutPrefix(action, string(chatbot.ActGrant)+"-"); ok {
		return chatbot.ActGrant, coder
	}
	return chatbot.Act(action), ""
}

func (r *session) Refuse(c chatbot.Click, o chatbot.Owner) {
	words := "Only <@" + o.User + "> can decide."
	switch team := r.Team(); {
	case !o.In(team):
		words = "Only the owner of this bot can decide, and it has none yet."
	case len(o.Members(team)) > 1:
		words = "Only <@" + o.User + "> and the people they invited can decide."
	}
	r.Note(c, words)
}
