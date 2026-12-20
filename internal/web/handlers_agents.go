package web

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/web/render"
)

type agentForm struct {
	AgentID      AlphaNumDashString `form:"agent_id" binding:"required"`
	Description  string             `form:"agent_description" binding:"required"`
	Instructions string             `form:"agent_instructions" binding:"required"`
}

func (s *Server) handleAgentsList(co *coder.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.HTML(http.StatusOK, "agents_list.gohtml", render.AgentsListData{
			Page:        s.page(c, s.coderTitle(co, "Agents"), "settings"),
			SettingsNav: s.coderSettingsNav("coder", co, "agents"),
			Base:        s.coderBase(co),
			Agents:      co.Coder().AgentRepository().List(),
		})
	}
}

func (s *Server) handleAgentNew(co *coder.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		a := coder.Agent{Fields: co.Coder().AgentRepository().Keys().Opened(coder.Fields{})}
		c.HTML(http.StatusOK, "agents_form.gohtml", s.agentFormData(c, co, "", a, ""))
	}
}

func (s *Server) handleAgentEdit(co *coder.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		repo := co.Coder().AgentRepository()
		a, err := repo.Find(c.Param("id"))
		if err != nil {
			s.redirectWithFlash(c, s.coderBase(co)+"/agents", "", err.Error())
			return
		}
		a.Fields = repo.Keys().Opened(a.Fields)
		c.HTML(http.StatusOK, "agents_form.gohtml", s.agentFormData(c, co, a.ID, a, ""))
	}
}

func (s *Server) agentFormData(c *gin.Context, co *coder.Manager, originalID string, a coder.Agent, refusal string) render.AgentsFormData {
	base, heading, action, submit := s.coderBase(co), "Create agent", "/agents", "Create agent"
	if originalID != "" {
		heading, action, submit = "Edit agent", "/agents/"+originalID, "Save agent"
	}
	return render.AgentsFormData{Page: s.page(c, heading, "settings"), SettingsNav: s.coderSettingsNav("coder", co, "agents"), Base: base,
		IsEdit: originalID != "", OriginalID: originalID, ID: a.ID, Description: a.Description, Instructions: a.Instructions,
		Keys: co.Coder().AgentRepository().Keys(), Fields: a.Fields, Error: refusal, FormAction: base + action, SubmitLabel: submit, Heading: heading}
}

// saveAgent answers a refusal with the form and what was typed in it.
func (s *Server) saveAgent(c *gin.Context, co *coder.Manager, originalID string) {
	var form agentForm
	err := c.ShouldBind(&form)
	typed := coder.Agent{ID: c.PostForm("agent_id"), Description: form.Description, Instructions: form.Instructions, Fields: postedFields(c)}
	if err != nil {
		err = errors.New("Please check the form and try again.")
	} else if res, saveErr := co.Coder().AgentRepository().Save(originalID, form.AgentID.String(), form.Description, form.Instructions, typed.Fields); saveErr != nil {
		err = saveErr
	} else {
		msg := "Agent \"" + res.Saved.ID + "\" saved."
		if res.Created {
			msg = "Agent \"" + res.Saved.ID + "\" created."
		}
		s.redirectWithFlash(c, s.coderBase(co)+"/agents", msg, "")
		return
	}
	c.HTML(http.StatusUnprocessableEntity, "agents_form.gohtml", s.agentFormData(c, co, originalID, typed, err.Error()))
}

func postedFields(c *gin.Context) coder.Fields {
	f := coder.Fields{Model: c.PostForm("model")}
	on := c.PostFormArray("tool_on")
	for i, name := range c.PostFormArray("tool") {
		f.Tools = append(f.Tools, coder.Tool{Name: name, On: i < len(on) && on[i] == "on"})
	}
	return f
}

func (s *Server) handleAgentCreate(co *coder.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		s.saveAgent(c, co, "")
	}
}

func (s *Server) handleAgentUpdate(co *coder.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		s.saveAgent(c, co, c.Param("id"))
	}
}

func (s *Server) handleAgentDelete(co *coder.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		target := s.coderBase(co) + "/agents"
		id := c.Param("id")
		a, err := co.Coder().AgentRepository().Delete(id)
		if err != nil {
			s.redirectWithFlash(c, target, "", err.Error())
			return
		}
		s.redirectWithFlash(c, target, "Agent \""+a.ID+"\" deleted.", "")
	}
}
