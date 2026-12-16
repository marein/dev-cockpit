package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/git"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// handleAssistantProjectDiff answers a changed file of the project view, the
// two sides its row draws as a diff when it unfolds, of the list the query
// names. A path no row of that list shows answers 404, the row goes with the
// next pull of the view.
func (s *Server) handleAssistantProjectDiff(c *gin.Context) {
	id, ok := s.assistantProjectsOwner(c)
	if !ok {
		return
	}
	diff, status, err := s.projectFileDiff(c.Request.Context(), id, c.Query("project"), c.Query("list"), c.Query("path"))
	if err != nil {
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, diff)
}

// handleShareAssistantProjectDiff is the diff a guest's row unfolds, the
// owner's, a file no row of the link's assistant shows the plain 404.
func (s *Server) handleShareAssistantProjectDiff(c *gin.Context) {
	g, _ := guestOf(c)
	diff, status, err := s.projectFileDiff(c.Request.Context(), g.assistant.ID, c.Query("project"), c.Query("list"), c.Query("path"))
	switch {
	case status == http.StatusNotFound:
		s.handleNotFound(c)
	case err != nil:
		c.JSON(status, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusOK, diff)
	}
}

// projectDiff is what a changed file's row draws: the file as the left side
// of its list has it and as it stands on the disk, or Note, the line it shows
// instead.
type projectDiff struct {
	Original string `json:"original"`
	Content  string `json:"content"`
	Note     string `json:"note,omitempty"`
}

var errDiffUnlisted = errors.New("The file is not in this list.")

// projectFileDiff reads the file at path of the project name as the list of
// Changes compares it, the left side against the disk. Only a project whose
// files the view lists answers, see projectChangeList. A file git calls binary
// or deleted answers its note, and so does one that turns out no regular file,
// binary or over a diff limit of the editor, see overDiffLimits. The status
// goes with the error.
func (s *Server) projectFileDiff(ctx context.Context, owner, name, list, path string) (projectDiff, int, error) {
	if !s.assistantsWorkIn([]string{owner}, name) {
		return projectDiff{}, http.StatusNotFound, errors.New("The assistant works in no such project.")
	}
	p, err := s.projects.FindByName(name)
	if err != nil {
		return projectDiff{}, http.StatusNotFound, errors.New("The assistant works in no such project.")
	}
	unread := errors.New("git did not answer.")
	repo := git.New(p.Path)
	read, listed, err := s.projectChangeList(ctx, p, list)
	if err != nil {
		return projectDiff{}, http.StatusBadGateway, unread
	}
	if !listed {
		return projectDiff{}, http.StatusNotFound, errDiffUnlisted
	}
	at := slices.IndexFunc(read.Files, func(f git.RevisionChange) bool { return f.Path == path })
	if at < 0 {
		return projectDiff{}, http.StatusNotFound, errDiffUnlisted
	}
	f := read.Files[at]
	if note := diffNote(f); note != "" {
		return projectDiff{Note: note}, http.StatusOK, nil
	}
	if irregularFile(p.Path, f.Path) {
		return projectDiff{Note: render.DiffNoteIrregular}, http.StatusOK, nil
	}
	original := f.Path
	if f.From != "" {
		original = f.From
	}
	before, _, err := repo.FileAt(ctx, read.Base, original)
	if err != nil {
		return projectDiff{}, http.StatusBadGateway, unread
	}
	_, info, err := filesystem.ResolveExistingFile(p.Path, f.Path)
	if err != nil {
		return projectDiff{}, http.StatusNotFound, errDiffUnlisted
	}
	set := s.editorSettings()
	if note := overDiffLimits(set, int(min(info.Size(), filesystem.MaxEditableBytes+1)), 0); note != "" {
		return projectDiff{Note: note}, http.StatusOK, nil
	}
	text, _, err := filesystem.ReadFileText(p.Path, f.Path)
	switch {
	case errors.Is(err, filesystem.ErrBinary):
		return projectDiff{Note: render.DiffNoteBinary}, http.StatusOK, nil
	case err != nil:
		return projectDiff{}, http.StatusNotFound, errDiffUnlisted
	}
	for _, side := range [][]byte{before, []byte(text)} {
		if note := overDiffLimits(set, len(side), textLines(side)); note != "" {
			return projectDiff{Note: note}, http.StatusOK, nil
		}
		if filesystem.CheckEditableText(side) != nil {
			return projectDiff{Note: render.DiffNoteBinary}, http.StatusOK, nil
		}
	}
	return projectDiff{Original: string(before), Content: text}, http.StatusOK, nil
}

