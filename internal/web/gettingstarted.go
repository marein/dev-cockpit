package web

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/marein/dev-cockpit/internal/web/render"
)

// gettingStartedKey is set once the first steps on the projects page are
// over for good: the owner hid them, or an assistant was seen. It sits in the
// settings store, so the backup carries it with the settings.
const gettingStartedKey = "getting-started"

// gettingStarted tells whether the projects page shows its first steps. They
// stay until an assistant exists. The first render that sees one marks them
// done, so a delete later does not bring them back.
func (s *Server) gettingStarted() render.GettingStarted {
	if s.settings.Get(gettingStartedKey) != "" {
		return render.GettingStarted{}
	}
	if s.assistants != nil && len(s.assistants.List()) > 0 {
		s.settings.Set(gettingStartedKey, "done")
		return render.GettingStarted{}
	}
	return render.GettingStarted{
		FirstSteps:       true,
		UsesDefaultLogin: s.cfg.UsesDefaultPassword() || s.cfg.UsesDefaultCookieKey(),
	}
}

func (s *Server) handleGettingStartedHide(c *gin.Context) {
	s.settings.Set(gettingStartedKey, "hidden")
	c.Redirect(http.StatusSeeOther, "/projects")
}
