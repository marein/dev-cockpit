package chatbot

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"
)

// maxAsks bounds the questions a thread keeps following, the oldest go.
const maxAsks = 20

// Clicked acts on a click on a button of the bot. Only a member decides,
// anybody else is told so in a note only they see.
func (b *Bot) Clicked(c Click) {
	switch c.Act {
	case ActStart, ActPick, ActSend, ActWords, ActApprove, ActDecline, ActGrant, ActRefuse:
	default:
		return
	}
	o := b.c.Owner()
	by, member := o.May(c.User, b.p.Team())
	if !member {
		b.p.Refuse(c, o)
		b.TellOnce("click:"+c.User, "a click of "+c.User+" decides nothing, only the clicks of members do")
		return
	}
	b.Settle()()
	switch c.Act {
	case ActGrant, ActRefuse:
		b.decideRequest(c, by, c.Act == ActGrant)
		return
	case ActStart:
		b.start(c)
		return
	}
	t, ok := b.tieAt(c.Channel, c.Thread)
	approval := c.Act == ActApprove || c.Act == ActDecline
	posts, gone := t.Asks, "These questions are no longer open."
	if approval {
		posts, gone = t.Approvals, "This approval is no longer open."
	}
	var err error
	switch {
	case !ok || !slices.ContainsFunc(posts, func(p Shown) bool { return p.ID == c.Value && p.TS == c.Ref }):
		b.p.Note(c, gone)
		return
	case approval:
		err = b.c.apps.Decide(t.Assistant, c.Value, c.Act == ActApprove)
	default:
		err = b.askClicked(c, t, by)
	}
	if err != nil {
		b.p.Note(c, err.Error())
	}
	b.Kick()
}

// askClicked keeps and sends the picks the way the page does, the answers
// from the member by.
func (b *Bot) askClicked(c Click, t Tie, by Member) error {
	ask, err := b.openAsk(t, c.Value)
	switch {
	case err != nil:
	case c.Act == ActSend:
		_, err = b.c.apps.Answer(t.Assistant, c.Value, ask.Picks, From{Place: b.p.Place(t), Name: b.p.Name(by.User)})
	case c.Act == ActWords:
		err = b.p.Words(c, t, ask)
	default:
		err = b.pick(t, c.Value, ask, c.Option)
	}
	return err
}

// Write keeps what a member wrote in the form Words opened, the text of each
// question words holds, beside the picks.
func (b *Bot) Write(c Click, words map[int]string) {
	if _, member := b.c.Owner().May(c.User, b.p.Team()); !member {
		return
	}
	t, ok := b.tieAt(c.Channel, c.Thread)
	if !ok {
		return
	}
	ask, err := b.openAsk(t, c.Value)
	if err == nil {
		picks := padded(ask)
		for q := range ask.Questions {
			if text, ok := words[q]; ok {
				picks[q].Text = text
			}
		}
		err = b.c.apps.Keep(t.Assistant, c.Value, picks)
	}
	if err != nil {
		b.p.Note(c, err.Error())
	}
	b.Kick()
}

// padded is a copy of the picks of ask with one for every question.
func padded(ask Ask) []Pick {
	picks := slices.Clone(ask.Picks)
	for len(picks) < len(ask.Questions) {
		picks = append(picks, Pick{})
	}
	return picks
}

// openAsk finds the questions of message in a thread's assistant while they
// still take answers, refusing in the words the member reads otherwise.
func (b *Bot) openAsk(t Tie, message string) (Ask, error) {
	thread, alive := b.c.apps.Read(t.Assistant)
	if !alive {
		return Ask{}, errors.New("This assistant was deleted.")
	}
	i := slices.IndexFunc(thread.Messages, func(m Message) bool { return m.ID == message })
	if i < 0 || thread.Messages[i].Ask == nil {
		return Ask{}, errors.New("These questions no longer exist.")
	}
	ask := *thread.Messages[i].Ask
	if ask.Answered || ask.Passed {
		return Ask{}, errors.New("These questions are already answered.")
	}
	return ask, nil
}

// pick picks an option, "<question>-<option>": the one a question takes,
// or one more or one less of a question that takes several.
func (b *Bot) pick(t Tie, message string, ask Ask, which string) error {
	qs, os, _ := strings.Cut(which, "-")
	q, qErr := strconv.Atoi(qs)
	o, oErr := strconv.Atoi(os)
	if qErr != nil || oErr != nil || q < 0 || q >= len(ask.Questions) || o < 0 || o >= len(ask.Questions[q].Options) {
		return errors.New("That option does not exist.")
	}
	picks := padded(ask)
	options := slices.Clone(picks[q].Options)
	switch {
	case !ask.Questions[q].Multi:
		options = []int{o}
	case slices.Contains(options, o):
		options = slices.DeleteFunc(options, func(x int) bool { return x == o })
	default:
		options = append(options, o)
		slices.Sort(options)
	}
	picks[q].Options = options
	return b.c.apps.Keep(t.Assistant, message, picks)
}