// diffNote is the line a file shows in place of a diff where git already
// tells, empty where the file is read.
func diffNote(f git.RevisionChange) string {
	switch {
	case f.Binary:
		return render.DiffNoteBinary
	case f.Status == "D":
		return render.DiffNoteDeleted
	}
	return ""
}

// overDiffLimits is the line a side of size bytes and lines shows in place of
// its diff where it holds more than the editor's diff limits, Settings ›
// Editor › Git, a limit of zero off, the way the editor asks before it diffs.
// The aside does not ask, and a file larger than the editor reads at all
// stands over a limit of that size.
func overDiffLimits(set editorSettings, size, lines int) string {
	switch {
	case set.DiffMaxKiB > 0 && size > set.DiffMaxKiB<<10:
		return render.DiffNoteBytes(set.DiffMaxKiB)
	case size > filesystem.MaxEditableBytes:
		return render.DiffNoteBytes(filesystem.MaxEditableBytes >> 10)
	case set.DiffMaxLines > 0 && lines > set.DiffMaxLines:
		return render.DiffNoteLines(set.DiffMaxLines)
	}
	return ""
}

// textLines counts the lines of a text the way the editor's countLines
// does: none in an empty one, one more than its line feeds otherwise.
func textLines(text []byte) int {
	if len(text) == 0 {
		return 0
	}
	return bytes.Count(text, []byte{'\n'}) + 1
}

// irregularFile says the working copy holds rel as something other than a
// regular file, the folder of a submodule or a symlink, whose row draws no
// diff: git compares a submodule's commit and a link's target, not a file's
// lines. The folder resolves under root, the entry is looked at unfollowed.
func irregularFile(root, rel string) bool {
	dir, err := filesystem.ResolveUnder(root, path.Dir(rel))
	if err != nil {
		return false
	}
	info, err := os.Lstat(filepath.Join(dir, path.Base(rel)))
	return err == nil && !info.Mode().IsRegular()
}

// projectChangeList reads the comparison a list of the Changes section of p
// shows, the files of the pair or the uncommitted ones, false for any other
// list and where the view lists no file: a project without a repository of
// its own, one below the root of another repository included, a repository
// without a commit, and a pair that has no comparison.
func (s *Server) projectChangeList(ctx context.Context, p project.Project, list string) (git.Comparison, bool, error) {
	if !p.GitRepo {
		return git.Comparison{}, false, nil
	}
	switch list {
	case render.ChangesUncommitted:
		read, err := uncommittedFiles(ctx, git.New(p.Path))
		return read, read.Repo, err
	case render.ChangesFiles:
	default:
		return git.Comparison{}, false, nil
	}
	read, err := s.measuredGit(p).Since(ctx)
	switch {
	case errors.Is(err, git.ErrNoSplit), errors.Is(err, git.ErrRevision):
		return git.Comparison{}, false, nil
	case err != nil:
		return git.Comparison{}, false, err
	}
	return git.Comparison{Repo: read.Repo, Base: read.Base, Files: read.Files, Truncated: read.Truncated}, read.Repo, nil
}

// uncommittedFiles is what the working copy holds on top of HEAD, the
// editor's compare of HEAD with the working copy, under the default timeout
// as a whole like the pair's read.
func uncommittedFiles(ctx context.Context, repo *git.Repo) (git.Comparison, error) {
	bounded, cancel := context.WithTimeout(ctx, git.DefaultTimeout)
	defer cancel()
	return repo.Compare(bounded, git.CompareRequest{From: "HEAD", Worktree: true})
}

// sinceView is the pair's read as the card and the Changes section count it.
// A repository without a commit has no base and reads nothing.
func sinceView(read git.Since, err error) render.AssistantProjectSince {
	switch {
	case errors.Is(err, git.ErrNoSplit):
		return render.AssistantProjectSince{Error: fmt.Sprintf("%s shares no history with %s.", read.To.Name, read.From.Name), From: read.From.Name, Gone: read.Gone}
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
		Picked:  read.Picked,
		Gone:    read.Gone,
	}
	if read.Base != read.From.SHA {
		v.Split = git.ShortSHA(read.Base)
	}
	return v
}

// The first commits of the Changes section, the newest.
const changedCommitsShown = 10

