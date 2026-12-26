package web

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/restore"
	"github.com/marein/dev-cockpit/internal/shell"
	"github.com/marein/dev-cockpit/internal/web/render"
)

const (
	settingsTerminalsPath = "/settings/terminals"
	// TODO(v2.0.0): the old page of these settings and of the assistants' paste
	// threshold.
	settingsGeneralPath = "/settings/general"
)

// terminalsForm is what the page saves. An empty switch was not posted and
// keeps its stored value.
type terminalsForm struct {
	restore string
	history string
	paste   render.PasteSetting
	pasted  bool
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func (s *Server) postedTerminals(c *gin.Context) terminalsForm {
	posted := func(field string) string {
		values := c.PostFormArray(field)
		if len(values) == 0 {
			return ""
		}
		return onOff(values[len(values)-1] == "on")
	}
	form := terminalsForm{restore: posted("restore"), history: posted("history")}
	form.paste, form.pasted = coderPaste.posted(c, s.settings)
	return form
}

func (s *Server) handleSettingsTerminals(c *gin.Context) {
	s.renderSettingsTerminals(c, http.StatusOK, terminalsForm{paste: coderPaste.form(s.settings)})
}

func (s *Server) renderSettingsTerminals(c *gin.Context, code int, form terminalsForm) {
	if form.restore == "" {
		form.restore = s.settings.Get(restore.SettingKey)
	}
	if form.history == "" {
		form.history = s.settings.Get(shell.HistorySettingKey)
	}
	c.HTML(code, "settings_terminals.gohtml", render.SettingsTerminalsData{
		Page:           s.page(c, "Settings", "settings"),
		SettingsNav:    s.settingsNav("terminals"),
		RestoreEnabled: form.restore == "on",
		HistoryEnabled: form.history == "on",
		Paste:          form.paste,
	})
}

func (s *Server) handleSettingsTerminalsSave(c *gin.Context) {
	s.saveTerminals(c, s.postedTerminals(c))
}

func (s *Server) saveTerminals(c *gin.Context, form terminalsForm) {
	if form.paste.Error != "" {
		s.renderSettingsTerminals(c, http.StatusUnprocessableEntity, form)
		return
	}
	s.storeTerminals(form)
	s.redirectWithAnchoredFlash(c, settingsTerminalsPath, "settings-terminals", "Settings saved.", "")
}

// storeTerminals stores an off instead of deleting the key, so a new default
// cannot switch it on again.
func (s *Server) storeTerminals(form terminalsForm) {
	if form.restore != "" {
		s.settings.Set(restore.SettingKey, form.restore)
	}
	if form.history != "" {
		s.settings.Set(shell.HistorySettingKey, form.history)
	}
	if form.pasted {
		coderPaste.store(s.settings, form.paste)
	}
}

// handleSettingsGeneralSave saves the forms of a page loaded before General was
// split. They post nothing for an unticked Restore or Shell history, so one the
// form had and did not post is off. The settings are on two pages now, a refused
// number stops only those of its own page.
// TODO(v2.0.0): drop together with the old page.
func (s *Server) handleSettingsGeneralSave(c *gin.Context) {
	ticked := func(field string) string { return onOff(c.PostForm(field) == "on") }
	form := terminalsForm{paste: coderPaste.form(s.settings)}
	switch c.PostForm("form") {
	case "general":
		form = s.postedTerminals(c)
		form.restore, form.history = ticked("restore"), ticked("history")
	case "shell-history":
		form.history = ticked("history")
	case "":
		form.restore = ticked("restore")
	}
	paste, pasted := assistantPaste.posted(c, s.settings)
	if paste.Error != "" && form.paste.Error == "" {
		s.storeTerminals(form)
		s.renderSettingsAssistantThread(c, http.StatusUnprocessableEntity, paste)
		return
	}
	if pasted && paste.Error == "" {
		assistantPaste.store(s.settings, paste)
	}
	s.saveTerminals(c, form)
}
