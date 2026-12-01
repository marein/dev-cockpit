package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/git"
	"github.com/marein/dev-cockpit/internal/linecomment"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// assistantProjectsPath serves the Projects tab of one assistant's aside, the
// watch path keeps the git of its projects polled while the tab is on screen.
const (
	assistantProjectsPath      = "/assistants/projects"
	assistantProjectsWatchPath = "/assistants/projects/watch"
	assistantProjectViewPath   = "/assistants/projects/view"
	assistantProjectDiffPath   = "/assistants/projects/diff"
)

// closedProjectsShown bounds the quiet cards, without an open job and
// nothing that needs the user, like closedJobsShown bounds the closed jobs,
// and closedCardJobsShown the closed rows on one card: an assistant's jobs
// pile up in the projects it keeps coming back to.
const (
	closedProjectsShown = 5
	closedCardJobsShown = 3
)

// projectGitReads bounds the status reads one render runs at once.
const projectGitReads = 4

// handleAssistantProjects serves the Projects tab on its own, which the tab
// pulls when a job, the project set or a working copy moved. It is read on the
// page, an assistant's own command has no use for it.
func (s *Server) handleAssistantProjects(c *gin.Context) {
	id, ok := s.assistantProjectsOwner(c)
	if !ok {
		return
	}
	data := s.assistantProjectsData(c.Request.Context(), id, listsAll(c))
	data.CSRFToken = s.csrfToken(c)
	c.HTML(http.StatusOK, "assistant_projects_list.gohtml", data)
}

// handleAssistantProjectsWatch renews the git watch of the projects the tab
// shows. It writes nothing, like the editor's git watch it keeps a poller
// running for a short window.
func (s *Server) handleAssistantProjectsWatch(c *gin.Context) {
	id, ok := s.assistantProjectsOwner(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, s.watchAssistantProjects(id, listsAll(c)))
}

func (s *Server) assistantProjectsOwner(c *gin.Context) (string, bool) {
	if s.localCall(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": "The projects of an assistant are read on its page."})
		return "", false
	}
	id := strings.TrimSpace(c.Query("assistant"))
	if _, err := s.assistants.Get(id); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "There is no such assistant."})
		return "", false
	}
	return id, true
}

// assistantProjectsURLs are the list, the watch, the project view and the
// file diff path of one assistant's tab, below base for a guest. The view
// takes the project, the diff the project, the list and the path.
func assistantProjectsURLs(base, owner string) (list, watch, view, diff string) {
	query := "?assistant=" + url.QueryEscape(owner)
	return base + assistantProjectsPath + query, base + assistantProjectsWatchPath + query, base + assistantProjectViewPath + query, base + assistantProjectDiffPath + query
}

// projectJobs are the jobs of one assistant in one project, the project they
// name, what the forge poller holds of its branch and why it needs the user.
type projectJobs struct {
	name   string
	jobs   []assistant.Job
	open   bool
	latest time.Time
	p      project.Project
	forge  *render.AssistantProjectForge
	needs  []string
}

// assistantProjectsData is the tab: the cards with the git state and the
// review counts of each.
func (s *Server) assistantProjectsData(ctx context.Context, owner string, all bool) render.AssistantProjectsData {
	data, projects := s.assistantProjectCards(owner, all)
	s.readProjectGit(ctx, data.Projects, projects)
	s.countProjectReviews(data.Projects)
	return data
}

// assistantProjectsPending is the tab as a page renders it: the cards with
// their review counts but no git, every repository marked as not read yet. A
// large working copy takes git seconds, and a page waiting for that is slow
// to open; the tab pulls the read once it stands.
func (s *Server) assistantProjectsPending(owner string) render.AssistantProjectsData {
	data, _ := s.assistantProjectCards(owner, false)
	for i := range data.Projects {
		data.Projects[i].Git.Pending = data.Projects[i].Git.Repo
	}
	s.countProjectReviews(data.Projects)
	return data
}

