package web

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/askpass"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/web/render"
	"github.com/marein/dev-cockpit/plugin"
)

// NewProjectCreator is the creation path of an empty project: the repository
// makes the directory (or adopts an existing empty one, see
// project.Repository.Create), the projects event tells every open page. The
// projects page handler runs it, and so does the plugin package's Projects
// facade, which is what makes a project created by a plugin exactly a
// project created on the page. A name whose directory holds content answers
// plugin.ErrProjectExists, the one sentinel both surfaces word their refusal
// from. It stands apart from the Server because the plugins configure before
// the server is built, on the same bus the server is then given.
//
// A project that is a worktree of another one is created by
// createWorktreeProject, which asks the same repository for its directory
// and then fills it with a working copy, so the two ways end in the same
// kind of project.
func NewProjectCreator(projects *project.Repository, bus *eventbus.Bus) func(ctx context.Context, name string) (string, error) {
	return func(ctx context.Context, name string) (string, error) {
		path, err := projects.Create(name)
		if err != nil {
			if errors.Is(err, project.ErrExists) {
				return "", plugin.ErrProjectExists
			}
			return "", err
		}
		bus.Publish(eventbus.Event{Type: "projects"})
		return path, nil
	}
}

// NewProjectChanged is what a plugin's Project.Changed runs: the same
// projects event NewProjectCreator publishes, so every open list pulls the
// project's fresh state. It cannot fail today, the error is the facade's
// room to grow.
func NewProjectChanged(bus *eventbus.Bus) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		bus.Publish(eventbus.Event{Type: "projects"})
		return nil
	}
}

type projectCreateForm struct {
	// Name is required for every create but a worktree's, which is named
	// after its source and branch when it carries none, see worktreeName.
	Name AlphaNumDashString `form:"project_name"`
	// Create is the kind of project to make, the one select's value (see
	// render.CreateRepository and render.CreateWorktree). Empty is the plain
	// directory and nothing below is read then; for a worktree, BranchMode
	// says which of the two branch fields counts.
	Create     string `form:"create"`
	CloneURL   string `form:"clone_url"`
	BranchMode string `form:"branch_mode"`
	Branch     string `form:"branch"`
	NewBranch  string `form:"new_branch"`
	Start      string `form:"start"`
	// FastForward is the wish that the new working copy be brought up to the
	// branch it follows right after it is made. It is read again on the
	// server before anything moves, see catchUpWorktree.
	FastForward CheckboxBool `form:"fast_forward"`
}

type projectDeleteForm struct {
	Project string `form:"project" binding:"required"`
}

func (s *Server) handleProjectsList(c *gin.Context) {
	// TODO(v2.0.0): the assistant used to open as an overlay over this page,
	// so every address stored before the restructure names /projects and says
	// in `assistant` what to show: a conversation id, `open` for the live one,
	// `memory` for the memory view. The assistant is a page now, and the
	// fragment the browser carries across the redirect still names the answer
	// it scrolls to.
	if id := c.Query("assistant"); id != "" {
		target := "/assistants"
		if id != "open" && id != "memory" {
			target += "/" + url.PathEscape(id)
		}
		c.Redirect(http.StatusPermanentRedirect, target)
		return
	}
	s.renderProjects(c, http.StatusOK, "")
}

// renderProjects answers the projects page, refused is why an example made no
// project.
func (s *Server) renderProjects(c *gin.Context, status int, refused string) {
	for i := range s.coders {
		s.coders[i].Invalidate()
	}
	s.shells.Invalidate()
	projects := s.projectsWithRunners()
	forges := s.forgeByProject(projects)
	page := s.page(c, "Projects", "projects")
	if refused != "" {
		page.Flash = render.Flash{Message: refused, Level: "error"}
	}
	c.HTML(status, "projects_list.gohtml", render.ProjectsListData{
		Page:          page,
		Projects:      projects,
		Entries:       s.projects.Entries(),
		Docker:        s.dockerByProject(projects),
		DockerActions: render.DockerButtons(s.composeActions()),
		Deleting:      s.deletes.view(projects),
		Forges:        forges,
		ForgePolled:   s.forgePolled(projects, forges),
		Examples:      s.projectExampleRows(c, projects),
	})
}

