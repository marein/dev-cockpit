package web

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/slack"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// slackSettingsPath is the Slack tab of the assistant settings.
const slackSettingsPath = "/settings/assistant/slack"

// The tokens, the owner and the invited users decide who reaches the
// assistants from Slack, so no assistant changes them or reads the members
// of the workspace.
const slackLocalRefusal = "Only the user sets up Slack, in the browser. Ask the user."

// SetSlack wires the Slack bot: its status is an event the settings follow.
func (s *Server) SetSlack(bot *slack.Service) {
	s.slack = bot
	bot.SetOnChange(func() { s.bus.Publish(eventbus.Event{Type: "slack"}) })
}

// refuseSlack answers a request the tab does not serve: one over the local
// socket, and any while no bot is wired.
func (s *Server) refuseSlack(c *gin.Context) bool {
	if s.localCall(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": slackLocalRefusal})
		return true
	}
	if s.slack == nil {
		s.renderError(c, http.StatusNotFound, "Not found", "Slack is not available here.")
		return true
	}
	return false
}

func (s *Server) handleSettingsAssistantSlack(c *gin.Context) {
	if s.refuseSlack(c) {
		return
	}
	s.renderSettingsSlack(c, http.StatusOK, render.SettingsAssistantSlackData{})
}

// handleSettingsAssistantSlackStatus is the tab's steps alone, which the
// tab pulls again on every slack event.
func (s *Server) handleSettingsAssistantSlackStatus(c *gin.Context) {
	if s.refuseSlack(c) {
		return
	}
	c.Header("Cache-Control", "no-store")
	c.HTML(http.StatusOK, "settings_assistant_slack_steps", s.slackData(c, render.SettingsAssistantSlackData{}))
}

func (s *Server) renderSettingsSlack(c *gin.Context, code int, data render.SettingsAssistantSlackData) {
	data = s.slackData(c, data)
	data.SettingsNav = s.settingsNav("assistant")
	data.Section = "slack"
	c.Header("Cache-Control", "no-store")
	c.HTML(code, "settings_assistant_slack.gohtml", data)
}

// slackData is what the tab and its pull show: how the bot stands, the owner
// and the invited users as Slack has them now, the manifest and the steps.
func (s *Server) slackData(c *gin.Context, data render.SettingsAssistantSlackData) render.SettingsAssistantSlackData {
	data.Page = s.page(c, "Settings", "settings")
	st := s.slack.Status()
	data.Slack = render.SlackStatus{Set: st.Set, State: st.State, Team: st.Team, Bot: st.Bot, Error: st.Error, At: st.At, Lacks: st.Lacks}
	if st.Set && st.Owner != "" {
		owner := slackPerson(s.slack.Faces([]string{st.Owner})[0])
		data.Slack.Owner = &owner
		for _, p := range s.slack.Invited() {
			data.Slack.Invited = append(data.Slack.Invited, slackPerson(p))
		}
	}
	data.Manifest = slack.Manifest()
	data.CreateLink = slack.CreateLink()
	data.Coder = render.NewBotCoder(s.slack.Coder(), s.assistantCoderOptions())
	data.SetSlackSteps()
	return data
}

func slackPerson(p slack.Person) render.BotPerson {
	return render.BotPerson{User: p.User, Name: p.Name, Real: p.Real, Handle: p.Handle, Image: p.Image}
}

// maxSlackSearchRunes bounds what a search of the workspace's members takes.
const maxSlackSearchRunes = 80

// handleSettingsAssistantSlackMembers answers the pickers of the tab: the
// members of the bot's workspace a search finds, by id, name, handle and
// picture, or why none can be read.
func (s *Server) handleSettingsAssistantSlackMembers(c *gin.Context) {
	if s.refuseSlack(c) {
		return
	}
	c.Header("Cache-Control", "no-store")
	query := []rune(c.Query("q"))
	found, err := s.slack.Search(string(query[:min(len(query), maxSlackSearchRunes)]))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"members": []gin.H{}, "failure": err.Error()})
		return
	}
	members := make([]gin.H, 0, len(found))
	for _, p := range found {
		members = append(members, gin.H{"user": p.User, "name": p.Name, "real": p.Real, "handle": p.Handle, "image": p.Image, "role": p.Role})
	}
	c.JSON(http.StatusOK, gin.H{"members": members})
}

// handleSettingsAssistantSlackSave is the tab's one POST: the tokens, a
// check of the app with the tokens set, their removal, the owner picked and
// the unbind, a user invited and removed, the coder of new assistants.
func (s *Server) handleSettingsAssistantSlackSave(c *gin.Context) {
	if s.refuseSlack(c) {
		return
	}
	switch c.PostForm("form") {
	case "tokens", "check":
		err := s.slack.SetTokens(c.PostForm("bot_token"), c.PostForm("app_token"))
		var refused *slack.ErrTokens
		if errors.As(err, &refused) {
			s.renderSettingsSlack(c, http.StatusBadRequest, render.SettingsAssistantSlackData{BotError: refused.Bot, AppError: refused.App})
			return
		}
		if err != nil {
			s.renderSettingsSlack(c, http.StatusInternalServerError, render.SettingsAssistantSlackData{BotError: err.Error()})
			return
		}
		flash := "Tokens saved."
		if c.PostForm("form") == "check" {
			flash = "Connecting again."
		}
		s.redirectWithFlash(c, slackSettingsPath, flash, "")
	case "remove":
		if err := s.slack.RemoveTokens(); err != nil {
			s.renderSettingsSlack(c, http.StatusInternalServerError, render.SettingsAssistantSlackData{BotError: err.Error()})
			return
		}
		s.redirectWithFlash(c, slackSettingsPath, "Tokens removed.", "")
	case "owner":
		if err := s.slack.SetOwner(c.PostForm("user")); err != nil {
			s.renderSettingsSlack(c, http.StatusConflict, render.SettingsAssistantSlackData{OwnerError: err.Error()})
			return
		}
		s.redirectWithFlash(c, slackSettingsPath, "Owner set.", "")
	case "unbind":
		if err := s.slack.Unbind(); err != nil {
			s.renderSettingsSlack(c, http.StatusInternalServerError, render.SettingsAssistantSlackData{OwnerError: err.Error()})
			return
		}
		s.redirectWithFlash(c, slackSettingsPath, "Owner unbound.", "")
	case "invite":
		if err := s.slack.Invite(c.PostForm("user")); err != nil {
			s.renderSettingsSlack(c, http.StatusConflict, render.SettingsAssistantSlackData{InviteError: err.Error()})
			return
		}
		s.redirectWithFlash(c, slackSettingsPath, "User invited.", "")
	case "uninvite":
		err := s.slack.Remove(c.PostForm("user"))
		switch {
		case errors.Is(err, chatbot.ErrNotInvited):
			s.renderSettingsSlack(c, http.StatusNotFound, render.SettingsAssistantSlackData{InviteError: err.Error()})
			return
		case err != nil:
			s.renderSettingsSlack(c, http.StatusInternalServerError, render.SettingsAssistantSlackData{InviteError: err.Error()})
			return
		}
		s.redirectWithFlash(c, slackSettingsPath, "User removed.", "")
	case "coder":
		if err := s.slack.SetCoder(c.PostForm("coder")); err != nil {
			s.renderSettingsSlack(c, coderRefusal(err), render.SettingsAssistantSlackData{CoderError: err.Error()})
			return
		}
		s.redirectWithFlash(c, slackSettingsPath, "Coder saved.", "")
	default:
		s.renderError(c, http.StatusBadRequest, "Unknown action", "That action isn't available on this page.")
	}
}