// assistantProjectCards builds the cards without git: every project a job of
// owner names that still exists, the ones that need the user first, then the
// ones with an open job, each group by its newest job activity. It answers the
// projects of the cards it renders, the ones whose git the tab shows.
func (s *Server) assistantProjectCards(owner string, all bool) (render.AssistantProjectsData, []project.Project) {
	byName := map[string]*projectJobs{}
	var named []*projectJobs
	for _, job := range s.watcher.ListOf(owner) {
		if job.Project == "" {
			continue
		}
		g := byName[job.Project]
		if g == nil {
			g = &projectJobs{name: job.Project}
			byName[job.Project] = g
			named = append(named, g)
		}
		g.jobs = append(g.jobs, job)
		g.open = g.open || job.State.Open()
		for _, at := range []time.Time{job.CreatedAt, job.UpdatedAt} {
			if at.After(g.latest) {
				g.latest = at
			}
		}
	}
	var groups []*projectJobs
	var found []project.Project
	for _, g := range named {
		p, err := s.projects.FindByName(g.name)
		if err != nil {
			continue
		}
		g.p = p
		groups = append(groups, g)
		found = append(found, p)
	}
	bound := s.forgeByProject(found)
	polled := s.forgePolled(found, bound)
	for _, g := range groups {
		if pl, ok := polled[g.p.Name]; ok {
			g.forge = render.NewAssistantProjectForge(g.p.Name, bound[g.p.Name], pl)
		}
		if g.forge != nil && g.forge.Failed() {
			g.needs = append(g.needs, "The pipeline failed.")
		}
		if reason := stuckJob(g.jobs); reason != "" {
			g.needs = append(g.needs, reason)
		}
	}
	sort.SliceStable(groups, func(i, j int) bool {
		needs := len(groups[i].needs) > 0
		if needs != (len(groups[j].needs) > 0) {
			return needs
		}
		if !needs && groups[i].open != groups[j].open {
			return groups[i].open
		}
		if !groups[i].latest.Equal(groups[j].latest) {
			return groups[i].latest.After(groups[j].latest)
		}
		return groups[i].name < groups[j].name
	})

	data := render.AssistantProjectsData{}
	var projects []project.Project
	marks := s.jobMarks()
	closed := 0
	for _, g := range groups {
		if len(g.needs) > 0 {
			data.Needs++
		} else if !g.open {
			closed++
			if closed > closedProjectsShown {
				data.Older++
				data.Unfolded = all
				if !all {
					data.Folded = append(data.Folded, g.p.Name)
					continue
				}
			}
		}
		card := render.AssistantProjectCard{
			Owner: owner,
			Name:  g.p.Name,
			URL:   projectLanding(g.p.Name),
			Open:  g.open,
			Needs: g.needs,
			Git:   render.AssistantProjectGit{Repo: g.p.GitRepo},
			Forge: g.forge,
		}
		closedJobs := 0
		for _, job := range g.jobs {
			if !job.State.Open() {
				closedJobs++
				if closedJobs > closedCardJobsShown {
					card.Older++
				}
			}
			card.Jobs = append(card.Jobs, s.assistantJobView(job, marks))
		}
		data.Projects = append(data.Projects, card)
		projects = append(projects, g.p)
	}
	return data, projects
}

// stuckJob says why the newest job of an assistant in a project needs the
// user, "" when it does not: it closed blocked or expired, and nothing the
// assistant started there since took over.
func stuckJob(jobs []assistant.Job) string {
	var newest *assistant.Job
	for i := range jobs {
		if newest == nil || jobs[i].CreatedAt.After(newest.CreatedAt) {
			newest = &jobs[i]
		}
	}
	switch {
	case newest == nil:
		return ""
	case newest.State == assistant.JobBlocked:
		return "Its newest job is blocked."
	case newest.State == assistant.JobExpired:
		return "Its newest job expired."
	}
	return ""
}

// countProjectReviews counts on each card the open and the resolved line
// comment threads, the forge's and the local ones, on a line and on the
// project alike, and on a card bound to a forge the comments a publish would
// post.
func (s *Server) countProjectReviews(cards []render.AssistantProjectCard) {
	for i := range cards {
		card := &cards[i]
		for _, comment := range s.lineComments.List(card.Name) {
			if comment.Resolved {
				card.Resolved++
			} else {
				card.Threads++
			}
			if card.Forge != nil && linecomment.Publishable(comment) {
				card.Unpublished++
			}
		}
	}
}

