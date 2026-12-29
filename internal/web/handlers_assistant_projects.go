package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/git"
	"github.com/marein/dev-cockpit/internal/linecomment"
	"github.com/marein/dev-cockpit/internal/plaintext"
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
		c.JSON(http.StatusNotFound, gin.H{"error": noAssistant})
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

// handleAssistantProjectView serves one card opened in the aside with its
// line comment threads and its changes, which the tab pulls when the card
// opens and when something on it moved. A project no job of the assistant
// names answers 404, the tab goes back to its cards.
func (s *Server) handleAssistantProjectView(c *gin.Context) {
	id, ok := s.assistantProjectsOwner(c)
	if !ok {
		return
	}
	view, ok := s.assistantProjectView(c, id, nil)
	if !ok {
		c.String(http.StatusNotFound, "The assistant works in no such project.")
		return
	}
	c.HTML(http.StatusOK, "assistant_project_view.gohtml", view)
}

// handleShareAssistantProjectView is the project view a guest's page pulls,
// the owner's read only, a project no job of the link's assistant names the
// plain 404.
func (s *Server) handleShareAssistantProjectView(c *gin.Context) {
	g, _ := guestOf(c)
	view, ok := s.assistantProjectView(c, g.assistant.ID, g)
	if !ok {
		s.handleNotFound(c)
		return
	}
	c.HTML(http.StatusOK, "assistant_project_view.gohtml", view)
}

// assistantProjectView is the card of the project the query names with its
// threads and changes, false where no job of owner names it. A guest's card
// leads where its link does, and its threads offer nothing to change.
func (s *Server) assistantProjectView(c *gin.Context, owner string, g *guest) (render.AssistantProjectView, bool) {
	name := c.Query("project")
	data, projects := s.assistantProjectCards(owner, true)
	at := slices.IndexFunc(data.Projects, func(card render.AssistantProjectCard) bool { return card.Name == name })
	if at < 0 {
		return render.AssistantProjectView{}, false
	}
	cards, p := data.Projects[at:at+1], projects[at]
	ctx := c.Request.Context()
	reads := s.readProjectGit(ctx, cards, []project.Project{p})
	s.countProjectReviews(cards)
	view := render.AssistantProjectView{
		Card:    cards[0],
		Reviews: s.projectReviews(c, p, cards[0], g == nil),
		Changes: s.projectChanges(ctx, p, cards[0], reads[0], c.QueryArray("more"), c.QueryArray("have")),
		Section: c.Query("section"),
	}
	if g == nil && view.Changes != nil {
		editor := "/projects/" + url.PathEscape(p.Name) + "/editor/git/"
		view.Changes.BaseURL, view.Changes.RefsURL = editor+"base", editor+"refs"
		if !cards[0].Git.Detached {
			view.Changes.Branch = cards[0].Git.Branch
		}
	}
	if g != nil {
		lead := s.guestLead(g)
		guestCard(&view.Card, lead)
		for _, list := range [][]render.LineThread{view.Reviews.Open, view.Reviews.Resolved} {
			for i := range list {
				list[i].FileURL = lead(list[i].FileURL)
			}
		}
		if view.Changes != nil {
			view.Changes.CompareURL = lead(view.Changes.CompareURL)
			for _, list := range [][]render.AssistantCommit{view.Changes.Commits.Shown, view.Changes.Commits.Rest} {
				for i := range list {
					list[i].URL = lead(list[i].URL)
				}
			}
			for _, files := range []*render.AssistantFileList{view.Changes.Uncommitted, &view.Changes.Files} {
				if files == nil {
					continue
				}
				files.URL, files.FileURL = lead(files.URL), lead(files.FileURL)
			}
		}
	}
	return view, true
}