// dockerByProject joins the cached container list and the compose stacks
// onto the projects through the compose working directory. One cache read
// for the whole page, nothing asks the daemon here; only the stack lookup
// stats the project roots for a compose file.
func (s *Server) dockerByProject(projects []project.Project) map[string]render.ProjectDocker {
	state := s.docker.State()
	if !state.Available {
		return nil
	}
	// One matcher for the whole page: the link rules are the install's, not a
	// project's, and compiling them per container would compile them per chip.
	matcher := s.linkMatcher()
	out := map[string]render.ProjectDocker{}
	for i := range projects {
		entry := render.ProjectDocker{}
		for _, container := range state.ForDir(projects[i].Path) {
			entry.Containers = append(entry.Containers, render.DockerContainer{
				Container: container,
				Links:     matcher.Links(container),
			})
		}
		for _, stack := range state.StacksForDir(projects[i].Path) {
			row := render.DockerStack{
				Stack: stack,
				Busy:  s.docker.ComposeBusy(stack.Dir),
				Links: matcher.StackLinks(state, stack.Dir),
			}
			// The newest run of the stack, going or over: its output is what
			// the menu leads to, which is the only way back to what a command
			// wrote once the toast is gone.
			if runs := s.docker.ComposeRunsForDir(stack.Dir); len(runs) > 0 {
				row.RunID = runs[0].ID
				row.RunAction = runs[0].Action
				row.RunGoing = runs[0].Running
			}
			entry.Stacks = append(entry.Stacks, row)
		}
		if len(entry.Containers) > 0 || len(entry.Stacks) > 0 {
			out[projects[i].Name] = entry
		}
	}
	return out
}

// projectsWithRunners returns every project enriched with the running and
// inactive sessions and the shells living under it. It is the single source
// behind both the projects list page and the quick nav project browser. Sessions
// are ordered most-recent first, shells by name. The snapshot is read as-is
// (cached); callers that need a fresh one (the list page) Invalidate beforehand.
func (s *Server) projectsWithRunners() []project.Project {
	projects := s.projects.List()
	news := s.notifier.UnreadTargets()
	for i := range projects {
		for j := range s.coders {
			coderID := s.coders[j].ID()
			snap := s.coders[j].Snapshot()
			for _, active := range snap.Running {
				if filesystem.IsUnder(active.CWD, projects[i].Path) {
					projects[i].ActiveCoders++
					projects[i].ActiveCoderRefs = append(projects[i].ActiveCoderRefs, project.CoderRef{
						ID:       active.Identifier,
						Name:     active.Name,
						Coder:    coderID,
						Launcher: coder.LauncherForSession(s.coders[j].Coder(), active.Identifier),
						At:       active.StartedAt,
						TabPos:   active.TabPos,
						Group:    active.TabGroup,
						GroupPos: active.TabGroupPos,
						HasNews:  news[active.Identifier],
					})
					projects[i].HasNews = projects[i].HasNews || news[active.Identifier]
				}
			}
			for _, inactive := range snap.Inactive {
				if filesystem.IsUnder(inactive.CWD, projects[i].Path) {
					projects[i].InactiveCoders++
					projects[i].InactiveCoderRefs = append(projects[i].InactiveCoderRefs, project.CoderRef{
						ID:       inactive.SessionID,
						Name:     inactive.Name,
						Coder:    coderID,
						Launcher: coder.LauncherForSession(s.coders[j].Coder(), inactive.SessionID),
						At:       inactive.UpdatedAt,
						HasNews:  news[inactive.SessionID],
					})
					projects[i].HasNews = projects[i].HasNews || news[inactive.SessionID]
				}
			}
		}
		// Active coders follow the tab strip order (@dc_tab_pos), so the start
		// page agrees with the strip and the quick nav. Inactive coders have no
		// tab, they stay most recent first.
		refs := projects[i].ActiveCoderRefs
		sort.Slice(refs, func(a, b int) bool {
			return byTabOrder(refs[a].TabPos, refs[b].TabPos, refs[a].At, refs[b].At, refs[a].ID, refs[b].ID)
		})
		sort.Slice(projects[i].InactiveCoderRefs, func(a, b int) bool {
			return projects[i].InactiveCoderRefs[a].At.After(projects[i].InactiveCoderRefs[b].At)
		})
	}

	shells := s.shells.List()
	// A running container is work in the project too, the same as a coder or a
	// shell. One cache read for the whole list, nothing asks the daemon here.
	state := s.docker.State()
	for i := range projects {
		for j := range shells {
			if filesystem.IsUnder(shells[j].CWD, projects[i].Path) {
				projects[i].ShellRefs = append(projects[i].ShellRefs, project.ShellRef{
					ID:       shells[j].Identifier,
					Name:     shells[j].Name,
					At:       shells[j].StartedAt,
					TabPos:   shells[j].TabPos,
					Group:    shells[j].TabGroup,
					GroupPos: shells[j].TabGroupPos,
					HasNews:  news[shells[j].Identifier],
				})
				projects[i].HasNews = projects[i].HasNews || news[shells[j].Identifier]
			}
		}
		// Shells follow the same tab strip order as the coders above.
		refs := projects[i].ShellRefs
		sort.Slice(refs, func(a, b int) bool {
			return byTabOrder(refs[a].TabPos, refs[b].TabPos, refs[a].At, refs[b].At, refs[a].ID, refs[b].ID)
		})
		projects[i].ActiveRefs = mergedActiveRefs(&projects[i])
		projects[i].ContainersRunning = state.RunningIn(projects[i].Path)
	}
	return projects
}

