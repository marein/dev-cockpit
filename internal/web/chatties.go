package web

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/chatbot"
)

// maxSlackLinkBytes bounds a pasted link, Slack's are far shorter.
const maxSlackLinkBytes = 2000

// tieLocalRefusal is what the local socket hears for a tie or an untie: a
// tie decides which chat reaches an assistant and hears what it posts, so no
// assistant ties or unties one.
func tieLocalRefusal(bot string) string {
	return "Only the user ties an assistant to " + bot + ", in the browser. Ask the user."
}

// refuseTie answers a tie or an untie the menu does not offer: one over the
// local socket, any while the bot is not wired, and one of an assistant
// that is not there.
func (s *Server) refuseTie(c *gin.Context, id, bot string, wired bool) bool {
	switch {
	case s.localCall(c):
		c.JSON(http.StatusForbidden, gin.H{"error": tieLocalRefusal(bot)})
	case !wired:
		s.renderError(c, http.StatusNotFound, "Not found", bot+" is not available here.")
	default:
		if _, err := s.assistants.Get(id); err != nil {
			s.renderError(c, http.StatusNotFound, "Not found", "That assistant does not exist.")
			return true
		}
		return false
	}
	return true
}

// assistantSlackTie ties an assistant to a Slack thread from its menu: a new
// thread in the owner's direct message with the bot, or the thread of a
// pasted link. A thread that goes to another assistant answers 409 naming
// it, and moves once a post names that one in leaves.
func (s *Server) assistantSlackTie(c *gin.Context, id string) {
	if s.refuseTie(c, id, "Slack", s.slack != nil) {
		return
	}
	link := strings.TrimSpace(c.PostForm("link"))
	var err error
	switch {
	case len(link) > maxSlackLinkBytes:
		err = errors.New("Paste the link of a Slack message or thread.")
	case link == "":
		_, err = s.slack.TieDirect(id, requestOrigin(c)+"/assistants/"+id)
	default:
		_, err = s.slack.TieLink(id, link, c.PostForm("leaves"))
	}
	var taken *chatbot.ErrTaken
	if errors.As(err, &taken) && wantsJSON(c.Request) {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "leaves": taken.Leaves, "name": taken.Name})
		return
	}
	s.assistantTied(c, id, err, "tied")
}

// assistantTelegramTie brings an assistant to a new topic in the owner's
// direct message with the Telegram bot.
func (s *Server) assistantTelegramTie(c *gin.Context, id string) {
	if s.refuseTie(c, id, "Telegram", s.telegram != nil) {
		return
	}
	s.assistantTied(c, id, s.telegram.Bring(id, requestOrigin(c)+"/assistants/"+id), "tied")
}

// assistantUntie lets an assistant's thread in a bot's chat go.
func (s *Server) assistantUntie(c *gin.Context, id, bot string, wired bool, untie func(string) error) {
	if s.refuseTie(c, id, bot, wired) {
		return
	}
	s.assistantTied(c, id, untie(id), "untied")
}

// assistantTied answers a tie or an untie, done names in its JSON answer.
func (s *Server) assistantTied(c *gin.Context, id string, err error, done string) {
	if err != nil {
		s.assistantActionError(c, id, err)
		return
	}
	s.PublishConversations()
	if wantsJSON(c.Request) {
		c.JSON(http.StatusOK, gin.H{done: true})
		return
	}
	c.Redirect(http.StatusSeeOther, "/assistants/"+id)
}