// projectReviews are the line comment threads of p, the project comments
// first, whose card holds its git state and what the forge poller read of its
// branch: the review threads and general threads of that branch as the line
// comments hold them and the local ones, judged against the disk, and on a
// forge the comments a publish would post.
// Only the owner reads the ids of the forge's threads and what a thread
// takes: a reply, a resolve, a reopen of a local one, a publish, a hand off,
// and the edit of a note and the deletes of a thread and a reply the editor
// offers.
func (s *Server) projectReviews(c *gin.Context, p project.Project, card render.AssistantProjectCard, owner bool) render.AssistantProjectReviews {
	r := render.AssistantProjectReviews{Owner: card.Owner, Project: p.Name}
	b, polled, bound := s.forgePolledOf(p)
	if bound {
		r.Branch = polled.Watch.Branch
	}
	if bound && owner {
		replies, resolves := s.forge.AnswersThreads(b)
		r.Threads = render.NewForgeThreadsOffer(b, polled, replies, resolves)
		r.Publish = render.NewForgePublishOffer(b, polled, s.forge.Publishes(b))
		forgePath := "/projects/" + url.PathEscape(p.Name) + "/forge"
		r.ThreadURL, r.PublishURL = forgePath+"/thread", forgePath+"/publish"
	}
	checkout := ""
	if card.Git.Read && !card.Git.Detached {
		checkout = card.Git.Branch
	}
	if owner {
		r.CommentsURL = "/projects/" + url.PathEscape(p.Name) + "/editor/comments"
	}
	for _, v := range s.reconciledLineComments(p) {
		if card.Forge != nil && linecomment.Publishable(v.Comment) {
			r.Unpublished = append(r.Unpublished, v.ID)
			if v.Project {
				r.UnpublishedGeneral++
			}
		}
		t := s.lineThread(c, v)
		if !v.Project {
			t.FileURL = editorFileURL(p.Name, filesystem.FileRef{Path: v.Path, Line: v.Line})
		}
		for i := range t.Notes {
			t.Notes[i].Edit = t.Notes[i].Edit && owner
			t.Notes[i].Drop = t.Notes[i].Drop && owner
		}
		if !owner {
			t.Thread, t.Answers, t.Writes, t.Deletes = "", false, false, false
		}
		switch {
		case !owner:
		case v.Forge != nil && t.Thread != "" && v.Project:
			t.Handoff = threadHandoff("General thread", t.Thread, p.Name, r.Branch, "", 0)
		case v.Forge != nil && t.Thread != "":
			t.Handoff = threadHandoff("Review thread", t.Thread, p.Name, r.Branch, v.Path, v.Line)
		case v.Forge != nil && v.Project:
			t.Handoff = threadHandoff("Project comment", v.ID, p.Name, r.Branch, "", 0)
		case v.Forge == nil:
			noun := "Line comment"
			if v.Project {
				noun = "Project comment"
			}
			t.Handoff = threadHandoff(noun, v.ID, p.Name, checkout, v.Path, v.Line)
		}
		if v.Resolved {
			r.Resolved = append(r.Resolved, t)
		} else {
			r.Open = append(r.Open, t)
		}
	}
	return r
}

// threadHandoff is the draft the hand off of a thread puts into the
// assistant's message box: what the thread is with its id, the project, the
// branch and where the thread stands, none for one on the whole project, a
// line of its own the user writes under.
func threadHandoff(noun, id, project, branch, path string, line int) string {
	on, at := "", ""
	if branch != "" {
		on = " on branch " + plaintext.Visible(branch)
	}
	if path != "" {
		at = fmt.Sprintf(" at %s:%d", plaintext.Visible(path), line)
	}
	return fmt.Sprintf("%s %s in project %s%s%s.\n", noun, plaintext.Visible(id), project, on, at)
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
// their review counts and every repository marked as not read yet, so the page
// never waits for git. The tab's first pull reads it.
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
			Owner:     owner,
			Name:      g.p.Name,
			URL:       projectLanding(g.p.Name),
			EditorURL: "/projects/" + url.PathEscape(g.p.Name) + "/editor",
			Open:      g.open,
			Needs:     g.needs,
			Git:       render.AssistantProjectGit{Repo: g.p.GitRepo},
			Forge:     g.forge,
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
// at a time, the bases picked for the branches read once for all of them. It
// answers the reads of the pairs.
func (s *Server) readProjectGit(ctx context.Context, cards []render.AssistantProjectCard, projects []project.Project) []git.Since {
	reads := make([]git.Since, len(cards))
	polled := s.forgePolled(projects, s.forgeByProject(projects))
	picked := s.projects.PickedBases()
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
			repo := measuredGit(p, polled, picked[p.Name])
			summary, ok := repo.Summary(ctx)
			if !ok {
				return
			}
			s.gitWatchers.saw(p.Name, summary.State)
			since, err := repo.Since(ctx)
			*read = since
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
				Since:    sinceView(since, err),
			}
		}(&cards[i], &reads[i], projects[i])
	}
	wg.Wait()
	return reads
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

// guestProjectsData is the tab as a guest of the link reads it: every card,
// a project leading into the share where the link grants it and a coder
// where the link shows it.
func (s *Server) guestProjectsData(g *guest, data render.AssistantProjectsData) render.AssistantProjectsData {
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
	card.EditorURL = lead(card.EditorURL)
	card.URL = card.EditorURL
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
	c.HTML(http.StatusOK, "assistant_projects_list.gohtml", s.guestProjectsData(g, s.assistantProjectsData(c.Request.Context(), g.assistant.ID, listsAll(c))))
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