// mergedActiveRefs interleaves a project's live coders and shells into the tab
// strip order, so the chip row on the projects page reads like the strip. Split
// view members cluster at their group's strip position (the best placed member)
// in @dc_tab_gpos order, mirroring foldStripTabs without folding them into one
// entry. Group scope is this project's list; a group spanning projects clusters
// per row.
func mergedActiveRefs(p *project.Project) []project.TerminalRef {
	type mref struct {
		ref      project.TerminalRef
		at       time.Time
		tabPos   int
		group    string
		groupPos int
	}
	var all []mref
	for _, r := range p.ActiveCoderRefs {
		all = append(all, mref{
			ref:      project.TerminalRef{ID: r.ID, Name: r.Name, Kind: "coder", Coder: r.Coder, Launcher: r.Launcher, HasNews: r.HasNews},
			at:       r.At,
			tabPos:   r.TabPos,
			group:    r.Group,
			groupPos: r.GroupPos,
		})
	}
	for _, r := range p.ShellRefs {
		all = append(all, mref{
			ref:      project.TerminalRef{ID: r.ID, Name: r.Name, Kind: "shell", HasNews: r.HasNews},
			at:       r.At,
			tabPos:   r.TabPos,
			group:    r.Group,
			groupPos: r.GroupPos,
		})
	}
	sort.SliceStable(all, func(a, b int) bool {
		return byTabOrder(all[a].tabPos, all[b].tabPos, all[a].at, all[b].at, all[a].ref.ID, all[b].ref.ID)
	})
	groupCount := map[string]int{}
	for _, r := range all {
		if r.group != "" {
			groupCount[r.group]++
		}
	}
	out := make([]project.TerminalRef, 0, len(all))
	done := map[string]bool{}
	for _, r := range all {
		if r.group == "" || groupCount[r.group] < 2 {
			out = append(out, r.ref)
			continue
		}
		if done[r.group] {
			continue
		}
		done[r.group] = true
		var members []mref
		for _, m := range all {
			if m.group == r.group {
				members = append(members, m)
			}
		}
		sort.SliceStable(members, func(a, b int) bool {
			pa, pb := members[a].groupPos, members[b].groupPos
			if pa != pb {
				if pa == 0 {
					return false
				}
				if pb == 0 {
					return true
				}
				return pa < pb
			}
			return byTabOrder(members[a].tabPos, members[b].tabPos, members[a].at, members[b].at, members[a].ref.ID, members[b].ref.ID)
		})
		for _, m := range members {
			out = append(out, m.ref)
		}
	}
	return out
}

// handleProjectNew shows the create form. The query carries the select's
// choice, which is what the select itself navigates to and what a link from
// elsewhere can point at; without it the form is the plain create.
func (s *Server) handleProjectNew(c *gin.Context) {
	data := s.projectNewData(c, c.Query("create"))
	data.Modal = inFormModal(c)
	// The dialog asked for this page and gets the form alone, the same one the
	// page renders around its card. The choice select reloads it in place, so
	// the marker travels with every shape this form takes.
	if data.Modal {
		c.HTML(http.StatusOK, "projects_new_form.gohtml", data)
		return
	}
	c.HTML(http.StatusOK, "projects_new.gohtml", data)
}

