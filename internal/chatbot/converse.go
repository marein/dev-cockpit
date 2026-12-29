package chatbot

import (
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"github.com/marein/dev-cockpit/internal/statefile"
)

// Turn is a member's message for the assistant of its thread. Asked is the
// request of somebody else the member approved. Coder is the coder a member
// picked for a new assistant, empty to go by the setting. Hold is the
// platform's record of the message, which Resume takes back. Read answers
// what the thread holds that its assistant has not seen and where, Fetch
// stores the files for the assistant, with one sentence for each that did
// not come along.
type Turn struct {
	Team, Channel, Thread, At, Text, By, Link string

	From   From
	Direct bool
	Asked  *Said
	Coder  string
	Hold   json.RawMessage
	Read   func(Prior) ([]Said, string, error)
	Fetch  func(assistant string) (names, refused []string)
}

// Sent is where Converse sent a message: the assistant, empty where the
// message reached none, and New where Converse started that assistant for it.
type Sent struct {
	Assistant string
	New       bool
}

// Prior is what a thread had before a turn: whether an assistant Goes on in
// it, the newest message it saw, the cockpit's message that tied it, and
// Since the newest thread of its conversation tied before the turn.
type Prior struct {
	Goes              bool
	Seen, Tied, Since string
}

// Converse hands a member's message to the assistant of its thread, or to a
// new one where the thread has none that lives. A new one runs on the coder
// the setting decides, else the message waits until a member picks one, and
// comes back here through Resume with it. The context is read before the
// lock, which is then held from the send to the record of what it became,
// so the forwarder never takes the member's own message for one written in
// the cockpit. It answers where the message went.
func (b *Bot) Converse(t Turn) Sent {
	defer b.Hearing(t.Channel, t.Thread)()
	c := b.c
	key := Tie{Team: t.Team, Channel: t.Channel, Thread: t.Thread}.key()
	c.mu.Lock()
	list, err := c.readTies(threads)
	if err != nil {
		c.mu.Unlock()
		c.logf("the threads could not be read: %v", err)
		return Sent{}
	}
	i := slices.IndexFunc(list, func(x Tie) bool { return x.key() == key })
	var wait *Wait
	if i >= 0 {
		wait = list[i].Wait
	}
	resumed := wait != nil && t.Coder != "" && t.At == wait.At
	if t.Asked == nil && !resumed && i >= 0 && !After(t.At, list[i].Seen) {
		c.mu.Unlock()
		return Sent{}
	}
	id, prior := "", Prior{}
	if i >= 0 && c.alive(list[i]) {
		id, prior.Seen, prior.Tied = list[i].Assistant, list[i].Seen, list[i].Tied
	}
	for _, x := range list {
		if x.Team == t.Team && x.Channel == t.Channel && After(t.At, x.Thread) && After(x.Thread, prior.Since) {
			prior.Since = x.Thread
		}
	}
	if id == "" && !resumed {
		switch {
		case wait != nil && t.Coder == "":
			if After(t.At, list[i].Seen) {
				list[i].Seen = t.At
				if err := c.writeTies(threads, list); err != nil {
					c.logf("the threads could not be stored: %v", err)
				}
			}
			c.mu.Unlock()
			b.p.Say(t.Channel, t.Thread, "Pick the coder above first, then send this message again.")
			return Sent{}
		case wait != nil:
			c.mu.Unlock()
			b.p.Resume(wait.Message, t.Coder)
			t.Coder = ""
			return b.Converse(t)
		case t.Coder == "":
			coder, ask := c.startOn()
			if len(ask) > 0 {
				b.hold(t, list, i)
				return Sent{}
			}
			t.Coder = coder
		}
	}
	c.mu.Unlock()
	prior.Goes = id != ""
	others, where, err := t.Read(prior)
	if err != nil {
		b.p.Say(t.Channel, t.Thread, err.Error())
		return Sent{}
	}
	if t.Asked != nil {
		others = append(others, *t.Asked)
	}
	made := id == ""
	if made {
		if id, err = c.apps.New(t.Coder); err != nil {
			b.p.Say(t.Channel, t.Thread, err.Error())
			return Sent{}
		}
		c.logf("a message of %s started the assistant %s", t.By, id)
	}
	files, refused := t.Fetch(id)
	c.mu.Lock()
	if list, err = c.readTies(threads); err != nil {
		c.mu.Unlock()
		c.logf("the threads could not be read: %v", err)
		return Sent{}
	}
	message, sendErr := c.apps.Send(id, Prompt{Text: t.Text, From: t.From, Files: files, Others: others, Where: where})
	i = slices.IndexFunc(list, func(x Tie) bool { return x.key() == key })
	if i < 0 || list[i].Assistant != id || list[i].Cut {
		fresh := Tie{Team: t.Team, Channel: t.Channel, Thread: t.Thread, Assistant: id, Link: t.Link}
		if t.Direct {
			fresh.With = t.By
		}
		if i < 0 {
			list = append(list, fresh)
			i = len(list) - 1
		} else {
			if list[i].Wait != nil {
				fresh.Seen = list[i].Seen
			}
			list[i] = fresh
		}
	}
	if After(t.At, list[i].Seen) {
		list[i].Seen = t.At
	}
	if sendErr == nil {
		list[i].Prompt = t.At
		list[i].Skip = append(list[i].Skip, message)
	}
	if err := c.writeTies(threads, list); err != nil {
		c.logf("the threads could not be stored: %v", err)
	}
	c.mu.Unlock()
	if resumed && wait.Ask != "" {
		at := Tie{Team: t.Team, Channel: t.Channel, Thread: t.Thread}
		if err := b.p.ShowClosed(at, wait.Ask, CoderQuestion, "Runs on "+c.coderName(t.Coder)+"."); err != nil {
			c.logf("the buttons to pick the coder could not be closed: %v", err)
			b.over(at, err, true)
		}
	}
	for _, words := range refused {
		b.p.Say(t.Channel, t.Thread, words)
	}
	if sendErr != nil {
		b.p.Say(t.Channel, t.Thread, sendErr.Error())
		return Sent{}
	}
	return Sent{Assistant: id, New: made}
}

