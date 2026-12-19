package slack

import (
	"errors"
	"log"
	"net/url"
	"slices"
	"strconv"

	"github.com/marein/dev-cockpit/internal/markdown"
)

// maxInvited bounds the users the owner invites.
const maxInvited = 20

// ErrNotInvited is a removal of somebody who is not invited.
var ErrNotInvited = errors.New("That user is not invited.")

// SetOwner makes a member of the bot's workspace the owner, picked in the
// settings, stored by their Slack id alone. An owner that was there before
// loses the rights, and the threads in their direct messages with the bot
// are cut loose. The users they invited keep theirs, a member who was
// invited is the owner now instead. Both hear it in one direct message.
func (s *Service) SetOwner(user string) error {
	r, err := s.connected()
	if err != nil {
		return err
	}
	if _, err := r.pickable(user); err != nil {
		return err
	}
	team := r.team()
	s.mu.Lock()
	o := s.readOwner()
	before := ""
	if o.in(team) {
		before = o.User
	}
	if before == user {
		s.mu.Unlock()
		return errors.New("That member already owns the bot.")
	}
	if before != "" {
		err = s.cutLoose([]string{before})
	}
	o.member = member{User: user, Team: team}
	o.Invited = slices.DeleteFunc(o.Invited, func(m member) bool { return m.User == user })
	if err == nil {
		err = s.writeOwner(o)
	}
	s.mu.Unlock()
	if err != nil {
		log.Printf("slack: the owner could not be stored: %v", err)
		return errors.New("The owner could not be stored.")
	}
	log.Printf("slack: %s owns the bot now", user)
	go s.changed()
	s.Kick()
	r.tell(user, "You own this bot now. A message here starts a new assistant in your cockpit, a reply in its thread goes to that assistant.")
	if before != "" {
		r.tell(before, "You no longer own this bot. Your messages to it now wait for an approval.")
	}
	return nil
}

// Invite gives a member of the bot's workspace the owner's rights, picked in
// the settings, stored by their Slack id alone. They hear it in one direct
// message that names whose cockpit they reach.
func (s *Service) Invite(user string) error {
	r, err := s.connected()
	if err != nil {
		return err
	}
	if _, err := r.pickable(user); err != nil {
		return err
	}
	team := r.team()
	s.mu.Lock()
	o := s.readOwner()
	switch {
	case !o.in(team):
		err = errors.New("Pick the owner first.")
	case user == o.User:
		err = errors.New("That member is the owner.")
	case slices.ContainsFunc(o.Invited, func(m member) bool { return m.User == user }):
		err = errors.New("That member is already invited.")
	case len(o.Invited) >= maxInvited:
		err = errors.New(strconv.Itoa(maxInvited) + " people are invited, the most there can be. Remove one first.")
	default:
		o.Invited = append(o.Invited, member{User: user, Team: team})
		if writeErr := s.writeOwner(o); writeErr != nil {
			log.Printf("slack: the invited users could not be stored: %v", writeErr)
			err = errors.New("The user could not be invited.")
		}
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	log.Printf("slack: %s acts with the bot now", user)
	go s.changed()
	r.tell(user, "You now use this bot with the rights of its owner, "+s.Names([]string{o.User})[o.User]+". A message here starts a new assistant in their cockpit, a reply in its thread goes to that assistant.")
	return nil
}

// Invited are the users the owner invited as Slack has them now, none
// while the bot has no owner in the workspace it is in.
func (s *Service) Invited() []Person {
	s.mu.Lock()
	team := ""
	if r := s.run.Load(); r != nil {
		team = r.team()
	}
	members := s.readOwner().members(team)
	s.mu.Unlock()
	var users []string
	for _, m := range members[min(1, len(members)):] {
		users = append(users, m.User)
	}
	return s.Faces(users)
}

// Remove takes an invited user's rights away at once: their messages ask a
// member first again, their clicks count no more, and the threads in their
// direct messages with the bot are cut loose. They hear it in one direct
// message.
func (s *Service) Remove(user string) error {
	s.mu.Lock()
	o := s.readOwner()
	i := slices.IndexFunc(o.Invited, func(m member) bool { return m.User == user })
	if user == "" || i < 0 {
		s.mu.Unlock()
		return ErrNotInvited
	}
	err := s.cutLoose([]string{user})
	if err == nil {
		o.Invited = slices.Delete(o.Invited, i, i+1)
		err = s.writeOwner(o)
	}
	s.mu.Unlock()
	if err != nil {
		log.Printf("slack: the invited users could not be stored: %v", err)
		return errors.New("The user could not be removed.")
	}
	log.Printf("slack: %s acts with the bot no more", user)
	go s.changed()
	s.Kick()
	if r := s.run.Load(); r != nil && o.in(r.team()) {
		r.tell(user, "You no longer use this bot with the rights of "+s.Names([]string{o.User})[o.User]+". Your messages to it now wait for an approval.")
	}
	return nil
}

// cutLoose marks the threads in the direct messages of users as cut, for
// the forwarder to close. The caller holds mu.
func (s *Service) cutLoose(users []string) error {
	if len(users) == 0 {
		return nil
	}
	list, err := s.readTies()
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
	return s.writeTies(list)
}

// tell posts one sentence of the cockpit's to a user in their direct
// message with the bot. A user it cannot reach is named in the log.
func (r *session) tell(user, words string) {
	if r.ctx.Err() != nil {
		return
	}
	var open struct {
		Channel struct {
			ID string `json:"id"`
		} `json:"channel"`
	}
	err := r.api.call(r.ctx, "conversations.open", r.tokens.Bot, url.Values{"users": {user}}, &open)
	if err == nil && !slackID(open.Channel.ID) {
		err = errors.New("Slack did not open a direct message.")
	}
	if err == nil {
		_, err = r.post(open.Channel.ID, "", piece{text: markdown.MrkdwnEscape(words)})
	}
	if err != nil {
		log.Printf("slack: %s could not be told: %v", user, err)
	}
}
