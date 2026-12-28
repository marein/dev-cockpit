package web

import (
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/share"
)

// sweepTrust drops the answers for projects removed outside the cockpit and
// those of links that ended or no longer open what the answer is for. It only
// keeps the file tidy. An empty projects directory may not be mounted yet, so no
// project counts as removed then.
func (s *Server) sweepTrust() {
	links, whole := s.shares.ListWhole()
	mounted := len(s.projects.SelectablePaths()) > 0
	s.trust.Tidy(func(guest, key string) bool {
		if guest != "" && whole && !slices.ContainsFunc(links, func(sh share.Share) bool { return sh.ID == guest && linkOpens(sh, key) }) {
			return false
		}
		if !mounted || strings.Contains(key, "/") {
			return true
		}
		_, err := s.projects.FindByName(key)
		return !errors.Is(err, project.ErrMissing)
	})
}

// linkOpens answers whether the editor root with that key is on the link.
func linkOpens(sh share.Share, key string) bool {
	return slices.ContainsFunc(sh.Resources, func(r share.Resource) bool {
		return key == r.Target || key == assistantKind.workspaceKey(r.Target)
	})
}

// trustingGuest is the id of the link whose guest answers in a request, "" for the
// owner.
func trustingGuest(c *gin.Context) string {
	if g, ok := guestOf(c); ok {
		return g.share.ID
	}
	return ""
}

func (s *Server) handleTrust(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"trusted": s.trust.Has(trustingGuest(c), root.Key)})
}

// handleTrustSave takes the yes from a browser alone, otherwise an assistant
// could trust its own files.
func (s *Server) handleTrustSave(c *gin.Context) {
	if s.localCall(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Only the user gives trust, in the browser. Ask the user."})
		return
	}
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	added, err := s.trust.Give(trustingGuest(c), root.Key)
	if err != nil {
		log.Printf("trust: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "The answer could not be saved."})
		return
	}
	if added {
		s.bus.Publish(root.event("trust", nil))
	}
	c.JSON(http.StatusOK, gin.H{"trusted": true})
}

func bareTrustEvent() eventbus.Event {
	return eventbus.Event{Type: "trust", Data: map[string]any{"project": ""}}
}
