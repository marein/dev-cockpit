package web

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/turndiff"
	"github.com/marein/dev-cockpit/internal/web/render"
)

const assistantTurnChangesPath = "/assistants/:id/messages/:messageId/changes"

// SetTurnDiffs hands the server what the steered coders changed per leg. A
// server without it shows no changes under a report.
func (s *Server) SetTurnDiffs(turns *turndiff.Service) { s.turns = turns }

// turnStart snapshots the project of a coder about to be steered. It is
// taken before the coder starts on its task, so nothing the coder writes
// counts as having been there before.
func (s *Server) turnStart(doneWhen, workdir string) turndiff.Snapshot {
	if doneWhen == "" || s.turns == nil {
		return turndiff.Snapshot{}
	}
	return s.turns.Take(s.projects.ProjectNameFor(workdir))
}

// beginTurn opens the first leg of a job that was just steered, at start
// where the caller took one before the coder could move, else now.
func (s *Server) beginTurn(job assistant.Job, start turndiff.Snapshot) {
	if s.turns == nil {
		return
	}
	if start.At.IsZero() || start.Project != job.Project {
		start = s.turns.Take(job.Project)
	}
	s.turns.Begin(turndiff.Leg{Owner: job.Owner, Terminal: job.Terminal, Job: job.CreatedAt}, start)
}

// beginTurnOnInput opens the next leg of a job when its assistant writes to
// the coder after a report, before the input reaches it. A job that is over
// for good takes no leg: a send does not reopen it.
func (s *Server) beginTurnOnInput(terminal, from string) {
	if s.turns == nil || from == "" {
		return
	}
	job, ok := s.watcher.Get(terminal)
	if !ok || job.Owner != from || (!job.State.Open() && job.State != assistant.JobBlocked) {
		return
	}
	leg := turndiff.Leg{Owner: job.Owner, Terminal: job.Terminal, Job: job.CreatedAt}
	if !s.turns.Started(leg) {
		s.turns.Begin(leg, s.turns.Take(job.Project))
	}
}

// attachTurnChanges puts the fold of the changes under every report of the
// views that kept some, its address below base.
func (s *Server) attachTurnChanges(owner, base string, views []render.AssistantMessageView) {
	if s.turns == nil {
		return
	}
	summaries := s.turns.Summaries(owner)
	for i := range views {
		sum, ok := summaries[views[i].ID]
		if !ok || views[i].Note == nil {
			continue
		}
		views[i].Changes = &render.ChatChangesView{URL: base + "/assistants/" + owner + "/messages/" + views[i].ID + "/changes", Summary: sum}
	}
}

// handleAssistantTurnChanges serves the tree of what the leg a report ends
// changed.
func (s *Server) handleAssistantTurnChanges(c *gin.Context) {
	inst, err := s.assistants.Get(c.Param("id"))
	if err != nil {
		c.String(http.StatusNotFound, err.Error())
		return
	}
	view, ok := s.turnChangesView(inst, c.Param("messageId"))
	if !ok {
		c.String(http.StatusNotFound, turndiff.ErrNotFound.Error())
		return
	}
	c.HTML(http.StatusOK, "assistant_turn_changes.gohtml", view)
}

// handleShareAssistantTurnChanges is the tree a guest's fold loads, of a
// report of the link's assistant alone.
func (s *Server) handleShareAssistantTurnChanges(c *gin.Context) {
	g, _ := guestOf(c)
	view, ok := s.turnChangesView(g.assistant, c.Param("messageId"))
	if !ok {
		s.handleNotFound(c)
		return
	}
	c.HTML(http.StatusOK, "assistant_turn_changes.gohtml", view)
}

func (s *Server) turnChangesView(inst assistant.Instance, messageID string) (render.TurnChangesView, bool) {
	if s.turns == nil {
		return render.TurnChangesView{}, false
	}
	for _, m := range inst.Messages {
		if m.ID != messageID || m.Note == nil {
			continue
		}
		turn, err := s.turns.Get(inst.ID, messageID)
		if err != nil {
			return render.TurnChangesView{}, false
		}
		return render.NewTurnChangesView(turn), true
	}
	return render.TurnChangesView{}, false
}
