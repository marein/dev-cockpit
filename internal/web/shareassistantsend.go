package web

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// GuestMessage is a message a guest sent to an assistant through a link,
// named by the link's name.
type GuestMessage struct {
	Assistant string
	Message   string
	Guest     string
	Text      string
}

// SetGuestMessage hands every message a guest sends to an assistant to
// notify, which words the owner's news.
func (s *Server) SetGuestMessage(notify func(GuestMessage)) {
	s.guestMessage = notify
}

var (
	errGuestBlocked = errors.New("This assistant takes no messages right now.")
	errGuestQuote   = errors.New("A quote cannot be empty.")
)

// handleShareAssistantAction takes what a guest writes to the assistant its
// request is bound to: a message, the answers to the questions of an answer,
// a waiting message of their link taken back, the stop of an answer to
// messages of their link alone or of a compaction it started, the picks of the
// ring's menu and a compaction. A message and the answers go in the way a chat
// bot sends an invited user's: as the user's under the link's name, which
// leaves the owner's unsent words and picks alone.
func (s *Server) handleShareAssistantAction(c *gin.Context) {
	g, _ := guestOf(c)
	act, ok := map[string]func(*gin.Context, *guest) (gin.H, error){
		"message": s.guestSend,
		"answers": s.guestAnswer,
		"discard": s.guestDiscard,
		"cancel":  s.guestCancel,
		"model":   s.guestModels,
		"compact": s.guestCompact,
	}[c.PostForm("form")]
	if !ok {
		s.renderError(c, http.StatusBadRequest, "Unknown action", "That action isn't available on this page.")
		return
	}
	var answer gin.H
	err := errGuestBlocked
	if s.assistantBlockedReason(g.assistant) == "" {
		answer, err = act(c, g)
	}
	if err != nil {
		message := userFacingError(c, err)
		if wantsJSON(c.Request) {
			c.JSON(http.StatusBadRequest, gin.H{"error": message})
			return
		}
		s.renderShareAssistant(c, http.StatusBadRequest, render.GuestComposer{Text: c.PostForm("message"), Error: message})
		return
	}
	if wantsJSON(c.Request) {
		c.JSON(http.StatusOK, answer)
		return
	}
	c.Redirect(http.StatusSeeOther, guestAssistantURL(g, g.assistant.ID))
}

// guestSent answers a message a guest just sent and rings the owner's news of
// it, in the words the thread took.
func (s *Server) guestSent(g *guest, run assistant.Run, err error) (gin.H, error) {
	if err != nil {
		return nil, err
	}
	id := run.UserMessageID
	if current, err := s.assistants.Get(g.assistant.ID); err == nil && s.guestMessage != nil {
		if at := messageIndex(current.Messages, id); at >= 0 {
			s.guestMessage(GuestMessage{Assistant: current.ID, Message: id, Guest: g.share.Name, Text: current.Messages[at].Words()})
		}
	}
	return gin.H{"messageId": id}, nil
}

// guestFrom marks a message as written through the guest's link.
func guestFrom(g *guest) *assistant.From {
	return &assistant.From{Source: assistant.FromLink, Author: g.share.Name, Link: g.share.ID}
}

// handleShareAssistantUpload takes the files of a guest's next message. They
// wait apart from the assistant's files until the message goes out, and no
// address opens one before, so the answer names none.
func (s *Server) handleShareAssistantUpload(c *gin.Context) {
	g, _ := guestOf(c)
	if s.assistantBlockedReason(g.assistant) != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": errGuestBlocked.Error()})
		return
	}
	dir, err := s.assistants.LinkUploadDir(g.share.ID, g.assistant.ID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	s.takeUploads(c, dir, func(assistant.Attachment) gin.H { return gin.H{} })
}

// guestSend sends the message with its quotes and files. A quote brings its
// own words: one without takes them from the stored message, which holds
// addresses a guest's page leaves out.
func (s *Server) guestSend(c *gin.Context, g *guest) (gin.H, error) {
	quotes, err := parseQuoteInputs(c.PostForm("quotes"))
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(quotes, func(q assistant.MessageQuote) bool { return strings.TrimSpace(q.Text) == "" }) {
		return nil, errGuestQuote
	}
	quotes, refused := s.checkQuotedFiles(g.assistant.ID, g.share.ID, quotes)
	if refused {
		return nil, errQuotedFile
	}
	text, from := c.PostForm("message"), guestFrom(g)
	from.Skill = s.opensWithSkill(g.assistant, strings.TrimSpace(text))
	run, err := s.assistants.SendFromLink(g.assistant.ID, text, c.PostFormArray("attachment"), quotes, from)
	return s.guestSent(g, run, err)
}

// opensWithSkill reports whether a message opens with a skill the assistant's
// coder lists. Any other slash of a guest, a command of the coder's own like
// /clear, stays text.
func (s *Server) opensWithSkill(inst assistant.Instance, text string) bool {
	name, _, ok := assistant.ParseSlashSkill(text)
	return ok && slices.ContainsFunc(s.assistantSkills(inst), func(skill coder.AssistantSkill) bool { return skill.Name == name })
}

func (s *Server) guestAnswer(c *gin.Context, g *guest) (gin.H, error) {
	picks, err := formPicks(c)
	if err != nil {
		return nil, err
	}
	run, err := s.assistants.Answer(g.assistant.ID, c.PostForm("message_id"), picks, guestFrom(g))
	return s.guestSent(g, run, err)
}

func (s *Server) guestDiscard(c *gin.Context, g *guest) (gin.H, error) {
	return gin.H{}, s.assistants.DiscardOf(g.share.ID, g.assistant.ID, c.PostForm("message_id"))
}

func (s *Server) guestCancel(c *gin.Context, g *guest) (gin.H, error) {
	return gin.H{}, s.assistants.CancelOf(g.share.ID, g.share.Name, g.assistant.ID, c.PostForm("message_id"))
}

// guestModels stores the picks of the ring's menu for this assistant alone. A
// name the guest typed is not remembered, the coder's list is the owner's and
// every assistant picks from it.
func (s *Server) guestModels(c *gin.Context, g *guest) (gin.H, error) {
	entry, err := s.assistants.SetModels(g.assistant.ID, postedModels(c))
	if err != nil {
		return nil, err
	}
	return s.assistantModelsSaved(entry), nil
}

func (s *Server) guestCompact(_ *gin.Context, g *guest) (gin.H, error) {
	run, err := s.assistants.CompactOf(g.share.ID, g.assistant.ID)
	return gin.H{"messageId": run.MessageID}, err
}

// guestContext is the ring beside the guest's message box with its menu, the
// owner's reading of it.
func (s *Server) guestContext(inst assistant.Instance) render.GuestContext {
	return render.GuestContext{
		CoderID: inst.CoderID,
		Percent: assistantContextPercent(inst),
		Pending: inst.Context != nil && inst.Context.Pending,
		Models:  s.assistantModelsData(inst),
		Compact: s.assistantCompactData(inst, false),
	}
}