func (s *Server) handleProjectCreate(c *gin.Context) {
	var form projectCreateForm
	// The form's own values are read out of the request here and not out of
	// the binding, because a binding that refused has none: a name that is
	// missing or unusable is exactly the case that has to come back filled.
	back := newProjectPath(projectCreateForm{
		Create:     c.PostForm("create"),
		CloneURL:   c.PostForm("clone_url"),
		Name:       AlphaNumDashString(c.PostForm("project_name")),
		BranchMode: c.PostForm("branch_mode"),
		Branch:     c.PostForm("branch"),
		NewBranch:  c.PostForm("new_branch"),
		Start:      c.PostForm("start"),
	})
	if !s.decodeForm(c, &form, back) {
		return
	}
	tags := c.PostFormArray("tag")
	if render.WorktreeSource(form.Create) != "" {
		if len(tags) > 0 {
			s.formRefused(c, newProjectPath(form), "A worktree carries no tags.")
			return
		}
		s.createWorktree(c, form)
		return
	}
	if form.Name == "" {
		s.formRefused(c, back, "Please check the form and try again.")
		return
	}
	if form.Create == render.CreateClone || render.ForgeHostID(form.Create) != "" {
		s.createClone(c, form)
		return
	}
	if len(tags) > 0 {
		if _, err := s.projects.ValidateTagNames(tags); err != nil {
			s.formRefused(c, newProjectPath(form), err.Error())
			return
		}
	}
	path, err := s.createProject(c.Request.Context(), form.Name.String())
	if err != nil {
		s.formRefused(c, newProjectPath(form), err.Error())
		return
	}
	name := filepath.Base(path)
	var assigned []project.Tag
	if len(tags) > 0 {
		p, err := s.projects.FindByName(name)
		if err != nil {
			s.formRefused(c, newProjectPath(form), err.Error())
			return
		}
		assigned, err = s.projects.ReplaceProjectTags(p, tags)
		if err != nil {
			s.formRefused(c, newProjectPath(form), err.Error())
			return
		}
		s.publishProjects()
	}
	if wantsJSON(c.Request) && !inFormModal(c) {
		answer := gin.H{"name": name, "path": path}
		if len(assigned) > 0 {
			answer["tags"] = tagViews(assigned)
		}
		c.JSON(http.StatusOK, answer)
		return
	}
	s.createLanded(c, "/projects#project-"+name, "", "")
}

// createWorktree answers the create form's worktree half: the project is made
// and filled in one step, and a refusal goes back to the form it came from,
// with the source still chosen, in git's own words.
func (s *Server) createWorktree(c *gin.Context, form projectCreateForm) {
	stopping, done, err := s.worktreeCreates.begin(gitWriteContext(c))
	if err != nil {
		s.formRefused(c, newProjectPath(form), err.Error())
		return
	}
	defer done()
	made, err := s.createWorktreeProject(c, form)
	if err != nil {
		s.formRefused(c, newProjectPath(form), err.Error())
		return
	}
	s.copyWorktreeFiles(stopping, &made)
	s.publishProjects()
	s.runWorktreePostScript(gitWriteContext(c), stopping, &made)
	s.tellWorktreeFailed(made)
	name := filepath.Base(made.Plan.Dir)
	if wantsJSON(c.Request) && !inFormModal(c) {
		answer := gin.H{
			"name":               name,
			"path":               made.Plan.Dir,
			"worktree_of":        made.Source.Name,
			"branch":             made.Plan.Branch,
			"fast_forwarded":     made.CaughtUp,
			"fast_forward_error": made.CatchUpErr,
		}
		if files := made.Files; files != nil {
			answer["files_copied"] = files.Copied
			answer["files_skipped"] = files.Skipped
			answer["files_error"] = files.Err
		}
		if run := made.PostScript; run != nil {
			answer["post_script_output"] = run.Output
			answer["post_script_error"] = run.Err
		}
		c.JSON(http.StatusOK, answer)
		return
	}
	s.createLanded(c, "/projects#project-"+name, "", "")
}

// createClone answers the create form's second choice: a project filled from
// a repository that already exists somewhere else. The clone may take
// minutes and may have to ask for a passphrase, which is why it runs through
// the same write path the editor's own clone does.
func (s *Server) createClone(c *gin.Context, form projectCreateForm) {
	path, err := s.createCloneProject(c, form.Name.String(), form.CloneURL)
	if err != nil {
		s.formRefused(c, newProjectPath(form), err.Error())
		return
	}
	name := filepath.Base(path)
	if wantsJSON(c.Request) && !inFormModal(c) {
		c.JSON(http.StatusOK, gin.H{"name": name, "path": path, "cloned": strings.TrimSpace(form.CloneURL)})
		return
	}
	s.createLanded(c, "/projects#project-"+name, "", "")
}