// projectChanges is the Changes section of p, whose card holds its git state
// and read the pair with its files, nil where git did not answer the status.
// It reads what the working copy holds uncommitted where the status counted
// any, and the commits since the split, the rest of them where more names the
// commits. The files of a list come along unless have names the version the
// page holds of it already. more naming a list of files is what a released
// page asked for its rest, which the page builds itself now.
func (s *Server) projectChanges(ctx context.Context, p project.Project, card render.AssistantProjectCard, read git.Since, more, have []string) *render.AssistantProjectChanges {
	if !card.Git.Read {
		return nil
	}
	changes := &render.AssistantProjectChanges{Owner: card.Owner, Project: p.Name, Since: card.Git.Since}
	if card.Git.Changed > 0 {
		uncommitted, err := uncommittedFiles(ctx, git.New(p.Path))
		switch {
		case err != nil:
			changes.UncommittedUnread = true
		case len(uncommitted.Files) > 0:
			list := changedFileList(card.Owner, p.Name, render.ChangesUncommitted, uncommitted.Files, uncommitted.Truncated, have)
			changes.Uncommitted = &list
		}
	}
	if !changes.Since.Read {
		return changes
	}
	changes.CompareURL = editorCompareURL(p.Name)
	changes.Files = changedFileList(card.Owner, p.Name, render.ChangesFiles, read.Files, read.Truncated, have)
	commits := slices.Contains(more, render.ChangesCommits)
	if read.Commits == 0 {
		changes.LogRead = true
		return changes
	}
	limit := changedCommitsShown
	if commits {
		limit = read.Commits
	}
	log, err := git.New(p.Path).Between(ctx, read.Base, read.To.SHA, limit)
	if err != nil {
		return changes
	}
	changes.LogRead = true
	entries := make([]render.AssistantCommit, 0, len(log))
	for _, c := range log {
		entries = append(entries, render.AssistantCommit{Short: c.Short, Subject: c.Summary, Author: c.Author, At: time.Unix(c.Time, 0), URL: commitCompareURL(p.Name, c)})
	}
	changes.Commits = render.NewAssistantRows(entries, read.Commits, changedCommitsShown, commits, commits && len(log) < read.Commits)
	return changes
}

// changedFileList is the list of project named list of the files of its
// comparison, the largest change first, the way the editor's compare answers
// them. Its version names those files, and they come along unless have names
// that version for the list.
func changedFileList(owner, project, list string, files []git.RevisionChange, truncated bool, have []string) render.AssistantFileList {
	sorted := slices.Clone(files)
	if sorted == nil {
		sorted = []git.RevisionChange{}
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Added+sorted[i].Removed > sorted[j].Added+sorted[j].Removed
	})
	data, _ := json.Marshal(sorted)
	sum := sha256.Sum256(data)
	l := render.AssistantFileList{
		Owner:     owner,
		Project:   project,
		List:      list,
		Count:     len(sorted),
		Truncated: truncated,
		Version:   hex.EncodeToString(sum[:8]),
		FileURL:   changedFileURL(project, list),
		URL:       changedListURL(project, list),
	}
	if !slices.Contains(have, list+":"+l.Version) {
		// json.Marshal escapes <, > and &, so the files stand in a script
		// element as they are.
		l.Data = template.JS(data)
	}
	return l
}

// changedFileURL opens the editor on a file of the list named list as it
// compares it, once the page set the file: an uncommitted file in the commit
// view with its diff against HEAD, a file of the pair in the compare.
// changedListURL opens it on the whole list.
func changedFileURL(project, list string) string {
	view := "compare"
	if list == render.ChangesUncommitted {
		view = "commit"
	}
	return "/projects/" + url.PathEscape(project) + "/editor?" + url.Values{"view": {view}}.Encode()
}

func changedListURL(project, list string) string {
	if list == render.ChangesUncommitted {
		return changedFileURL(project, list)
	}
	return editorCompareURL(project)
}

// commitCompareURL opens the editor's compare on what commit changed, its
// first parent against it, the pair the commit's Compare with its parent
// opens in the editor. A root commit has no parent and the editor no pair
// for it, so it opens nothing.
func commitCompareURL(project string, commit git.Commit) string {
	if commit.Parent == "" {
		return ""
	}
	query := url.Values{"view": {"compare"}, "from": {commit.Parent}, "to": {commit.SHA}}
	return "/projects/" + url.PathEscape(project) + "/editor?" + query.Encode()
}

// editorCompareURL opens the editor's compare alone on the pair the
// repository suggests, see the editor's compare view.
func editorCompareURL(project string) string {
	return "/projects/" + url.PathEscape(project) + "/editor?" + url.Values{"view": {"compare"}, "pair": {"suggested"}}.Encode()
}
