package web

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// gettingStartedKey is set once the first steps on the projects page are
// over for good: the owner hid them, or a coder and an assistant were seen. It
// sits in the settings store, so the backup carries it with the settings.
const gettingStartedKey = "getting-started"

// gettingStarted tells whether the projects page shows its first steps, and
// which of them are done. They stay until a coder and an assistant exist at
// once. The first render that sees both marks them done, so a delete later
// does not bring them back.
func (s *Server) gettingStarted() (show, coder, assistant bool) {
	if s.settings.Get(gettingStartedKey) != "" {
		return false, false, false
	}
	coder, assistant = s.hasCoder(), s.assistants != nil && len(s.assistants.List()) > 0
	if coder && assistant {
		s.settings.Set(gettingStartedKey, "done")
		return false, false, false
	}
	return true, coder, assistant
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
