package assistant

import (
	"errors"
	"slices"
)

// What a guest of a shared link may do to the messages and the compactions of
// their own link. The link's id says which those are, two links can carry one
// name.

// Through reports whether the message came through the shared link of that id.
func (m Message) Through(link string) bool {
	return link != "" && m.From != nil && m.From.Link == link
}

// DiscardOf is Discard for the guest of a link.
func (s *Service) DiscardOf(link, instanceID, messageID string) error {
	return s.discard(instanceID, messageID, func(m Message) error {
		if !m.Through(link) {
			return errors.New("You can only take back your own messages.")
		}
		return nil
	})
}

// CancelOf is Cancel for the guest of a link. It stops the running answer
// messageID when every message it answers came through the link, and the
// running compaction messageID when the link started it. by is the name the
// stop is told under.
func (s *Service) CancelOf(link, by, id, messageID string) error {
	s.mu.Lock()
	a, theirs := s.ofLinkLocked(link, id)
	switch {
	case a == nil || a.rec.MessageID != messageID:
		s.mu.Unlock()
		return errors.New("This answer is no longer being written.")
	case !theirs && a.rec.Kind == RunCompact:
		s.mu.Unlock()
		return errors.New("You can only stop a compaction you started.")
	case !theirs:
		s.mu.Unlock()
		return errors.New("You can only stop an answer to your own messages.")
	}
	return s.cancelAndUnlock(a, fitName(by))
}

// StoppableBy names the answer or the compaction CancelOf stops for the link
// right now, empty for none.
func (s *Service) StoppableBy(link, id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a, theirs := s.ofLinkLocked(link, id); theirs {
		return a.rec.MessageID
	}
	return ""
}

// ofLinkLocked is what holds the chat's place in one instance, an answer being
// written or a compaction, and whether the link may stop it.
func (s *Service) ofLinkLocked(link, id string) (*activeRun, bool) {
	if a := s.chatRunLocked(id); a != nil && a.rec.Kind == RunCompact {
		return a, link != "" && a.rec.Link == link
	}
	a, asked := s.answeringLocked(id)
	return a, a != nil && allThrough(asked, link)
}

func allThrough(messages []Message, link string) bool {
	return len(messages) > 0 && !slices.ContainsFunc(messages, func(m Message) bool { return !m.Through(link) })
}

// answeringLocked is the turn that writes an answer in one instance and the
// messages of the user it answers: the ones between that answer and the one
// before it. A compaction answers nothing.
func (s *Service) answeringLocked(id string) (*activeRun, []Message) {
	a := s.chatRunLocked(id)
	if a == nil || a.rec.Kind != RunChat {
		return nil, nil
	}
	c, ok := s.store.Load(id)
	if !ok {
		return nil, nil
	}
	at := slices.IndexFunc(c.Messages, func(m Message) bool { return m.ID == a.rec.MessageID })
	if at < 0 || c.Messages[at].State != StateStreaming {
		return nil, nil
	}
	var asked []Message
	for i := at - 1; i >= 0; i-- {
		m := c.Messages[i]
		if m.Role == RoleAssistant && !m.Auto {
			break
		}
		if m.Role == RoleUser {
			asked = append(asked, m)
		}
	}
	return a, asked
}
