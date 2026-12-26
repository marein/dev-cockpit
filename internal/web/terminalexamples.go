package web

import (
	"errors"
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/docker"
	"github.com/marein/dev-cockpit/internal/web/render"
)

const terminalNewPath = "/terminals/new"

// The examples of the empty terminals area. Both work on the Party page.
const (
	confettiExample = "confetti"
	crashExample    = "crash"
)

const confettiName = "Add confetti"

// Compose 5.4 hangs on Ctrl+C while it draws its moving progress. ab runs in the
// page's network, because the page's port on the host is a random one and the
// Docker host may be another machine.
const crashLine = "docker compose --progress plain up -d --wait && docker run --rm -it --network container:$(docker compose ps -q web) httpd:2-alpine ab -n 10000 -c 100 http://127.0.0.1/"

// offerTerminalExamples puts the examples on a page of the owner while no
// terminal runs. Without a coder only the shell's is left.
func (s *Server) offerTerminalExamples(c *gin.Context, page *render.Page) {
	if len(page.QuickNav.Strip) > 0 {
		return
	}
	uses := s.exampleProjectNote(c.Request.Context())
	if len(s.coders) > 0 {
		page.TerminalExamples = append(page.TerminalExamples, render.Example{
			Name:  confettiName,
			Gives: "A coder adds a confetti button to the Party page. " + uses,
			Icon:  "confetti",
			URL:   terminalNewPath + "?example=" + confettiExample,
		})
	}
	page.TerminalExamples = append(page.TerminalExamples, render.Example{
		Name:  "Crash the party",
		Gives: "A shell sends 10,000 guests to the Party page with ab. " + uses,
		Icon:  "bolt",
		URL:   terminalNewPath,
		Post:  map[string]string{"csrf_token": page.CSRFToken, "example": crashExample},
	})
}

// renderEmptyTerminals answers the area with nothing in it, refused is why an
// example did not start.
func (s *Server) renderEmptyTerminals(c *gin.Context, status int, refused string) {
	page := s.page(c, "Terminals", "terminals")
	page.HasTabStrip = true
	if refused != "" {
		page.Flash = render.Flash{Message: refused, Level: "error"}
	}
	s.offerTerminalExamples(c, &page)
	c.HTML(status, "terminals_empty.gohtml", page)
}

// handleTerminalNewForm asks which coder an example runs on. Any other call is
// the area's entry, because a login redirect or a backlink lands here after the
// post.
func (s *Server) handleTerminalNewForm(c *gin.Context) {
	if c.Query("example") != confettiExample || len(s.coders) == 0 {
		s.handleTerminalsEntry(c)
		return
	}
	s.renderConfettiChoice(c, http.StatusOK, "")
}

func (s *Server) renderConfettiChoice(c *gin.Context, status int, refused string) {
	coders := make([]render.AssistantCoderOption, 0, len(s.coders))
	for _, co := range s.coders {
		coders = append(coders, render.AssistantCoderOption{ID: co.ID(), Label: render.CoderLabel(co.ID())})
	}
	renderCoderPick(c, status, render.CoderPickData{
		Page:    s.page(c, confettiName, "terminals"),
		Heading: confettiName,
		PostURL: terminalNewPath,
		BackURL: "/terminals",
		Intro:   "The coder you pick starts at once with this task:",
		Task:    assistant.TerminalExampleTask(confettiExample),
		Uses:    s.exampleProjectNote(c.Request.Context()),
		Fields:  map[string]string{"example": confettiExample},
		Verb:    "Start",
		Wait:    "Starting the coder…",
		Error:   refused,
		Coders:  coders,
	})
}

// renderCoderPick answers the choice of a coder, alone for the dialog and else
// as a page.
func renderCoderPick(c *gin.Context, status int, data render.CoderPickData) {
	data.Modal = inFormModal(c)
	if data.Modal {
		c.HTML(status, "coder_pick_form.gohtml", data)
		return
	}
	c.HTML(status, "coder_pick.gohtml", data)
}

func (s *Server) handleTerminalNew(c *gin.Context) {
	switch c.PostForm("example") {
	case confettiExample:
		at, err := s.exampleTerminal(confettiExample, func() (string, error) { return s.startConfetti(c) })
		if err != nil && !inFormModal(c) {
			s.renderConfettiChoice(c, http.StatusBadRequest, err.Error())
			return
		}
		s.exampleStarted(c, at, err)
	case crashExample:
		at, err := s.exampleTerminal(crashExample, func() (string, error) { return s.startCrash(c) })
		s.exampleStarted(c, at, err)
	default:
		s.exampleStarted(c, "", errors.New("Unknown example."))
	}
}

func (s *Server) exampleStarted(c *gin.Context, at string, err error) {
	switch {
	case err == nil:
		s.createLanded(c, at, "", "")
	case inFormModal(c):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	default:
		s.renderEmptyTerminals(c, http.StatusBadRequest, err.Error())
	}
}

// exampleTerminal answers the address of the terminal an example runs in, the
// one that still runs or a new one. The launch is what names it.
func (s *Server) exampleTerminal(example string, start func() (string, error)) (string, error) {
	find := func(match func(render.TerminalTab) bool) (found render.TerminalTab) {
		s.invalidateTerminals()
		tabs := s.terminalTabs()
		if i := slices.IndexFunc(tabs, match); i >= 0 {
			found = tabs[i]
		}
		return found
	}
	return s.exampleTerminals.once(example, func(launch string) string {
		return find(func(t render.TerminalTab) bool { return t.Launch == launch }).URL
	}, func() (string, string, error) {
		at, err := start()
		if err != nil {
			return "", "", err
		}
		return at, find(func(t render.TerminalTab) bool { return t.URL == at }).Launch, nil
	})
}

// startConfetti starts the coder and answers its address.
func (s *Server) startConfetti(c *gin.Context) (string, error) {
	if len(s.coders) == 0 {
		return "", errors.New("No coder is installed.")
	}
	co, err := s.coderFromRequest(c)
	if err != nil {
		return "", err
	}
	p, err := s.exampleProject(gitWriteContext(c))
	if err != nil {
		return "", err
	}
	started, err := co.Start(confettiExample, p.Path, "", coder.StartOptions{
		AutomaticApproval: true,
		Task:              assistant.TerminalExampleTask(confettiExample),
	})
	if err != nil {
		return "", err
	}
	s.styleCoderPane(co, started.Identifier)
	s.publishTerminals(p.Name)
	return "/coders/" + started.Identifier, nil
}

// crashCommand gives the line an sh of its own, else Ctrl+C can close the
// terminal.
func crashCommand(host string) string {
	return docker.ExportHost(host) + "echo '" + crashLine + "'\nsh -c '" + crashLine + "'\nexec bash -il"
}

// startCrash starts the shell and answers its address.
func (s *Server) startCrash(c *gin.Context) (string, error) {
	p, err := s.exampleProject(gitWriteContext(c))
	if err != nil {
		return "", err
	}
	id, err := s.shells.StartCommand(p.Path, crashExample, crashCommand(s.docker.State().Host))
	if err != nil {
		return "", err
	}
	s.styleSessionPane(id)
	s.publishTerminals(p.Name)
	return "/shells/" + id, nil
}