// Hearing says a message of a thread is on its way to an assistant until done.
// Until then nobody knows whether the thread's last note is still right.
func (b *Bot) Hearing(channel, thread string) (done func()) {
	c, key := b.c, Tie{Team: b.p.Team(), Channel: channel, Thread: thread}.key()
	c.mu.Lock()
	c.hearing[key]++
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		if c.hearing[key]--; c.hearing[key] == 0 {
			delete(c.hearing, key)
		}
		c.heard = true
		c.mu.Unlock()
		b.Kick()
	}
}

const (
	maxRequests = 50
	maxDecided  = 200
)

// Request writes down a message to the bot of somebody who is not a member.
// It starts nothing: only a member's approval hands it to the assistant of
// its thread, so two bots in one thread never talk each other into a loop.
// A message handed again asks no second time, after a restart neither.
func (b *Bot) Request(q Request) {
	q.ID = statefile.NewID()
	if t, ok := b.tieAt(q.Channel, q.Thread); ok && !After(q.TS, t.Seen) {
		return
	}
	c := b.c
	c.mu.Lock()
	list, err := c.readRequests()
	switch {
	case err != nil:
		c.logf("the requests could not be read: %v", err)
	case slices.Contains(list.Decided, q.key()) || slices.ContainsFunc(list.Waiting, func(w Request) bool { return w.key() == q.key() }):
	case len(list.Waiting) >= maxRequests:
		b.TellOnce("full:"+q.From, "a message of "+q.From+" is passed over, "+strconv.Itoa(maxRequests)+" requests wait already")
	default:
		list.Waiting = append(list.Waiting, q)
		if err := c.writeRequests(list); err != nil {
			c.logf("a request could not be stored: %v", err)
		} else {
			b.TellOnce("asks:"+q.From, "a message of "+q.From+" waits for a member's approval")
		}
	}
	c.mu.Unlock()
	b.Kick()
}

// askMembers puts every request that waits to each member not asked yet, in
// their direct message. After a failure it tries again a minute later, after a
// wait the platform named for one member it goes on with the others.
func (b *Bot) askMembers() {
	if time.Now().Before(b.askAgain) {
		return
	}
	team := b.p.Team()
	members := b.c.Owner().Members(team)
	b.c.mu.Lock()
	list, err := b.c.readRequests()
	b.c.mu.Unlock()
	if err != nil || len(members) == 0 {
		return
	}
	dms := map[string]string{}
	for _, q := range list.Waiting {
		if q.Team != team {
			continue
		}
		for _, m := range members {
			dm, opened := dms[m.User]
			if (opened && dm == "") || b.c.paused(directTo(team, m.User).key(), false) || m.User == q.From || slices.ContainsFunc(q.Asked, func(a Asked) bool { return a.User == m.User }) {
				continue
			}
			if !opened {
				if dm, err = b.p.OpenDM(m.User); err != nil {
					b.c.logf("the direct message of %s could not be opened: %v", m.User, err)
					b.over(directTo(team, m.User), err, false)
					if !b.c.paused(directTo(team, m.User).key(), false) {
						b.askAgain = time.Now().Add(time.Minute)
					}
					dms[m.User] = ""
					continue
				}
				dms[m.User] = dm
			}
			if !b.askMember(q, Asked{User: m.User, DM: dm}) {
				return
			}
		}
	}
}

