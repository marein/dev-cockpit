package slack

import (
	"log"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/markdown"
	"github.com/marein/dev-cockpit/internal/statefile"
)

const (
	requestApprove = "request-approve"
	requestDecline = "request-decline"
	requestOpen    = "request-open"
	// maxRequests bounds the requests that wait, a request past it is passed
	// over and the log says so once per sender.
	maxRequests = 50
	// maxDecided bounds the requests remembered as decided.
	maxDecided = 200
)

// request writes down a message of somebody who is not a member, a person
// or a bot, that mentions the bot in a channel or a group DM or is a direct
// message to it.
// It starts nothing: the forwarder asks every member about it in a direct
// message, and only a member's Approve hands it to the thread's assistant.
// A message Slack hands again asks no second time, after a restart neither.
func (r *session) request(ev event, root string, from string) {
	me := r.identity()
	r.lookups = lookupsPerEvent
	n := name{}
	if slackID(ev.User) {
		n = r.person(ev.User)
	} else {
		n = r.botName(ev.BotID, ev.Username)
	}
	q := request{ID: statefile.NewID(), Team: me.Team, Channel: ev.Channel, Thread: root, TS: ev.TS, From: from, Name: n.text,
		Bot: n.bot || ev.BotID != "" || ev.Subtype == "bot_message", Group: ev.ChannelType == "mpim", Text: r.readable(ev.Text), At: tsTime(ev.TS)}
	for _, f := range ev.Files {
		if label := f.label(); label != "" && len(q.Files) < maxFiles {
			q.Files = append(q.Files, label)
		}
	}
	if t, ok := r.tieAt(ev.Channel, root); ok && !tsAfter(ev.TS, t.Seen) {
		return
	}
	r.svc.mu.Lock()
	list, err := r.svc.readRequests()
	switch {
	case err != nil:
		log.Printf("slack: the requests could not be read: %v", err)
	case slices.Contains(list.Decided, q.key()) || slices.ContainsFunc(list.Waiting, func(w request) bool { return w.key() == q.key() }):
	case len(list.Waiting) >= maxRequests:
		r.tellOnce("full:"+from, "a message of "+from+" is passed over, "+strconv.Itoa(maxRequests)+" requests wait already")
	default:
		list.Waiting = append(list.Waiting, q)
		if err := r.svc.writeRequests(list); err != nil {
			log.Printf("slack: a request could not be stored: %v", err)
		} else {
			r.tellOnce("asks:"+from, "a message of "+from+" waits for a member's approval")
		}
	}
	r.svc.mu.Unlock()
	r.kicked()
}

// requestBlocks is a request the way a member's direct message shows it:
// who asked, where, their text quoted whole and the names of their files,
// with Approve, Decline and a link to the thread while it waits, who decided
// it and how once it was. A text or file names too long for a message of
// Slack offer Decline alone, so Approve never hands over what the member did
// not see.
func requestBlocks(q request, link, decided string) (string, []block) {
	who := markdown.MrkdwnEscape(q.Name)
	if q.Bot {
		who += " (a bot)"
	}
	where, plain := "in <#"+q.Channel+">", "in a channel"
	switch {
	case strings.HasPrefix(q.Channel, "D"):
		where = "in a direct message to the bot"
		plain = where
	case q.Group:
		where, plain = "in a group DM", "in a group DM"
	}
	blocks := []block{section(cut("*"+who+"* asks you "+where+":", sectionLimit))}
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
		blocks = append(blocks, contextLine(cut(files, sectionLimit)))
	}
	if decided != "" {
		if link != "" {
			decided += " <" + link + "|Open the thread>"
		}
		blocks = append(blocks, contextLine(decided))
		return cut(decided+" "+who+" asked "+plain+".", 3000), blocks
	}
	var buttons []block
	if whole {
		buttons = append(buttons, button("Approve", requestApprove, q.ID, "primary"))
	} else {
		blocks = append(blocks, contextLine("Too long to show in full, so it cannot be approved."))
	}
	buttons = append(buttons, button("Decline", requestDecline, q.ID, "danger"))
	if link != "" {
		buttons = append(buttons, block{"type": "button", "text": plainText("Open the thread", 75), "url": link, "action_id": requestOpen})
	}
	blocks = append(blocks, actions("request", buttons...))
	return cut(who+" asks you "+plain+".", 3000), blocks
}

// askMembers posts every request that waits into the direct message of each
// member it was not put to yet, a member who joined later included, the one
// who asked left out. After a failure it tries again a minute later at the
// earliest.
func (r *session) askMembers() {
	me := r.identity()
	if time.Now().Before(r.askAgain) {
		return
	}
	members := r.svc.readOwner().members(me.Team)
	r.svc.mu.Lock()
	list, err := r.svc.readRequests()
	r.svc.mu.Unlock()
	if err != nil || len(members) == 0 {
		return
	}
	dms := map[string]string{}
	for _, q := range list.Waiting {
		if q.Team != me.Team {
			continue
		}
		for _, m := range members {
			dm, opened := dms[m.User]
			if (opened && dm == "") || m.User == q.From || slices.ContainsFunc(q.Asked, func(a asked) bool { return a.User == m.User }) {
				continue
			}
			if !opened {
				var answer struct {
					Channel struct {
						ID string `json:"id"`
					} `json:"channel"`
				}
				err := r.api.call(r.ctx, "conversations.open", r.tokens.Bot, url.Values{"users": {m.User}}, &answer)
				if err != nil || !slackID(answer.Channel.ID) {
					log.Printf("slack: the direct message of %s could not be opened: %v", m.User, err)
					r.askAgain = time.Now().Add(time.Minute)
					dms[m.User] = ""
					continue
				}
				dms[m.User] = answer.Channel.ID
			}
			if !r.askMember(q, asked{User: m.User, DM: dms[m.User]}) {
				return
			}
		}
	}
}

