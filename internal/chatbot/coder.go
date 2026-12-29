package chatbot

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/marein/dev-cockpit/internal/statefile"
)

// Coder is an installed coder a new assistant can run on, by its id and the
// name the page's New shows.
type Coder struct{ ID, Name string }

// Wait is a thread's first message that waits for the coder of its new
// assistant: the message ref it came as, who wrote it, the platform's record
// of it that Resume takes, and the post of the question, empty until it
// stands.
type Wait struct {
	At      string          `json:"at"`
	By      string          `json:"by"`
	Message json.RawMessage `json:"message"`
	Ask     string          `json:"ask,omitempty"`
}

// CoderQuestion heads the buttons to pick the coder of a new assistant.
const CoderQuestion = "Pick the coder for the new assistant."

var ErrCoder = errors.New("That coder is not installed.")

type coderSetting struct {
	Coder string `json:"coder"`
}

// Coder is the coder the bot's new assistants run on, empty where the bot
// asks every time.
func (c *Core) Coder() string {
	var s coderSetting
	statefile.Load(c.path("coder.json"), &s)
	return s.Coder
}

// SetCoder fixes the coder of new assistants, empty asks every time. A coder
// that is not installed is refused, unless it is the one fixed already.
func (c *Core) SetCoder(coder string) error {
	if coder != "" && coder != c.Coder() && !c.installed(coder) {
		return ErrCoder
	}
	if err := statefile.Write(c.path("coder.json"), 0o600, coderSetting{Coder: coder}); err != nil {
		c.logf("the coder could not be stored: %v", err)
		return errors.New("The coder could not be stored.")
	}
	return nil
}

func (c *Core) installed(coder string) bool {
	return slices.ContainsFunc(c.apps.Coders(), func(x Coder) bool { return x.ID == coder })
}

// startOn is the coder a new assistant runs on without a question: the fixed
// one while it is installed, else the only one installed. Where neither is,
// ask holds the coders a member picks from.
func (c *Core) startOn() (coder string, ask []Coder) {
	installed := c.apps.Coders()
	fixed := c.Coder()
	switch {
	case fixed != "" && slices.ContainsFunc(installed, func(x Coder) bool { return x.ID == fixed }):
		return fixed, nil
	case len(installed) == 1:
		return installed[0].ID, nil
	case len(installed) == 0:
		return "", nil
	}
	return "", installed
}

// coderName is what the page calls a coder.
func (c *Core) coderName(coder string) string {
	coders := c.apps.Coders()
	if i := slices.IndexFunc(coders, func(x Coder) bool { return x.ID == coder }); i >= 0 {
		return coders[i].Name
	}
	return coder
}

// hold keeps a thread's first message until a member picks the coder of its
// new assistant, in place of a tie that went to no live assistant. The
// caller holds mu, which hold lets go.
func (b *Bot) hold(t Turn, list []Tie, i int) {
	c := b.c
	held := Tie{Team: t.Team, Channel: t.Channel, Thread: t.Thread, Link: t.Link, Seen: t.At, Wait: &Wait{At: t.At, By: t.By, Message: t.Hold}}
	if t.Direct {
		held.With = t.By
	}
	if i < 0 {
		list = append(list, held)
	} else {
		list[i] = held
	}
	err := c.writeTies(threads, list)
	c.mu.Unlock()
	if err != nil {
		c.logf("the threads could not be stored: %v", err)
		b.p.Say(t.Channel, t.Thread, "The message could not be kept. Send it again.")
		return
	}
	c.logf("a message of %s waits for a member to pick its coder", t.By)
	b.Kick()
}

// waitAt is the waiting message whose question is the post ref.
func (b *Bot) waitAt(channel, ref string) (Tie, bool) {
	team := b.p.Team()
	b.c.mu.Lock()
	list, err := b.c.readTies(threads)
	b.c.mu.Unlock()
	i := slices.IndexFunc(list, func(t Tie) bool {
		return t.Wait != nil && t.Wait.Ask != "" && t.Team == team && t.Channel == channel && t.Wait.Ask == ref
	})
	if err != nil || i < 0 {
		return Tie{}, false
	}
	return list[i], true
}

// start hands a waiting message to a new assistant on the coder a member
// picked. A click on a question whose message went on already, a double
// tap too, finds none.
func (b *Bot) start(c Click) {
	t, ok := b.waitAt(c.Channel, c.Ref)
	switch {
	case !ok || t.Wait.At != c.Value:
		b.p.Note(c, "This question is no longer open.")
	case !b.c.installed(c.Option):
		b.p.Note(c, ErrCoder.Error())
	default:
		b.p.Resume(t.Wait.Message, c.Option)
	}
}

// askCoder posts the buttons to pick the coder of a waiting message, false
// when the post failed on the way and all threads wait. A thread the platform
// lost or that refuses the post lets the message go and says so there, so a
// topic opened for the message is not left without a word.
func (b *Bot) askCoder(t Tie) bool {
	coders := b.c.apps.Coders()
	if len(coders) == 0 || b.c.paused(t.key(), false) {
		return true
	}
	b.posting <- struct{}{}
	defer b.posted()
	ref, err := b.p.AskCoder(t, coders)
	if err != nil {
		fault, _ := b.p.Judge(err)
		if fault != FaultLost && fault != FaultRefused {
			b.judge(t, err)
			return b.c.paused(t.key(), false)
		}
		b.c.mu.Lock()
		if list, err := b.c.readTies(threads); err == nil {
			_ = b.c.writeTies(threads, slices.DeleteFunc(list, func(x Tie) bool { return x.key() == t.key() && x.Wait != nil }))
		}
		b.c.mu.Unlock()
		b.c.logf("a message of %s that waited for its coder is let go, the buttons to pick the coder could not be posted: %v", t.Wait.By, err)
		b.p.Say(t.Channel, t.Thread, "The buttons to pick the coder could not be posted. Send the message again.")
		return true
	}
	b.c.change(t.key(), func(x *Tie) {
		if x.Wait != nil && x.Wait.At == t.Wait.At {
			x.Wait.Ask = ref
		}
	})
	return true
}

// coderChoice is what Approve of a request in a thread picks from: nothing
// where the thread's assistant lives or the setting decides the coder.
func (b *Bot) coderChoice(q Request) []Coder {
	if t, ok := b.tieAt(q.Channel, q.Thread); ok && b.c.alive(t) {
		return nil
	}
	_, ask := b.c.startOn()
	return ask
}
