package telegram

import (
	"errors"
	"log"

	"github.com/marein/dev-cockpit/internal/chatbot"
)

// Tying says whether Telegram is set up and why it ties no topic now, empty
// where it does.
func (s *Service) Tying() (set bool, why string) {
	if s == nil {
		return false, ""
	}
	st := s.Status()
	if !st.Set {
		return false, ""
	}
	return true, s.core.Why(st.State == StateConnected, st.Owner)
}

// Bring ties an assistant to a new topic in the owner's direct message,
// named after it and opened by a message that links its page. Nothing the
// assistant wrote before reaches the topic. A topic whose first message
// fails is deleted again, so no topic stands that names an assistant it
// does not reach.
func (s *Service) Bring(assistant, page string) error {
	s.tying.Lock()
	defer s.tying.Unlock()
	if _, why := s.Tying(); why != "" {
		return errors.New(why + ".")
	}
	r, o := s.run.Load(), s.core.Owner()
	switch {
	case r == nil || !o.In(r.Team()):
		return errors.New("Telegram is not connected.")
	case s.core.Tied(assistant):
		return errors.New("This assistant is already tied to a Telegram topic.")
	}
	title := s.apps.Title(assistant)
	thread, err := r.createTopic(o.User, topicName(title, nil))
	if err != nil {
		log.Printf("telegram: a topic for the assistant %s could not be opened: %v", assistant, err)
		if topicsOff(err) {
			return errors.New("No topic could be opened. Turn on Threaded Mode for this bot in BotFather.")
		}
		return errors.New("No topic could be opened. " + err.Error())
	}
	words := `This topic is tied to the assistant <a href="` + esc(page) + `">` + esc(title) + "</a>. A message here goes to it, and it posts here."
	first, err := r.send(o.User, thread, words, nil)
	if err != nil {
		log.Printf("telegram: the first message of a topic could not be posted: %v", err)
		r.dropTopic(o.User, thread)
		return errors.New("The first message could not be posted. " + err.Error())
	}
	me := r.identity()
	t := chatbot.Tie{Team: me.ID, Channel: o.User, Thread: thread, Assistant: assistant, Link: topicLink(me.Username, thread), Seen: first, With: o.User}
	if err := s.core.Tie(t, ""); err != nil {
		r.dropTopic(o.User, thread)
		return err
	}
	s.Kick()
	log.Printf("telegram: the assistant %s is tied to a new topic in the owner's direct message", assistant)
	return nil
}

// dropTopic deletes a topic the bot opened, as far as Telegram lets it.
func (r *session) dropTopic(chatID, thread string) {
	if err := r.api.call(r.ctx, "deleteForumTopic", map[string]any{"chat_id": num(chatID), "message_thread_id": num(thread)}, nil); err != nil {
		log.Printf("telegram: the topic %s could not be deleted: %v", thread, err)
	}
}

// Untie lets an assistant's topic go, with one last note there.
func (s *Service) Untie(assistant string) error {
	s.tying.Lock()
	defer s.tying.Unlock()
	words := "This topic is no longer tied to the assistant <b>" + esc(s.apps.Title(assistant)) + "</b>. A new message here starts a new assistant."
	if err := s.core.Untie(assistant, words); err != nil {
		return err
	}
	s.Kick()
	return nil
}
