package web

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
)

// triggerRefusals are the routes a global trigger may not use, each with the
// sentence that names the way that works, empty for a request to that route it
// may send. A route it is not named for is open to it.
var triggerRefusals = map[string]func(*gin.Context) string{
	"POST /coders/new": func(c *gin.Context) string {
		if strings.TrimSpace(c.PostForm("done_when")) != "" || strings.TrimSpace(c.PostForm("then")) != "" {
			return assistant.TriggerSteersNoStart
		}
		return ""
	},
	"POST " + assistantJobsPath: func(c *gin.Context) string {
		if strings.TrimSpace(c.PostForm("form")) == "release" {
			return assistant.TriggerReleasesNoJob
		}
		return assistant.TriggerSteersNoCoder
	},
	"GET /assistants/models/resolved": refusing(assistant.TriggerHasOwnModel),
	"POST /assistants/:id": func(c *gin.Context) string {
		if strings.TrimSpace(c.PostForm("form")) == "model" {
			return assistant.TriggerHasOwnModel
		}
		return ""
	},
	"GET " + assistantTriggersPath: func(c *gin.Context) string {
		if _, zone := c.GetQuery("timezone"); zone {
			return ""
		}
		return assistant.TriggerListsGlobal
	},
	"POST " + assistantTriggersPath: func(c *gin.Context) string {
		if strings.TrimSpace(c.PostForm("form")) == "new" {
			return assistant.TriggerMakesGlobal
		}
		return ""
	},
}

func refusing(sentence string) func(*gin.Context) string {
	return func(*gin.Context) string { return sentence }
}

// refuseTrigger answers a global trigger's call it may not make, in front of
// every handler, also of those that never ask who calls.
func (s *Server) refuseTrigger(c *gin.Context) {
	refusal, listed := triggerRefusals[c.Request.Method+" "+c.FullPath()]
	if !listed || s.callingTrigger(c) == "" {
		return
	}
	if sentence := refusal(c); sentence != "" {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": sentence})
	}
}
