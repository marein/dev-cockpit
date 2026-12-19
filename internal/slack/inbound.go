package slack

import (
	"html"
	"log"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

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
	Type        string      `json:"type"`
	Subtype     string      `json:"subtype"`
	Channel     string      `json:"channel"`
	ChannelType string      `json:"channel_type"`
	User        string      `json:"user"`
	BotID       string      `json:"bot_id"`
	Username    string      `json:"username"`
	Text        string      `json:"text"`
	TS          string      `json:"ts"`
	ThreadTS    string      `json:"thread_ts"`
	Files       []slackFile `json:"files"`
}

// incoming is one envelope's payload: an event, or a click on a button or a
// form sent.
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

// handle acts on one event. Only a member, the owner or a user they invited,
// starts or continues an assistant: with a direct message, or with a mention
// of the bot in a channel or a group DM the bot is a member of. A group DM
// hands every message as a message event, one whose text mentions the bot is
// a mention, and Slack may hand it as a mention event too: a message is
// handled once, by whichever event comes first. The bot's own messages come
// back as events and are passed over. The same message of anybody else, a
// person or a bot, starts nothing on its own and hears nothing: it waits for
// a member's approval, so two cockpits in one thread never talk each other
// into a loop. The log names each sender once, without the text.
func (r *session) handle(cb callback) {
	if cb.EventID != "" && !r.seen.add(cb.EventID) {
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
	if !r.seen.add("message " + ev.Channel + " " + ev.TS) {
		return
	}
	root := ev.ThreadTS
	if root == "" {
		root = ev.TS
	}
	o := r.svc.readOwner()
	if !o.in(me.Team) {
		r.tellOnce(from, "a message of "+from+" starts nothing, the bot has no owner yet")
		return
	}
	by, member := o.may(ev.User, me.Team)
	member = member && !bot
	if mention && r.groupDM(ev) {
		ev.ChannelType = "mpim"
	}
	if mention && !r.canRead(ev, root, me) {
		r.tellOnce("unread:"+ev.Channel, "a mention in "+ev.Channel+" starts nothing, the bot token lacks mpim:history to read it")
		return
	}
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
	r.converse(ev, root, text, mention, by.User, nil)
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
	if kind, _ := r.kinds.get(ev.Channel); strings.HasPrefix(kind, "#") {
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
		r.kinds.put(ev.Channel, "mpim")
		return true
	}
	if kind, ok := r.kinds.get(ev.Channel); ok {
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
	r.kinds.put(ev.Channel, kind)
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

func (r *session) tellOnce(key, words string) {
	if r.told[key] {
		return
	}
	r.told[key] = true
	log.Printf("slack: %s", words)
}

// converse hands a member's message to the assistant of its thread, or to a
// new one: for a message that starts a thread, and for one in a thread whose
// assistant was deleted or that was cut loose. The message names the member
// by, by the name the workspace calls them now. A direct message ties the
// thread to the member it stands with. A mention in a channel or a group DM
// brings what the thread holds that the assistant has not seen yet, the
// whole thread for a new one, and so does any message in a thread the
// cockpit tied to an assistant that saw none of it. A mention at the top of
// a group DM, where people talk at the top, brings what was said there
// before it since the newest thread there tied to an assistant. The files
// and the thread are read before the lock, which is then held from the send
// to the record of what it became, so the forwarder never takes the
// member's own message for one written in the cockpit. asked is the request
// of somebody else the member approved, ev its message: it comes last in
// what the thread holds, and the member's words are their approval.
func (r *session) converse(ev event, root, text string, mention bool, by string, asked *Said) {
	me := r.identity()
	key := tie{Team: me.Team, Channel: ev.Channel, Thread: root}.key()
	r.svc.mu.Lock()
	list, err := r.svc.readTies()
	if err != nil {
		r.svc.mu.Unlock()
		log.Printf("slack: the threads could not be read: %v", err)
		return
	}
	i := slices.IndexFunc(list, func(t tie) bool { return t.key() == key })
	if asked == nil && i >= 0 && !tsAfter(ev.TS, list[i].Seen) {
		r.svc.mu.Unlock()
		return
	}
	id, seen, tied := "", "", ""
	if i >= 0 && !list[i].Cut {
		if _, alive := r.svc.apps.Stamps()[list[i].Assistant]; alive {
			id, seen, tied = list[i].Assistant, list[i].Seen, list[i].Tied
		}
	}
	since := ""
	for _, t := range list {
		if t.Team == me.Team && t.Channel == ev.Channel && tsAfter(ev.TS, t.Thread) && tsAfter(t.Thread, since) {
			since = t.Thread
		}
	}
	r.svc.mu.Unlock()
	var others []Said
	place := "thread"
	switch {
	case ev.ThreadTS != "" && (mention || (id != "" && seen == "")):
		others, err = r.unseen(ev.Channel, root, seen, ev.TS, id != "", tied)
	case mention && ev.ChannelType == "mpim" && id == "":
		place = "group DM"
		others, err = r.unseen(ev.Channel, "", since, ev.TS, false, "")
	}
	if err != nil {
		r.reply(ev.Channel, root, "The "+place+" could not be read. "+err.Error()+" Mention me again.")
		return
	}
	if asked != nil {
		others = append(others, *asked)
	}
	if id == "" {
		if id, err = r.svc.apps.New(); err != nil {
			r.reply(ev.Channel, root, err.Error())
			return
		}
		log.Printf("slack: a message of %s started the assistant %s", by, id)
	}
	from := From{Place: r.place(ev), Name: r.person(by).text}
	files, refused := r.fetch(id, ev.Files)
	r.svc.mu.Lock()
	if list, err = r.svc.readTies(); err != nil {
		r.svc.mu.Unlock()
		log.Printf("slack: the threads could not be read: %v", err)
		return
	}
	message, sendErr := r.svc.apps.Send(id, Prompt{Text: text, From: from, Files: files, Others: others, Where: "Slack " + place})
	i = slices.IndexFunc(list, func(t tie) bool { return t.key() == key })
	if i < 0 || list[i].Assistant != id || list[i].Cut {
		fresh := tie{Team: me.Team, Channel: ev.Channel, Thread: root, Assistant: id, Link: threadLink(me.URL, ev.Channel, root)}
		if ev.ChannelType == "im" {
			fresh.With = by
		}
		if i < 0 {
			list = append(list, fresh)
			i = len(list) - 1
		} else {
			list[i] = fresh
		}
	}
	if tsAfter(ev.TS, list[i].Seen) {
		list[i].Seen = ev.TS
	}
	if sendErr == nil {
		list[i].Prompt = ev.TS
		list[i].Skip = append(list[i].Skip, message)
	}
	if err := r.svc.writeTies(list); err != nil {
		log.Printf("slack: the threads could not be stored: %v", err)
	}
	r.svc.mu.Unlock()
	for _, words := range refused {
		r.reply(ev.Channel, root, words)
	}
	if sendErr != nil {
		r.reply(ev.Channel, root, sendErr.Error())
	}
	r.kicked()
}

// reply answers in a thread with one sentence of the cockpit's.
func (r *session) reply(channel, root, words string) {
	if _, err := r.post(channel, root, piece{text: markdown.MrkdwnEscape(words)}); err != nil {
		log.Printf("slack: a reply could not be posted: %v", err)
	}
}

// threadLink is the address that opens a thread in Slack.
func threadLink(team, channel, ts string) string {
	if team == "" {
		return ""
	}
	return team + "archives/" + channel + "/p" + strings.Replace(ts, ".", "", 1)
}

var tsShape = regexp.MustCompile(`^[0-9]{1,12}\.[0-9]{1,9}$`)

// slackTS is a message's ts the way Slack writes it, seconds and a
// fraction.
func slackTS(ts string) bool { return tsShape.MatchString(ts) }

// tsAfter says a comes later than b. Both are Slack ts, compared as numbers.
func tsAfter(a, b string) bool {
	if b == "" {
		return true
	}
	as, af, _ := strings.Cut(a, ".")
	bs, bf, _ := strings.Cut(b, ".")
	x, _ := strconv.ParseInt(as, 10, 64)
	y, _ := strconv.ParseInt(bs, 10, 64)
	if x != y {
		return x > y
	}
	width := max(len(af), len(bf))
	return af+strings.Repeat("0", width-len(af)) > bf+strings.Repeat("0", width-len(bf))
}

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
