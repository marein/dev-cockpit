package web

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/git"
	"github.com/marein/dev-cockpit/internal/project"
)

// editorBaseRequest is a pick of the base: the branch the page showed HEAD
// on, "" for a detached HEAD and absent where the page does not know it, and
// the base, empty for the suggestion.
type editorBaseRequest struct {
	Branch *string `json:"branch"`
	Base   string  `json:"base"`
}

// handleEditorGitBase picks the base the branch HEAD is on is measured
// against, the left side of the editor's compare with the working copy on the
// right since the split, the counts of the project's card and its Changes,
// on every device. An empty base takes the pick away, the suggestion stands
// again (see git.Repo.Picked). A HEAD on another branch than the page showed
// answers 409, a base git does not resolve 400 and one that shares no history
// with HEAD 409, each changing nothing. Every open page follows over the git
// event.
func (s *Server) handleEditorGitBase(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	var req editorBaseRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The request could not be read."})
		return
	}
	base := strings.TrimSpace(req.Base)
	if err := project.CheckBase(base); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	ctx := c.Request.Context()
	repo := git.New(p.Path)
	head, err := repo.HeadBranch(ctx)
	if err != nil {
		log.Printf("editor git base %s: %v", p.Path, err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "git did not answer."})
		return
	}
	if req.Branch != nil && *req.Branch != head {
		c.JSON(http.StatusConflict, gin.H{"error": "HEAD moved to another branch meanwhile, the base was not changed."})
		return
	}
	if base != "" {
		_, _, err := repo.SplitPoint(ctx, base)
		switch {
		case errors.Is(err, git.ErrRevision):
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("%q is not known to this repository.", base)})
			return
		case errors.Is(err, git.ErrNoSplit):
			c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("%q shares no history with HEAD.", base)})
			return
		case err != nil:
			c.JSON(http.StatusBadGateway, gin.H{"error": "git did not answer."})
			return
		}
	}
	if err := s.projects.PickBase(p, head, base); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	s.publishGit(p.Name, false)
	c.JSON(http.StatusOK, gin.H{"base": base})
}