func (s *Server) handleProjectDelete(c *gin.Context) {
	var form projectDeleteForm
	if !s.decodeForm(c, &form, "/projects") {
		return
	}
	p, err := s.projects.FindByName(form.Project)
	if err != nil {
		if wantsJSON(c.Request) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		s.redirectWithFlash(c, "/projects", "", err.Error())
		return
	}
	// Only the browser deletes a project as the user. A local call is an
	// assistant's, and one that names no live assistant is refused rather than
	// read as the user: the question the delete asks exists for exactly the
	// calls that would slip through here otherwise.
	if s.localCall(c) {
		owner, err := s.actingCaller(c)
		if err != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
			return
		}
		if s.askApproval(c, deletesApproval(owner, s.projectDeleteKind(), []deleteTarget{s.projectTarget(p)})) {
			return
		}
	}
	result, err := s.deleteProject(p, false)
	if err != nil {
		if wantsJSON(c.Request) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		s.redirectWithFlash(c, "/projects", "", err.Error())
		return
	}
	if !wantsJSON(c.Request) {
		c.Redirect(http.StatusSeeOther, "/projects")
		return
	}
	answer := gin.H{"name": p.Name, "path": p.Path}
	if !result.Already {
		answer["worktrees"] = result.Worktrees
	}
	if result.Deleting {
		answer["deleting"] = true
		c.JSON(http.StatusAccepted, answer)
		return
	}
	c.JSON(http.StatusOK, answer)
}

// projectDeleteResult is where a delete stands when its asker is answered:
// Deleting when it goes on off the request, compose first, Already when
// another delete of the project was under way and this one claimed nothing,
// and the worktree projects the cascade takes along.
type projectDeleteResult struct {
	Deleting  bool
	Already   bool
	Worktrees []string
}

// deleteProject deletes p the way the projects page does, for the page and
// for an assistant's delete alike. A project that runs containers is deleted
// off the request; wait says the caller is off the request already and wants
// the deletion's real end instead, compose down included.
func (s *Server) deleteProject(p project.Project, wait bool) (projectDeleteResult, error) {
	// Every deletion is claimed before any work starts, the main and its
	// worktree projects alike: the entries are the crash markers the next start
	// resumes from, and the publish inside the claim puts the working rows on
	// every open list. A main that is already being deleted claims nothing and
	// is answered like the running deletion it is.
	children, worktrees, ok := s.claimDeleteCascade(p)
	if !ok {
		return projectDeleteResult{Deleting: true, Already: true}, nil
	}
	// The main leaves its links before the cascade: a worktree project that
	// will not go leaves the main standing, and its guests must not keep
	// reading.
	s.unshareProject(p.Name)
	// The worktree projects go first, the cascade the confirm announced: they
	// are dead without the main. A failure still publishes, part of the cascade
	// may already be gone.
	if err := s.runDeleteCascade(p, children); err != nil {
		s.publishTerminals("")
		s.publishProjects()
		return projectDeleteResult{}, err
	}
	// A project that runs containers is deleted off the request: compose down
	// takes as long as it takes and no page may wait on it. A project that runs
	// no containers but has a compose run under way goes the same road, because
	// that run has to be waited out before the directory can go, and waiting is
	// exactly what a request must not do. The claim is already held, the
	// goroutine finishes it.
	if len(s.composeStacksToStop(p.Path)) > 0 || s.docker.ComposeBusyUnder(p.Path) {
		s.publishTerminals("") // a worktree cascade may have purged coders and shells
		if wait {
			return projectDeleteResult{Worktrees: worktrees}, s.deleteProjectWithCompose(p)
		}
		go s.deleteProjectWithCompose(p)
		return projectDeleteResult{Deleting: true, Worktrees: worktrees}, nil
	}
	if err := s.removeProjectNow(p); err != nil {
		// The failure travels inline like before, the entry carries none: the
		// flash is the one word, a second alert on the row would say it twice.
		s.deletes.finish(p.Name, "")
		s.publishTerminals("")
		s.publishProjects()
		return projectDeleteResult{}, err
	}
	s.deletes.finish(p.Name, "")
	s.publishTerminals("") // the purges removed the coders and shells everywhere
	s.publishProjects()
	return projectDeleteResult{Worktrees: worktrees}, nil
}

