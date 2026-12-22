package web

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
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
	co := s.coderByID(current.CoderID)
	if co == nil || co.Coder() == nil || co.Coder().AssistantSkills() == nil {
		c.JSON(http.StatusOK, gin.H{"skills": []assistantSkillItem{}})
		return
	}
	var listed []coder.AssistantSkill
	if own, ok := co.Coder().AssistantSkills().(coder.WorkspaceSkills); ok {
		listed = own.ListIn(s.workspace.Dir(current.ID))
	} else {
		listed = co.Coder().AssistantSkills().List()
	}
	skills := make([]assistantSkillItem, 0, len(listed))
	for _, skill := range listed {
		skills = append(skills, assistantSkillItem{
			Name:        skill.Name,
			Description: skill.Description,
		})
	}
	c.JSON(http.StatusOK, gin.H{"skills": skills})
}