// askMember puts a request to one member and notes where, false where the
// post failed. A request decided while it was posted shows so at once.
func (r *session) askMember(q request, to asked) bool {
	me := r.identity()
	link := requestLink(me, q)
	text, blocks := requestBlocks(q, link, "")
	ts, err := r.send(to.DM, "", "", text, blocks)
	if err != nil {
		log.Printf("slack: a request could not be put to %s: %v", to.User, err)
		r.askAgain = time.Now().Add(time.Minute)
		return false
	}
	to.TS = ts
	r.svc.mu.Lock()
	list, err := r.svc.readRequests()
	i := slices.IndexFunc(list.Waiting, func(w request) bool { return w.ID == q.ID })
	if err == nil && i >= 0 {
		list.Waiting[i].Asked = append(list.Waiting[i].Asked, to)
		if err := r.svc.writeRequests(list); err != nil {
			log.Printf("slack: a request could not be stored: %v", err)
		}
	}
	r.svc.mu.Unlock()
	if err == nil && i < 0 {
		text, blocks := requestBlocks(q, link, "Already decided.")
		if _, err := r.send(to.DM, "", ts, text, blocks); err != nil {
			log.Printf("slack: a request could not be shown decided: %v", err)
		}
	}
	return true
}

// requestLink opens the thread of a request, none for a direct message of
// somebody else, which a member cannot open.
func requestLink(me identity, q request) string {
	if strings.HasPrefix(q.Channel, "D") {
		return ""
	}
	return threadLink(me.URL, q.Channel, q.Thread)
}

// takeRequest takes a waiting request out, once: the second click on its
// buttons, in any member's direct message, finds none.
func (r *session) takeRequest(id, dm, ts string) (request, bool) {
	r.svc.mu.Lock()
	defer r.svc.mu.Unlock()
	list, err := r.svc.readRequests()
	if err != nil {
		return request{}, false
	}
	i := slices.IndexFunc(list.Waiting, func(q request) bool {
		return q.ID == id && slices.ContainsFunc(q.Asked, func(a asked) bool { return a.DM == dm && a.TS == ts })
	})
	if i < 0 {
		return request{}, false
	}
	q := list.Waiting[i]
	list.Waiting = slices.Delete(list.Waiting, i, i+1)
	list.Decided = append(list.Decided, q.key())
	if len(list.Decided) > maxDecided {
		list.Decided = list.Decided[len(list.Decided)-maxDecided:]
	}
	if err := r.svc.writeRequests(list); err != nil {
		log.Printf("slack: a request could not be stored: %v", err)
		return request{}, false
	}
	return q, true
}

// requestClicked decides a request, the first decision of any member wins.
// Approve hands it to the assistant of its thread, or a new one, as a turn
// whose words are the member's approval naming who asked, while what they
// wrote stays their material. Decline answers in their thread once. Every
// member's message shows who decided and how.
func (r *session) requestClicked(in interaction, by member, approve bool, id string) {
	me := r.identity()
	q, ok := r.takeRequest(id, in.Container.ChannelID, in.Container.MessageTS)
	if !ok || q.Team != me.Team {
		r.ephemeral(in.Container.ChannelID, in.User.ID, "", "This request is already decided.")
		return
	}
	decider := oneLine(r.person(by.User).text, 80)
	decided := "Declined by " + markdown.MrkdwnEscape(decider) + "."
	if approve {
		decided = "Approved by " + markdown.MrkdwnEscape(decider) + ", sent to the assistant."
		who := strconv.Quote(q.Name)
		if q.Bot {
			who = "the bot " + who
		}
		thread := ""
		if q.Thread != q.TS {
			thread = q.Thread
		}
		kind := ""
		if q.Group {
			kind = "mpim"
		}
		said := Said{Name: q.Name, Bot: q.Bot, At: q.At, Text: q.Text, Files: q.Files}
		r.converse(event{Channel: q.Channel, ChannelType: kind, TS: q.TS, ThreadTS: thread}, q.Thread, "I approve the request of "+who+" in Slack, the last message above. Act on it.", true, by.User, &said)
		log.Printf("slack: %s approved a request of %s", by.User, q.From)
	} else {
		r.reply(q.Channel, q.Thread, decider+" declined this request.")
	}
	text, blocks := requestBlocks(q, requestLink(me, q), decided)
	for _, a := range q.Asked {
		if _, err := r.send(a.DM, "", a.TS, text, blocks); err != nil {
			log.Printf("slack: a request could not be shown decided: %v", err)
		}
	}
}
