package web

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/slack"
)

// maxSlackLinkBytes bounds a pasted link, Slack's are far shorter.
const maxSlackLinkBytes = 2000

// A tie decides which Slack thread reaches an assistant and hears what it
// posts, so no assistant ties or unties one.
const slackTieLocalRefusal = "Only the user ties an assistant to Slack, in the browser. Ask the user."

// refuseSlackTie answers a tie or an untie the menu does not offer: one over
// the local socket, any while no bot is wired, and one of an assistant that
// is not there.
func (s *Server) refuseSlackTie(c *gin.Context, id string) bool {
	switch {
	case s.localCall(c):
		c.JSON(http.StatusForbidden, gin.H{"error": slackTieLocalRefusal})
	case s.slack == nil:
		s.renderError(c, http.StatusNotFound, "Not found", "Slack is not available here.")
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
	if s.refuseSlackTie(c, id) {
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
	var taken *slack.ErrTaken
	if errors.As(err, &taken) && wantsJSON(c.Request) {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "leaves": taken.Leaves, "name": taken.Name})
		return
	}
	if err != nil {
		s.assistantActionError(c, id, err)
		return
	}
	s.PublishConversations()
	if wantsJSON(c.Request) {
		c.JSON(http.StatusOK, gin.H{"tied": true})
		return
	}
	c.Redirect(http.StatusSeeOther, "/assistants/"+id)
}

// assistantSlackUntie lets an assistant's Slack thread go.
func (s *Server) assistantSlackUntie(c *gin.Context, id string) {
	if s.refuseSlackTie(c, id) {
		return
	}
	if err := s.slack.Untie(id); err != nil {
		s.assistantActionError(c, id, err)
		return
	}
	s.PublishConversations()
	if wantsJSON(c.Request) {
		c.JSON(http.StatusOK, gin.H{"untied": true})
		return
	}
	c.Redirect(http.StatusSeeOther, "/assistants/"+id)
}