// postAsk posts the questions of an answer and follows them. The caller holds
// posting.
func (b *Bot) postAsk(t Tie, m Message) (string, error) {
	ref, shape, err := b.p.ShowAsk(t, "", m.ID, *m.Ask, "")
	if err != nil {
		return "", err
	}
	line := ""
	for _, q := range m.Ask.Questions {
		line += " " + q.Text
	}
	b.c.change(t.key(), func(t *Tie) {
		t.Asks = append(t.Asks, Shown{ID: m.ID, TS: ref, Shape: shape, Line: OneLine(line, HeadlineRunes)})
		t.Asks = t.Asks[max(0, len(t.Asks)-maxAsks):]
	})
	return ref, nil
}

// followAsks puts the questions a thread posted in place again where what
// they show changed, on either side. Questions whose answer is gone show
// they were not answered.
func (b *Bot) followAsks(t *Tie, messages []Message) {
	for _, posted := range t.Asks {
		if posted.Done || b.c.paused(t.key(), true) {
			continue
		}
		i := slices.IndexFunc(messages, func(m Message) bool { return m.ID == posted.ID })
		if i < 0 || messages[i].Ask == nil {
			if err := b.p.ShowClosed(*t, posted.TS, posted.Line, "Not answered."); err != nil {
				b.c.logf("the questions of the assistant %s could not be put in place: %v", t.Assistant, err)
				if !b.over(*t, err, true) {
					continue
				}
			}
			b.askShown(t, posted.ID, posted.Shape, true)
			continue
		}
		ask := *messages[i].Ask
		_, now, err := b.p.ShowAsk(*t, posted.TS, posted.ID, ask, posted.Shape)
		if err != nil {
			b.c.logf("the questions of the assistant %s could not be put in place: %v", t.Assistant, err)
			if b.over(*t, err, true) {
				b.askShown(t, posted.ID, posted.Shape, true)
			}
			continue
		}
		if done := ask.Answered || ask.Passed; done || now != posted.Shape {
			b.askShown(t, posted.ID, now, done)
		}
	}
}

// askShown notes the look of the questions of message, done at their end, on t
// and where its thread is stored.
func (b *Bot) askShown(t *Tie, message, now string, done bool) {
	note := func(t *Tie) {
		for i := range t.Asks {
			if t.Asks[i].ID == message {
				t.Asks[i].Shape, t.Asks[i].Done = now, done
			}
		}
	}
	note(t)
	b.c.change(t.key(), note)
}

// askOf is the post of the questions of message in a thread.
func askOf(t Tie, message string) string {
	if i := slices.IndexFunc(t.Asks, func(a Shown) bool { return a.ID == message }); i >= 0 {
		return t.Asks[i].TS
	}
	return ""
}

// tieAt is the tie of a thread of the workspace the bot is in.
func (b *Bot) tieAt(channel, thread string) (Tie, bool) {
	return b.c.find(Tie{Team: b.p.Team(), Channel: channel, Thread: thread}.key())
}

// closedWords is what a posted approval shows once it closed, by the answer
// it closed with. The note of how the action went follows in the thread.
var closedWords = map[string]string{
	"approved":  "Approved.",
	"declined":  "Declined.",
	"expired":   "Expired.",
	"withdrawn": "Withdrawn.",
}

const noLongerOpen = "No longer open."

// followApprovals posts the approvals of a thread's assistant that wait and
// shows how each posted one closed. unheard is what one shows that closed
// without a word of how, empty leaves it as it is until the word comes, which
// never does for one that closed while no connection stood. t keeps those that
// still stand.
func (b *Bot) followApprovals(t *Tie, waiting []Approval, unheard string) {
	for _, a := range waiting {
		if a.Assistant != t.Assistant || slices.ContainsFunc(t.Approvals, func(p Shown) bool { return p.ID == a.ID }) {
			continue
		}
		if b.c.paused(t.key(), false) {
			break
		}
		b.posting <- struct{}{}
		ref, err := b.p.PostApproval(*t, a)
		if err != nil {
			b.c.logf("an approval of the assistant %s could not be posted: %v", t.Assistant, err)
		}
		if err == nil || b.over(*t, err, false) {
			post := Shown{ID: a.ID, TS: ref, Line: Cut(a.What, HeadlineRunes)}
			b.c.change(t.key(), func(t *Tie) { t.Approvals = append(t.Approvals, post) })
			t.Approvals = append(t.Approvals, post)
		}
		b.posted()
	}
	for _, posted := range slices.Clone(t.Approvals) {
		if slices.ContainsFunc(waiting, func(a Approval) bool { return a.ID == posted.ID }) {
			continue
		}
		b.c.mu.Lock()
		answer, _ := b.c.closed.Get(posted.ID)
		b.c.mu.Unlock()
		words := cmp.Or(closedWords[answer], unheard)
		if words == "" && b.unheard[posted.ID] {
			words = noLongerOpen
		}
		if words == "" {
			continue
		}
		if posted.TS != "" {
			if b.c.paused(t.key(), true) {
				return
			}
			if err := b.p.ShowClosed(*t, posted.TS, posted.Line, words); err != nil {
				b.c.logf("an approval of the assistant %s could not be put in place: %v", t.Assistant, err)
				if !b.over(*t, err, true) {
					continue
				}
			}
		}
		closed := func(t *Tie) {
			t.Approvals = slices.DeleteFunc(t.Approvals, func(p Shown) bool { return p.ID == posted.ID })
		}
		closed(t)
		b.c.change(t.key(), closed)
	}
}
