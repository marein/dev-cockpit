package web

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/git"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// projectExampleRows are the examples while there is no project.
func (s *Server) projectExampleRows(c *gin.Context, projects []project.Project) []render.Example {
	if len(projects) > 0 {
		return nil
	}
	return []render.Example{{
		Name:  "Party page",
		Gives: "A party invitation with a countdown. Runs with Docker Compose. " + s.exampleProjectNote(c.Request.Context()),
		Icon:  "confetti",
		URL:   "/projects/new",
		Post:  map[string]string{"csrf_token": s.csrfToken(c)},
	}}
}

// handleProjectExample makes the project of the example.
func (s *Server) handleProjectExample(c *gin.Context) {
	p, err := s.exampleProject(gitWriteContext(c))
	if err != nil {
		s.renderProjects(c, http.StatusBadRequest, err.Error())
		return
	}
	s.redirectWithFlash(c, "/projects#project-"+p.Name, "", "")
}

// exampleCommitMessage is the first commit of a project made from an example,
// and what tells such a project from another one of the same name.
const exampleCommitMessage = "Start from an example"

// exampleProject answers the project every example works on, the Party page. It
// reuses the one there is and makes it otherwise. Anything else of that name is
// refused and stays untouched.
func (s *Server) exampleProject(ctx context.Context) (project.Project, error) {
	if s.deletes.view([]project.Project{{Name: project.PartyPage}})[project.PartyPage].Running {
		return project.Project{}, fmt.Errorf("The project %q is being deleted. Try again once that is done.", project.PartyPage)
	}
	p, made, err := s.projects.ExampleProject(beganAsExample(ctx), commitExample(ctx))
	if err != nil {
		return project.Project{}, err
	}
	if made {
		s.publishProjects()
	}
	return p, nil
}

// exampleProjectNote says before what exampleProject is about to do.
func (s *Server) exampleProjectNote(ctx context.Context) string {
	there, err := s.projects.HasExample(beganAsExample(ctx))
	switch {
	case err != nil:
		return err.Error()
	case there:
		return "Uses the project " + project.PartyPage + "."
	}
	return "Creates the project " + project.PartyPage + "."
}

func beganAsExample(ctx context.Context) func(dir string) bool {
	return func(dir string) bool { return git.New(dir).BeganWith(ctx, exampleCommitMessage) }
}

// commitExample makes an example's directory a Git repository with one commit,
// so a worktree can start from it. Without git on the host it stays a plain
// directory.
func commitExample(ctx context.Context) func(dir string) error {
	return func(dir string) error {
		repo := git.New(dir)
		if !repo.Works(ctx) {
			return nil
		}
		return repo.InitCommitted(ctx, exampleCommitMessage)
	}
}
