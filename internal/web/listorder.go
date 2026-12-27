package web

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// maxAssistantOrderIDs and maxTriggerOrderIDs bound the ids of one post. The
// bound of the global triggers is higher because done and expired ones stay in
// their list.
const (
	maxAssistantOrderIDs = 512
	maxTriggerOrderIDs   = 4096
)

// takeOrder passes the ids a drag posted, the top row first, to reorder. The
// order is the same on every device, so every open list then refreshes itself.
func (s *Server) takeOrder(c *gin.Context, most int, reorder func(ids []string)) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.String(http.StatusBadRequest, "Invalid order.")
		return
	}
	if len(req.IDs) > most {
		c.String(http.StatusRequestEntityTooLarge, "Too many entries.")
		return
	}
	reorder(req.IDs)
	s.PublishConversations()
	c.Status(http.StatusNoContent)
}

func (s *Server) handleAssistantOrder(c *gin.Context) {
	s.takeOrder(c, maxAssistantOrderIDs, s.assistants.Reorder)
}

func (s *Server) handleGlobalTriggerOrder(c *gin.Context) {
	s.takeOrder(c, maxTriggerOrderIDs, s.assistants.Events().ReorderGlobal)
}