// directTo stands for a member's direct message, whose requests wait together.
func directTo(team, user string) Tie { return Tie{Team: team, Channel: user} }

// askMember puts a request to one member, false where the post failed and all
// members wait. A request decided while it was posted shows so at once.
func (b *Bot) askMember(q Request, to Asked) bool {
	b.posting <- struct{}{}
	defer b.posted()
	ref, err := b.p.ShowRequest(to.DM, "", q, "", b.coderChoice(q))
	if err != nil {
		b.c.logf("a request could not be put to %s: %v", to.User, err)
		b.over(directTo(q.Team, to.User), err, false)
		if b.c.paused(directTo(q.Team, to.User).key(), false) {
			return true
		}
		b.askAgain = time.Now().Add(time.Minute)
		return false
	}
	to.TS = ref
	b.c.mu.Lock()
	list, err := b.c.readRequests()
	i := slices.IndexFunc(list.Waiting, func(w Request) bool { return w.ID == q.ID })
	if err == nil && i >= 0 {
		list.Waiting[i].Asked = append(list.Waiting[i].Asked, to)
		if err := b.c.writeRequests(list); err != nil {
			b.c.logf("a request could not be stored: %v", err)
		}
	}
	b.c.mu.Unlock()
	if err == nil && i < 0 {
		if _, err := b.p.ShowRequest(to.DM, ref, q, "Already decided.", nil); err != nil {
			b.c.logf("a request could not be shown decided: %v", err)
			b.over(directTo(q.Team, to.User), err, true)
		}
	}
	return true
}

// takeRequest takes a waiting request out, once: the second click on its
// buttons, in any member's direct message, finds none.
func (b *Bot) takeRequest(id, dm, ref string) (Request, bool) {
	c := b.c
	c.mu.Lock()
	defer c.mu.Unlock()
	list, err := c.readRequests()
	if err != nil {
		return Request{}, false
	}
	i := slices.IndexFunc(list.Waiting, func(q Request) bool {
		return q.ID == id && slices.ContainsFunc(q.Asked, func(a Asked) bool { return a.DM == dm && a.TS == ref })
	})
	if i < 0 {
		return Request{}, false
	}
	q := list.Waiting[i]
	list.Waiting = slices.Delete(list.Waiting, i, i+1)
	list.Decided = append(list.Decided, q.key())
	list.Decided = list.Decided[max(0, len(list.Decided)-maxDecided):]
	if err := c.writeRequests(list); err != nil {
		c.logf("a request could not be stored: %v", err)
		return Request{}, false
	}
	return q, true
}

// decideRequest decides a request, the first decision of any member wins.
// Approve hands it on as a turn whose words are the member's approval, what
// the other wrote stays material, on the coder it names for a new assistant.
// Each request message then shows who decided and where the request went.
func (b *Bot) decideRequest(c Click, by Member, approve bool) {
	if approve && c.Option != "" && !b.c.installed(c.Option) {
		b.p.Note(c, ErrCoder.Error())
		return
	}
	q, ok := b.takeRequest(c.Value, c.Channel, c.Ref)
	if !ok || q.Team != b.p.Team() {
		c.Thread = ""
		b.p.Note(c, "This request is already decided.")
		return
	}
	decider := OneLine(b.p.Name(by.User), 80)
	decided := "Declined by " + decider + "."
	if approve {
		who := strconv.Quote(q.Name)
		if q.Bot {
			who = "the bot " + who
		}
		said := Said{Name: q.Name, Bot: q.Bot, At: q.At, Text: q.Text, Files: q.Files}
		sent := b.p.Grant(q, by.User, "I approve the request of "+who+" in "+b.c.name+", the last message above. Act on it.", said, c.Option)
		b.c.logf("%s approved a request of %s", by.User, q.From)
		switch {
		case sent.Assistant == "":
			decided = "Approved by " + decider + "."
		case sent.New && c.Option != "":
			decided = "Approved by " + decider + ", sent to a new assistant on " + b.c.coderName(c.Option) + "."
		default:
			decided = "Approved by " + decider + ", sent to the assistant."
		}
	} else {
		b.p.Say(q.Channel, q.Thread, decider+" declined this request.")
	}
	for _, a := range q.Asked {
		if _, err := b.p.ShowRequest(a.DM, a.TS, q, decided, nil); err != nil {
			b.c.logf("a request could not be shown decided: %v", err)
			b.over(directTo(q.Team, a.User), err, true)
		}
	}
}
