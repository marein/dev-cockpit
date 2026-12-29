package web

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/marein/dev-cockpit/internal/web/render"
)

// gettingStartedKey is set once the first steps on the projects page are
// over for good: the owner hid them, or a coder and an assistant were seen. It
// sits in the settings store, so the backup carries it with the settings.
const gettingStartedKey = "getting-started"

// gettingStarted tells whether the projects page shows its first steps, and
// which of them are done. They stay until a coder and an assistant exist at
// once. The first render that sees both marks them done, so a delete later
// does not bring them back.
func (s *Server) gettingStarted() render.GettingStarted {
	if s.settings.Get(gettingStartedKey) != "" {
		return render.GettingStarted{}
	}
	coder, assistant := s.hasCoder(), s.assistants != nil && len(s.assistants.List()) > 0
	if coder && assistant {
		s.settings.Set(gettingStartedKey, "done")
		return render.GettingStarted{}
	}
	return render.GettingStarted{
		FirstSteps:       true,
		CoderStarted:     coder,
		AssistantStarted: assistant,
		UsesDefaultLogin: s.cfg.UsesDefaultPassword() || s.cfg.UsesDefaultCookieKey(),
	}
}

func (s *Server) hasCoder() bool {
	for i := range s.coders {
		snap := s.coders[i].Snapshot()
		if len(snap.Running) > 0 || len(snap.Inactive) > 0 {
			return true
		}
	}
	return false
}

func (s *Server) handleGettingStartedHide(c *gin.Context) {
	s.settings.Set(gettingStartedKey, "hidden")
	c.Redirect(http.StatusSeeOther, "/projects")
}
