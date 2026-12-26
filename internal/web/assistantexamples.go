package web

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/web/render"
)

const assistantNewPath = "/assistants/new"

// assistantExample is an example the empty area of the assistants offers. Its
// message works on the Party page.
type assistantExample struct {
	id, icon, name, gives string
}

var assistantExamples = []assistantExample{
	{"rsvp", "mail-heart", "Add an RSVP form", "A coder adds the form to the Party page in a worktree. A second coder reviews it."},
	{"battle", "swords", "Design battle", "Three coders restyle the Party page at the same time. You pick the winner."},
	{"feature", "bulb", "Pick the next feature", "The assistant suggests five features for the Party page. You pick one and it writes the task."},
}

func assistantExampleByID(id string) (assistantExample, bool) {
	i := slices.IndexFunc(assistantExamples, func(e assistantExample) bool { return e.id == id })
	if i < 0 {
		return assistantExample{}, false
	}
	return assistantExamples[i], true
}

// assistantExampleRows are the examples as links to the choice of the coder.
func (s *Server) assistantExampleRows(c *gin.Context) []render.Example {
	if len(s.assistants.Coders()) == 0 {
		return nil
	}
	uses := s.exampleProjectNote(c.Request.Context())
	rows := make([]render.Example, 0, len(assistantExamples))
	for _, e := range assistantExamples {
		rows = append(rows, render.Example{
			Name:  e.name,
			Gives: e.gives + " " + uses,
			Icon:  e.icon,
			URL:   assistantNewPath + "?example=" + url.QueryEscape(e.id),
		})
	}
	return rows
}

// handleAssistantNewForm asks which coder the assistant of an example runs on.
// Any other call is the area's entry, because a login redirect or a backlink
// lands here after the post.
func (s *Server) handleAssistantNewForm(c *gin.Context) {
	e, ok := assistantExampleByID(c.Query("example"))
	if !ok || len(s.assistants.Coders()) == 0 {
		s.handleAssistantsEntry(c)
		return
	}
	s.renderAssistantExample(c, http.StatusOK, e, "")
}

func (s *Server) renderAssistantExample(c *gin.Context, status int, e assistantExample, refused string) {
	renderCoderPick(c, status, render.CoderPickData{
		Page:    s.page(c, e.name, "assistants"),
		Heading: e.name,
		PostURL: assistantNewPath,
		BackURL: "/assistants",
		Intro:   "The assistant runs on the coder you pick. It starts at once with this message:",
		Task:    assistant.ExampleMessage(e.id),
		Uses:    s.exampleProjectNote(c.Request.Context()),
		Fields:  map[string]string{"example": e.id},
		Verb:    "Start with",
		Wait:    "Starting the assistant…",
		Error:   refused,
		Coders:  s.assistantCoderOptions(),
	})
}

// handleAssistantExample starts the assistant of an example and leads to its
// thread. While the one it started last stands, it leads to that one.
func (s *Server) handleAssistantExample(c *gin.Context, id string) {
	e, ok := assistantExampleByID(id)
	if !ok {
		s.renderError(c, http.StatusBadRequest, "Unknown example", "Go back to the assistants and pick another example.")
		return
	}
	unsent := ""
	at, err := s.exampleAssistants.once(e.id, func(id string) string {
		if _, err := s.assistants.Get(id); err != nil {
			return ""
		}
		return "/assistants/" + id
	}, func() (string, string, error) {
		created, err := s.startAssistantExample(c, e)
		if created.ID == "" {
			return "", "", err
		}
		if err != nil {
			unsent = "The message was not sent. " + err.Error()
		}
		return "/assistants/" + created.ID, created.ID, nil
	})
	switch {
	case err == nil:
		s.createLanded(c, at, "", unsent)
	case inFormModal(c):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	default:
		s.renderAssistantExample(c, http.StatusBadRequest, e, err.Error())
	}
}

// startAssistantExample answers an assistant beside an error when it stands
// and only its message did not go out.
func (s *Server) startAssistantExample(c *gin.Context, e assistantExample) (assistant.Instance, error) {
	coderID := strings.TrimSpace(c.PostForm("coder"))
	if !s.assistantCoderInstalled(coderID) {
		return assistant.Instance{}, errors.New("This coder cannot run an assistant.")
	}
	if _, err := s.exampleProject(gitWriteContext(c)); err != nil {
		return assistant.Instance{}, err
	}
	created, _, err := s.startAssistant(assistant.Handover{CoderID: coderID, Name: e.name, Message: assistant.ExampleMessage(e.id)})
	return created, err
}
