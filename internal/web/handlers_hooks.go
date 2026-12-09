package web

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/web/render"
)

const hooksSection = "hooks"

func coderHasHooks(co *coder.Manager) bool { return coder.HookRepositoryOf(co.Coder()) != nil }

const managedHookNote = "This hook is managed by the cockpit: it is added to every claude the cockpit starts and cannot be edited or deleted here."

const pluginHookNote = "This hook comes from a plugin and cannot be edited or deleted here."

const otherHookNote = "Only command hooks of a listed event can be edited here."

// A hook runs a command in every claude session, so adding or changing one
// is the user's act, never an assistant's.
const hooksLocalRefusal = "Hooks are the user's to configure, in the browser. Ask the user."

func readOnlyNote(h coder.Hook) string {
	switch {
	case h.Managed:
		return managedHookNote
	case h.Plugin != "":
		return pluginHookNote
	case !h.Editable:
		return otherHookNote
	}
	return ""
}

func (s *Server) handleHooksList(co *coder.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		hooks, err := coder.HookRepositoryOf(co.Coder()).List()
		data := render.HooksListData{
			Page:        s.page(c, s.coderTitle(co, "Hooks"), "settings"),
			SettingsNav: s.coderSettingsNav("coder", co, hooksSection),
			Base:        s.coderBase(co),
			HookSources: render.GroupHooksBySource(hooks),
			ManagedNote: managedHookNote,
		}
		if err != nil {
			data.ReadError = "~/.claude/settings.json cannot be read, its hooks are not listed: " + err.Error()
		}
		c.HTML(http.StatusOK, "hooks_list.gohtml", data)
	}
}

func (s *Server) handleHookNew(co *coder.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.HTML(http.StatusOK, "hooks_form.gohtml", s.hookForm(c, co, coder.Hook{}, coder.HookInput{Event: "PreToolUse"}))
	}
}

func (s *Server) handleHook(co *coder.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		h, ok := s.findHook(c, co)
		if !ok {
			return
		}
		data := s.hookForm(c, co, h, hookInputOf(h))
		data.Note = readOnlyNote(h)
		data.Heading = "Hook"
		data.Page = s.page(c, data.Heading, "settings")
		c.HTML(http.StatusOK, "hook_view.gohtml", data)
	}
}

func (s *Server) handleHookEdit(co *coder.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		h, ok := s.findHook(c, co)
		if !ok {
			return
		}
		if note := readOnlyNote(h); note != "" {
			s.redirectWithFlash(c, s.coderBase(co)+"/hooks", "", note)
			return
		}
		c.HTML(http.StatusOK, "hooks_form.gohtml", s.hookForm(c, co, h, hookInputOf(h)))
	}
}

func (s *Server) handleHookCreate(co *coder.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		s.saveHook(c, co, coder.Hook{}, "Hook created.", func(in coder.HookInput) error {
			_, err := coder.HookRepositoryOf(co.Coder()).Create(in)
			return err
		})
	}
}

func (s *Server) handleHookUpdate(co *coder.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		h, ok := s.findHook(c, co)
		if !ok {
			return
		}
		s.saveHook(c, co, h, "Hook saved.", func(in coder.HookInput) error {
			_, err := coder.HookRepositoryOf(co.Coder()).Update(h.ID, in)
			return err
		})
	}
}

func (s *Server) handleHookDelete(co *coder.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		if s.localCall(c) {
			c.JSON(http.StatusForbidden, gin.H{"error": hooksLocalRefusal})
			return
		}
		target := s.coderBase(co) + "/hooks"
		_, err := coder.HookRepositoryOf(co.Coder()).Delete(c.Param("id"))
		if err != nil {
			s.redirectWithFlash(c, target, "", s.hookRefusal(co, c.Param("id"), err))
			return
		}
		s.redirectWithFlash(c, target, "Hook deleted.", "")
	}
}

func (s *Server) saveHook(c *gin.Context, co *coder.Manager, h coder.Hook, done string, save func(coder.HookInput) error) {
	if s.localCall(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": hooksLocalRefusal})
		return
	}
	in := coder.HookInput{
		Event:         c.PostForm("event"),
		Matcher:       c.PostForm("matcher"),
		Command:       c.PostForm("command"),
		Timeout:       c.PostForm("timeout"),
		StatusMessage: c.PostForm("status_message"),
	}
	err := save(in)
	if err == nil {
		s.redirectWithFlash(c, s.coderBase(co)+"/hooks", done, "")
		return
	}
	if errors.Is(err, coder.ErrHookNotFound) || errors.Is(err, coder.ErrHookReadOnly) {
		s.redirectWithFlash(c, s.coderBase(co)+"/hooks", "", s.hookRefusal(co, h.ID, err))
		return
	}
	data := s.hookForm(c, co, h, in)
	var field *coder.HookFieldError
	if errors.As(err, &field) {
		data.Errors = map[string]string{field.Field: field.Message}
		c.HTML(http.StatusUnprocessableEntity, "hooks_form.gohtml", data)
		return
	}
	data.Page.Flash = render.Flash{Message: err.Error(), Level: "error"}
	c.HTML(http.StatusConflict, "hooks_form.gohtml", data)
}

func (s *Server) hookRefusal(co *coder.Manager, id string, err error) string {
	if errors.Is(err, coder.ErrHookReadOnly) {
		if h, findErr := coder.HookRepositoryOf(co.Coder()).Find(id); findErr == nil {
			return readOnlyNote(h)
		}
	}
	return err.Error()
}

func (s *Server) findHook(c *gin.Context, co *coder.Manager) (coder.Hook, bool) {
	h, err := coder.HookRepositoryOf(co.Coder()).Find(c.Param("id"))
	if err != nil {
		s.redirectWithFlash(c, s.coderBase(co)+"/hooks", "", err.Error())
		return coder.Hook{}, false
	}
	return h, true
}

func hookInputOf(h coder.Hook) coder.HookInput {
	in := coder.HookInput{Event: h.Event, Matcher: h.Matcher, Command: h.Command, StatusMessage: h.StatusMessage}
	if h.Timeout > 0 {
		in.Timeout = strconv.Itoa(h.Timeout)
	}
	return in
}

func (s *Server) hookForm(c *gin.Context, co *coder.Manager, h coder.Hook, in coder.HookInput) render.HookFormData {
	repo := coder.HookRepositoryOf(co.Coder())
	base := s.coderBase(co)
	data := render.HookFormData{
		SettingsNav: s.coderSettingsNav("coder", co, hooksSection),
		Base:        base,
		Hook:        h,
		Input:       in,
		Events:      repo.Events(),
		FormAction:  base + "/hooks",
		SubmitLabel: "Create hook",
		Heading:     "Create hook",
	}
	if h.ID != "" {
		data.Scripts = repo.Scripts(h.ID)
		data.FormAction = base + "/hooks/" + h.ID
		data.SubmitLabel = "Save hook"
		data.Heading = "Edit hook"
	}
	data.Page = s.page(c, data.Heading, "settings")
	return data
}
