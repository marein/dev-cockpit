package chatbot

import (
	"errors"
	"slices"
	"strconv"

	"github.com/marein/dev-cockpit/internal/statefile"
)

const maxInvited = 20

var ErrNotInvited = errors.New("That user is not invited.")

// ErrTaken is a thread the assistant Leaves answers in, Name its title,
// Thread the platform's word for it.
type ErrTaken struct{ Leaves, Name, Thread string }

func (e *ErrTaken) Error() string {
	return "That " + e.Thread + " is tied to the assistant " + e.Name + "."
}

// Tie stores t, in place of the tie of its thread where that went to the
// assistant leaves, which is let go. Nothing the assistant wrote before the
// tie reaches the thread: what follows the last message that is whole does.
func (c *Core) Tie(t Tie, leaves string) error {
	if thread, ok := c.apps.Read(t.Assistant); ok {
		for _, m := range thread.Messages {
			if !m.Settled {
				break
			}
			t.Sent, t.SentAt = m.ID, m.At
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	list, i, err := c.taken(t, leaves)
	if err != nil {
		return err
	}
	var gone []Tie
	if i >= 0 {
		gone = append(gone, list[i])
		list = slices.Delete(list, i, i+1)
	}
	if err := c.letGo(append(list, t), gone); err != nil {
		return errors.New("The " + c.name + " " + c.thread + " could not be tied.")
	}
	return nil
}

// Free says the thread of t may be tied, moved where it goes to leaves.
func (c *Core) Free(t Tie, leaves string) (moved bool, err error) {
	c.mu.Lock()
	list, i, err := c.taken(t, leaves)
	c.mu.Unlock()
	return err == nil && i >= 0 && c.alive(list[i]), err
}

// taken finds the tie of t's thread, ErrTaken where it goes to a live
// assistant other than leaves. The caller holds mu.
func (c *Core) taken(t Tie, leaves string) ([]Tie, int, error) {
	list, err := c.readTies(threads)
	if err != nil {
		c.logf("the threads could not be read: %v", err)
		return nil, -1, errors.New("The " + c.name + " " + c.thread + "s could not be read.")
	}
	i := slices.IndexFunc(list, func(x Tie) bool { return x.key() == t.key() })
	if i >= 0 && c.alive(list[i]) && list[i].Assistant != leaves {
		return nil, -1, &ErrTaken{Leaves: list[i].Assistant, Name: c.apps.Title(list[i].Assistant), Thread: c.thread}
	}
	return list, i, nil
}

// Untie lets an assistant's thread go as a delete does, with note as the
// thread's last message.
func (c *Core) Untie(assistant, note string) error {
	failed := errors.New("The " + c.name + " " + c.thread + " could not be untied.")
	c.mu.Lock()
	defer c.mu.Unlock()
	list, err := c.readTies(threads)
	if err != nil {
		c.logf("the threads could not be read: %v", err)
		return failed
	}
	var gone []Tie
	list = slices.DeleteFunc(list, func(t Tie) bool {
		if t.Assistant != assistant || t.Cut {
			return false
		}
		t.Note = note
		gone = append(gone, t)
		return true
	})
	if len(gone) == 0 {
		return errors.New("This assistant is not tied to a " + c.name + " " + c.thread + ".")
	}
	if err := c.letGo(list, gone); err != nil {
		return failed
	}
	c.logf("the assistant %s is untied from its %s %s", assistant, c.name, c.thread)
	return nil
}

// dropNotes takes the last note of every thread that had another tie since,
// the note tells its reader to do what they did. list are the ties, leaving
// the untied ones in their order. The caller holds mu.
func (c *Core) dropNotes(leaving, list []Tie) {
	dropped := false
	for i, t := range leaving {
		if t.Note != "" && hasTie(slices.Concat(leaving[i+1:], list), t.key()) {
			leaving[i].Note, dropped = "", true
		}
	}
	if !dropped {
		return
	}
	if err := c.writeTies(untied, leaving); err != nil {
		c.logf("the untied threads could not be stored: %v", err)
	}
}

// goesOn says the thread key has a tie again. open says a message there may
// still make one.
func (c *Core) goesOn(key string) (tied, open bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	list, err := c.readTies(threads)
	return hasTie(list, key), err != nil || c.hearing[key] > 0
}

func hasTie(list []Tie, key string) bool {
	return slices.ContainsFunc(list, func(t Tie) bool { return t.key() == key })
}

// letGo writes list and hands the ties gone to the forwarder to close. The
// caller holds mu.
func (c *Core) letGo(list, gone []Tie) error {
	if len(gone) > 0 {
		was, err := c.readTies(untied)
		if err == nil {
			err = c.writeTies(untied, append(was, gone...))
		}
		if err != nil {
			c.logf("the untied threads could not be stored: %v", err)
			return err
		}
	}
	if err := c.writeTies(threads, list); err != nil {
		c.logf("the threads could not be stored: %v", err)
		return err
	}
	return nil
}

// Why says why a bot that is set up ties no thread now, empty where it does.
func (c *Core) Why(connected bool, owner string) string {
	switch {
	case !connected:
		return c.name + " is not connected"
	case owner == "":
		return c.name + " has no owner"
	}
	return ""
}

func (c *Core) Tied(assistant string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	list, _ := c.readTies(threads)
	return slices.ContainsFunc(list, func(t Tie) bool { return t.Assistant == assistant && !t.Cut })
}

// alive says a tie still goes to an assistant that lives.
func (c *Core) alive(t Tie) bool {
	_, ok := c.apps.Stamps()[t.Assistant]
	return ok && !t.Cut
}

// Links names the thread of every assistant tied to one.
func (c *Core) Links() map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	list, _ := c.readTies(threads)
	links := map[string]string{}
	for _, t := range list {
		if t.Link != "" && !t.Cut && t.Wait == nil {
			links[t.Assistant] = t.Link
		}
	}
	return links
}

// cutLoose marks the threads in the direct messages of users as cut, for
// the forwarder to close. The caller holds mu.
func (c *Core) cutLoose(users []string) error {
	if len(users) == 0 {
		return nil
	}
	list, err := c.readTies(threads)
	if err != nil {
		return err
	}
	cut := false
	for i := range list {
		if list[i].With != "" && slices.Contains(users, list[i].With) {
			list[i].Cut, cut = true, true
		}
	}
	if !cut {
		return nil
	}
	return c.writeTies(threads, list)
}

// SetOwner makes user the owner and answers the owner before, whose direct
// message threads are cut loose. The users they invited keep their rights.
func (c *Core) SetOwner(user, team string) (string, error) {
	c.mu.Lock()
	o := c.Owner()
	before := ""
	if o.In(team) {
		before = o.User
	}
	if before == user {
		c.mu.Unlock()
		return "", errors.New("That member already owns the bot.")
	}
	var err error
	if before != "" {
		err = c.cutLoose([]string{before})
	}
	o.Member = Member{User: user, Team: team}
	o.Invited = slices.DeleteFunc(o.Invited, func(m Member) bool { return m.User == user })
	if err == nil {
		err = c.writeOwner(o)
	}
	c.mu.Unlock()
	if err != nil {
		c.logf("the owner could not be stored: %v", err)
		return "", errors.New("The owner could not be stored.")
	}
	c.logf("%s owns the bot now", user)
	return before, nil
}

// Invite gives a user the owner's rights.
func (c *Core) Invite(user, team string) (Owner, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	o := c.Owner()
	switch {
	case !o.In(team):
		return o, errors.New("Pick the owner first.")
	case user == o.User:
		return o, errors.New("That member is the owner.")
	case slices.ContainsFunc(o.Invited, func(m Member) bool { return m.User == user }):
		return o, errors.New("That member is already invited.")
	case len(o.Invited) >= maxInvited:
		return o, errors.New(strconv.Itoa(maxInvited) + " people are invited, the most there can be. Remove one first.")
	}
	o.Invited = append(o.Invited, Member{User: user, Team: team})
	if err := c.writeOwner(o); err != nil {
		c.logf("the invited users could not be stored: %v", err)
		return o, errors.New("The user could not be invited.")
	}
	c.logf("%s acts with the bot now", user)
	return o, nil
}

// Remove takes an invited user's rights away, their direct message threads
// are cut loose.
func (c *Core) Remove(user string) (Owner, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	o := c.Owner()
	i := slices.IndexFunc(o.Invited, func(m Member) bool { return m.User == user })
	if user == "" || i < 0 {
		return o, ErrNotInvited
	}
	err := c.cutLoose([]string{user})
	if err == nil {
		o.Invited = slices.Delete(o.Invited, i, i+1)
		err = c.writeOwner(o)
	}
	if err != nil {
		c.logf("the invited users could not be stored: %v", err)
		return o, errors.New("The user could not be removed.")
	}
	c.logf("%s acts with the bot no more", user)
	return o, nil
}

// Unbind forgets the owner and the users they invited, whose direct message
// threads are cut loose, and answers them.
func (c *Core) Unbind() (Owner, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	o := c.Owner()
	users := []string{o.User}
	for _, m := range o.Invited {
		users = append(users, m.User)
	}
	err := c.cutLoose(users)
	if err == nil {
		err = statefile.Remove(c.path("owner.json"))
	}
	if err != nil {
		c.logf("the owner could not be removed: %v", err)
		return o, errors.New("The owner could not be removed.")
	}
	return o, nil
}
