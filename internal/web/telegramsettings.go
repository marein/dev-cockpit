package web

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/telegram"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// telegramSettingsPath is the Telegram tab of the Messengers settings.
const telegramSettingsPath = "/settings/messengers/telegram"

// The token and the owner decide who reaches the assistants from Telegram,
// so no assistant changes them.
const telegramLocalRefusal = "Only the user sets up Telegram, in the browser. Ask the user."

// SetTelegram wires the Telegram bot: its status is an event the settings
// follow.
func (s *Server) SetTelegram(bot *telegram.Service) {
	s.telegram = bot
	bot.SetOnChange(func() {
		s.bus.Publish(eventbus.Event{Type: "telegram"})
		s.setup.Check(setupMessengers)
	})
}

func (s *Server) refuseTelegram(c *gin.Context) bool {
	if s.localCall(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": telegramLocalRefusal})
		return true
	}
	if s.telegram == nil {
		s.renderDisabledBot(c, telegramSettingsPath, assistant.FromTelegram)
		return true
	}
	return false
}

func (s *Server) handleSettingsAssistantTelegram(c *gin.Context) {
	if s.refuseTelegram(c) {
		return
	}
	s.renderSettingsTelegram(c, http.StatusOK, render.SettingsAssistantTelegramData{})
}

// handleSettingsAssistantTelegramStatus is the tab's steps alone, which the
// tab pulls again on every telegram event.
func (s *Server) handleSettingsAssistantTelegramStatus(c *gin.Context) {
	if s.refuseTelegram(c) {
		return
	}
	c.Header("Cache-Control", "no-store")
	c.HTML(http.StatusOK, "settings_assistant_telegram_steps", s.telegramData(c, render.SettingsAssistantTelegramData{}))
}

func (s *Server) renderSettingsTelegram(c *gin.Context, code int, data render.SettingsAssistantTelegramData) {
	data = s.telegramData(c, data)
	data.SettingsNav = s.settingsNav("messengers")
	data.Section = "telegram"
	c.Header("Cache-Control", "no-store")
	c.HTML(code, "settings_assistant_telegram.gohtml", data)
}

// telegramData is what the tab and its pull show: how the bot stands, the
// owner as Telegram names them now, the binding link and the steps.
func (s *Server) telegramData(c *gin.Context, data render.SettingsAssistantTelegramData) render.SettingsAssistantTelegramData {
	data.Page = s.page(c, "Settings", "settings")
	st := s.telegram.Status()
	data.Telegram = render.TelegramStatus{Set: st.Set, State: st.State, Bot: st.Bot, Error: st.Error, At: st.At, NoTopics: st.NoTopics,
		Link: st.Link, LinkUntil: machineTime(st.LinkUntil)}
	if st.Set && st.Owner != "" {
		p := s.telegram.Owner(st.Owner)
		data.Telegram.Owner = &render.BotPerson{User: p.User, Name: p.Name, Handle: p.Handle}
	}
	data.Coder = render.NewBotCoder(s.telegram.Coder(), s.assistantCoderOptions(), s.unusable[s.telegram.Coder()])
	data.SetTelegramSteps()
	return data
}

// handleSettingsAssistantTelegramSave is the tab's one POST: the token, a
// check of the bot with the token set, its removal, a binding link made, the
// unbind and the coder of new assistants.
func (s *Server) handleSettingsAssistantTelegramSave(c *gin.Context) {
	if s.refuseTelegram(c) {
		return
	}
	switch c.PostForm("form") {
	case "token", "check":
		err := s.telegram.SetToken(c.PostForm("token"))
		switch {
		case errors.Is(err, telegram.ErrToken):
			s.renderSettingsTelegram(c, http.StatusBadRequest, render.SettingsAssistantTelegramData{TokenError: err.Error()})
			return
		case err != nil:
			s.renderSettingsTelegram(c, http.StatusInternalServerError, render.SettingsAssistantTelegramData{TokenError: err.Error()})
			return
		}
		flash := "Token saved."
		if c.PostForm("form") == "check" {
			flash = "Checking again."
		}
		s.redirectWithFlash(c, telegramSettingsPath, flash, "")
	case "remove":
		if err := s.telegram.RemoveToken(); err != nil {
			s.renderSettingsTelegram(c, http.StatusInternalServerError, render.SettingsAssistantTelegramData{TokenError: err.Error()})
			return
		}
		s.redirectWithFlash(c, telegramSettingsPath, "Token removed.", "")
	case "link":
		if err := s.telegram.MakeLink(); err != nil {
			s.renderSettingsTelegram(c, http.StatusConflict, render.SettingsAssistantTelegramData{OwnerError: err.Error()})
			return
		}
		s.redirectWithFlash(c, telegramSettingsPath, "Link made.", "")
	case "unbind":
		if err := s.telegram.Unbind(); err != nil {
			s.renderSettingsTelegram(c, http.StatusInternalServerError, render.SettingsAssistantTelegramData{OwnerError: err.Error()})
			return
		}
		s.redirectWithFlash(c, telegramSettingsPath, "Owner unbound.", "")
	case "coder":
		if err := s.telegram.SetCoder(c.PostForm("coder")); err != nil {
			s.renderSettingsTelegram(c, coderRefusal(err), render.SettingsAssistantTelegramData{CoderError: err.Error()})
			return
		}
		s.redirectWithFlash(c, telegramSettingsPath, "Coder saved.", "")
	default:
		s.renderError(c, http.StatusBadRequest, "Unknown action", "That action isn't available on this page.")
	}
}
