package web

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

type assistantSkillItem struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

func (s *Server) handleAssistantSkills(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	current, err := s.assistants.Get(strings.TrimSpace(c.Param("id")))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Assistant not found."})
		return
	}
	listed := s.assistantSkills(current)
	skills := make([]assistantSkillItem, 0, len(listed))
	for _, skill := range listed {
		skills = append(skills, assistantSkillItem{
			Name:        skill.Name,
			Description: skill.Description,
		})
	}
	c.JSON(http.StatusOK, gin.H{"skills": skills})
}

// assistantSkills are the skills a message to the assistant can open with.
func (s *Server) assistantSkills(current assistant.Instance) []coder.AssistantSkill {
	co := s.coderByID(current.CoderID)
	if co == nil || co.Coder() == nil || co.Coder().AssistantSkills() == nil {
		return nil
	}
	if own, ok := co.Coder().AssistantSkills().(coder.WorkspaceSkills); ok {
		return own.ListIn(s.workspace.Dir(current.ID))
	}
	return co.Coder().AssistantSkills().List()
}