// readProjectGit fills each card's git state from one status read of its
// working copy and one read of the pair the editor's compare opens on, a few
// at a time, through the cache that answers an unchanged working copy without
// git. It answers the reads of the pairs.
func (s *Server) readProjectGit(ctx context.Context, cards []render.AssistantProjectCard, projects []project.Project) []git.Since {
	reads := make([]git.Since, len(cards))
	slots := make(chan struct{}, projectGitReads)
	var wg sync.WaitGroup
	for i := range cards {
		if !cards[i].Git.Repo {
			continue
		}
		wg.Add(1)
		go func(card *render.AssistantProjectCard, read *git.Since, p project.Project) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			got := s.projectGit.read(ctx, p)
			if !got.ok || !got.glance.Repo {
				return
			}
			*read = got.since
			summary := got.glance.Summary
			card.Git = render.AssistantProjectGit{
				Repo:     true,
				Read:     true,
				Branch:   summary.Branch.Name,
				Detached: summary.Branch.Detached,
				Upstream: summary.Branch.Upstream,
				Counted:  summary.Branch.Counted,
				Ahead:    summary.Branch.Ahead,
				Behind:   summary.Branch.Behind,
				Changed:  summary.Changed,
				Since:    sinceView(got.since, got.err),
			}
		}(&cards[i], &reads[i], projects[i])
	}
	wg.Wait()
	return reads
}

// sinceView is the pair's read as the card and the Changes section count it.
// A repository without a commit has no base and reads nothing.
func sinceView(read git.Since, err error) render.AssistantProjectSince {
	switch {
	case errors.Is(err, git.ErrNoSplit):
		return render.AssistantProjectSince{Error: fmt.Sprintf("%s shares no history with %s.", read.To.Name, read.From.Name)}
	case err != nil:
		return render.AssistantProjectSince{Error: "git did not answer."}
	case !read.Repo:
		return render.AssistantProjectSince{}
	}
	v := render.AssistantProjectSince{
		Read:    true,
		From:    read.From.Name,
		Commits: read.Commits,
		Changed: read.Changed,
		Added:   read.Added,
		Removed: read.Removed,
	}
	if read.Base != read.From.SHA {
		v.Split = git.ShortSHA(read.Base)
	}
	return v
}

// watchAssistantProjects takes the git watch of every card's repository, the
// answer the editor's watch gives: whether polling is on and for how long the
// watch holds.
func (s *Server) watchAssistantProjects(owner string, all bool) gin.H {
	set := s.editorSettings()
	watching := set.GitPollSeconds > 0
	_, projects := s.assistantProjectCards(owner, all)
	for _, p := range projects {
		if p.GitRepo {
			s.watchProjectGit(p, set)
		}
	}
	return gin.H{"watching": watching, "seconds": int(gitWatchWindow / time.Second)}
}

// guestProjectsTab is the tab as a guest of the link reads it: every card,
// a project leading into the share where the link grants it and a coder
// where the link shows it.
func (s *Server) guestProjectsTab(g *guest, data render.AssistantProjectsData) render.AssistantProjectsData {
	data.Access = g.access
	lead := s.guestLead(g)
	for i := range data.Projects {
		guestCard(&data.Projects[i], lead)
	}
	return data
}

// guestCard is a card as a guest of the link reads it: the project leading
// into the share where the link grants it, a coder where the link shows it,
// no retry and none of the owner's news.
func guestCard(card *render.AssistantProjectCard, lead func(string) string) {
	card.URL = lead("/projects/" + url.PathEscape(card.Name) + "/editor")
	if card.Forge != nil {
		card.Forge.Retry, card.Forge.RetryURL = nil, ""
	}
	for j := range card.Jobs {
		card.Jobs[j].URL, card.Jobs[j].EditorURL = lead(card.Jobs[j].URL), lead(card.Jobs[j].EditorURL)
		card.Jobs[j].News = false
	}
}

// handleShareAssistantProjects is the Projects tab a guest's page pulls, the
// owner's fragment read only.
func (s *Server) handleShareAssistantProjects(c *gin.Context) {
	g, _ := guestOf(c)
	c.HTML(http.StatusOK, "assistant_projects_list.gohtml", s.guestProjectsTab(g, s.assistantProjectsData(c.Request.Context(), g.assistant.ID, listsAll(c))))
}

// handleShareAssistantProjectsWatch is the owner's watch for the link's
// assistant: its projects are polled whether the link grants them or not,
// since the guest reads their cards.
func (s *Server) handleShareAssistantProjectsWatch(c *gin.Context) {
	g, _ := guestOf(c)
	c.JSON(http.StatusOK, s.watchAssistantProjects(g.assistant.ID, listsAll(c)))
}

// assistantsWorkIn answers whether a job of one of the assistants names the
// project, which is when a guest of those assistants hears its git signal.
func (s *Server) assistantsWorkIn(assistants []string, name string) bool {
	for _, id := range assistants {
		for _, job := range s.watcher.ListOf(id) {
			if job.Project == name {
				return true
			}
		}
	}
	return false
}