// projectDeleteWarning is what every project delete does, see deleteProject.
// What depends on the project, its containers and worktrees, is each target's
// own warning.
const projectDeleteWarning = "Its coders and shells stop and the directory is removed with everything in it. This cannot be undone."

// projectDeleteKind is the project delete an assistant asks for.
func (s *Server) projectDeleteKind() deleteKind {
	return deleteKind{ID: approvalProjectDelete, Plural: "projects", Warning: projectDeleteWarning, Resolve: func(name string) (deleteTarget, error) {
		p, err := s.projects.FindByName(name)
		if err != nil {
			return deleteTarget{}, err
		}
		return s.projectTarget(p), nil
	}}
}

// projectTarget is one project a delete names. Its delete looks the project
// up again by name, and with wait it waits for the deletion's end, so the
// note says whether the project is gone, a compose down that failed
// included. A delete that was already running is not this one's, so its end
// is not known here and the note says so instead of calling the project gone.
// Without wait a project that runs containers is answered as being deleted.
// The dialog names the worktree projects the delete takes along, and warns
// with the owner's own delete note, the containers it brings down being the
// ones the delete brings down.
func (s *Server) projectTarget(p project.Project) deleteTarget {
	name := p.Name
	details := []askpass.Detail{{Label: "Project", Value: name, As: askpass.AsMono}, {Label: "Path", Value: p.Path, As: askpass.AsMono}}
	if p.GitWorktree {
		details = append(details, askpass.Detail{Label: "Worktree of", Value: cmp.Or(p.GitWorktreeOf, p.GitWorktreeMain) + " on " + p.GitBranch, As: askpass.AsMono})
	}
	var along []string
	for _, wt := range p.GitWorktrees {
		if wt.Project != "" && wt.Project != name {
			along = append(along, wt.Project)
		}
	}
	if len(along) > 0 {
		details = append(details, askpass.Detail{Label: "Worktree projects", Value: strings.Join(along, ", "), As: askpass.AsMono})
	}
	return deleteTarget{
		Key:     name,
		Name:    "project " + name,
		Details: details,
		Item:    askpass.Detail{Icon: "folder", Value: name},
		Warning: render.ProjectRow{Project: p, DockerContainers: len(s.composeStacksToStop(p.Path)) > 0}.DeleteNote(),
		Project: name,
		Delete: func(wait bool) (string, []string, error) {
			p, err := s.projects.FindByName(name)
			if err != nil {
				return "", nil, errors.New("the project no longer exists")
			}
			result, err := s.deleteProject(p, wait)
			if err != nil {
				return "", nil, err
			}
			if result.Already && wait {
				return "", nil, errors.New("a delete of the project is already running")
			}
			return assistant.ProjectDeleted(name, result.Worktrees, result.Deleting), result.Worktrees, nil
		},
	}
}

// purgeProjectRunners tears down everything a project has running before the
// project directory is removed: live sessions are stopped, every stored
// (resumable) session under the project is deleted, and live shells are killed.
// Best-effort — individual failures don't block project removal. Every
// terminal it takes marks its notifications read on the spot, the same call
// the single stop and delete handlers make: their pages are gone with the
// project, so their news has nobody left to ring for.
func (s *Server) purgeProjectRunners(path string) {
	for i := range s.coders {
		sessions := s.coders[i]
		snap := sessions.Snapshot()
		for _, r := range snap.Running {
			if filesystem.IsUnder(r.CWD, path) {
				_, _ = sessions.Stop(r.Identifier)
				s.notifier.MarkTargetRead(r.Identifier)
				// The terminal goes with the project, so it takes the same road
				// a deleted coder takes: its open job is closed with that
				// reason, and what could only ever have fired on it goes. What
				// fell is not counted for an answer here: the deletion cascades
				// into worktree projects and a project with containers is
				// answered before its purge runs, so one number in that answer
				// would be short as often as right.
				s.jobDeleted(r.Identifier)
			}
		}
		for _, r := range snap.Resumable {
			if filesystem.IsUnder(r.CWD, path) {
				_, _ = sessions.DeleteResumable(r.SessionID)
				s.notifier.MarkTargetRead(r.SessionID)
				s.jobDeleted(r.SessionID)
			}
		}
	}
	for _, sh := range s.shells.List() {
		if filesystem.IsUnder(sh.CWD, path) {
			_, _ = s.shells.Delete(sh.Identifier)
			s.notifier.MarkTargetRead(sh.Identifier)
		}
	}
}
