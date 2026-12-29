package web

import (
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/askpass"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/git"
)

// handleEditorGitChanges returns what the working copy carries on top of HEAD,
// one entry per changed path with the line counts, which is what feeds the
// marks in the editor's file tree.
func (s *Server) handleEditorGitChanges(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	changes, err := git.New(p.Path).Changes(c.Request.Context())
	if err != nil {
		log.Printf("editor git changes %s: %v", p.Path, err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "The changes could not be read."})
		return
	}
	s.gitWatchers.saw(p.Name, changes.State)
	c.JSON(http.StatusOK, changes)
}

// handleEditorGitBlame returns who last touched each line of the file on disk,
// so lines that are not committed yet answer as pending, which is what
// somebody who is still typing should see.
func (s *Server) handleEditorGitBlame(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	rel := c.Query("path")
	if rel == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "A file path is required."})
		return
	}
	if _, err := filesystem.ResolveUnder(p.Path, rel); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
		return
	}
	blame, err := git.New(p.Path).Blame(c.Request.Context(), rel)
	if err != nil {
		log.Printf("editor git blame %s %s: %v", p.Path, rel, err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "The blame could not be read."})
		return
	}
	c.JSON(http.StatusOK, blame)
}

// handleEditorGitCommitInfo returns what the commit panel shows before
// anything is committed: the branch the commit would land on and the last
// commit's message, which is what an amend starts from.
func (s *Server) handleEditorGitCommitInfo(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	info, err := git.New(p.Path).CommitInfo(c.Request.Context())
	if err != nil {
		log.Printf("editor git commit info %s: %v", p.Path, err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "The repository could not be read."})
		return
	}
	c.JSON(http.StatusOK, info)
}

// maxCommitDraftMessage bounds a stored draft message. It is far beyond any
// commit message and only refuses a body that cannot be one.
const maxCommitDraftMessage = 64 << 10

// handleEditorGitCommitDraft serves the commit panel's stored draft: the
// message, the picked paths and when they last moved. It is its own read, so
// a device catching up after the commitdraft event pulls the draft and
// nothing else.
func (s *Server) handleEditorGitCommitDraft(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	draft := s.commitDrafts.Get(p.Name)
	paths := draft.Paths
	if paths == nil {
		paths = []string{}
	}
	updated := ""
	if !draft.UpdatedAt.IsZero() {
		updated = draft.UpdatedAt.Format(time.RFC3339Nano)
	}
	c.JSON(http.StatusOK, gin.H{
		"message":      draft.Message,
		"paths":        paths,
		"amend":        draft.Amend,
		"amendMessage": draft.AmendMessage,
		"updatedAt":    updated,
	})
}

type editorCommitDraftRequest struct {
	Message      string   `json:"message"`
	Paths        []string `json:"paths"`
	Amend        bool     `json:"amend"`
	AmendMessage string   `json:"amendMessage"`
}

// handleEditorGitCommitDraftSave stores what the panel holds: every pause in
// typing and every pick lands here. Only a save that changed something is
// published, so the other devices are not woken for a draft that already is
// what they hold.
func (s *Server) handleEditorGitCommitDraftSave(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	var req editorCommitDraftRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The request could not be read."})
		return
	}
	if len(req.Message) > maxCommitDraftMessage || len(req.AmendMessage) > maxCommitDraftMessage {
		c.JSON(http.StatusBadRequest, gin.H{"error": "That message is too long."})
		return
	}
	for _, rel := range req.Paths {
		if _, err := filesystem.ResolveUnder(p.Path, rel); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
			return
		}
	}
	draft, changed := s.commitDrafts.Save(p.Name, commitDraft{
		Message:      req.Message,
		Paths:        req.Paths,
		Amend:        req.Amend,
		AmendMessage: req.AmendMessage,
	})
	if changed {
		s.publishCommitDraft(p.Name)
	}
	response := gin.H{"saved": true}
	if !draft.UpdatedAt.IsZero() {
		response["updatedAt"] = draft.UpdatedAt.Format(time.RFC3339Nano)
	}
	c.JSON(http.StatusOK, response)
}

type editorCommitRequest struct {
	Message string   `json:"message"`
	Paths   []string `json:"paths"`
	Amend   bool     `json:"amend"`
	Push    bool     `json:"push"`
}

// handleEditorGitCommit records the picked paths as a commit. What git refuses
// travels back in git's own words: a hook that said no, a missing identity, a
// merge that forbids a partial commit are all sentences the person in front of
// the panel can act on, and no wording of ours says it better. A successful
// commit publishes the git event itself, base moved, so every other open
// editor of the project follows without waiting for the poller's next round.
func (s *Server) handleEditorGitCommit(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	var req editorCommitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The request could not be read."})
		return
	}
	req.Message = strings.TrimSpace(req.Message)
	if req.Message == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "A commit message is required."})
		return
	}
	// An amend may come with no paths at all: it then rewrites the message of
	// the last commit and nothing else.
	if len(req.Paths) == 0 && !req.Amend {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Pick at least one change to commit."})
		return
	}
	for _, rel := range req.Paths {
		if _, err := filesystem.ResolveUnder(p.Path, rel); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
			return
		}
	}
	// The commit and its ride-along push are one write, so the working copy is
	// taken once and held over both: a checkout that slipped between them
	// would push a branch nobody meant.
	writeKeys, ok := s.takeGitWrite(c, p)
	if !ok {
		return
	}
	defer s.gitWrites.release(writeKeys...)
	// The bridge for the ride-along push is opened before the commit, not
	// between the two: a refused bridge has to refuse the whole request, and
	// after the commit there would be nothing left to refuse.
	var action *askpass.Action
	var prompt *git.Prompt
	if req.Push {
		var ok bool
		if action, prompt, ok = s.promptAction(c, p.Name, "push"); !ok {
			c.JSON(http.StatusConflict, gin.H{"error": gitInUse})
			return
		}
		if action != nil {
			defer action.End()
		}
	}
	result, err := git.New(p.Path).Commit(gitWriteContext(c), req.Message, req.Paths, req.Amend)
	if err != nil {
		log.Printf("editor git commit %s: %v", p.Path, err)
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	// The push rides behind the commit and never undoes it: a commit whose
	// push is refused is a successful commit with the refusal in the answer,
	// which is also why this stays a 200.
	response := gin.H{"hash": result.Hash, "subject": result.Subject, "pushed": false}
	if req.Push {
		pushRepo := git.New(p.Path)
		if prompt != nil {
			pushRepo = pushRepo.WithPrompt(prompt)
		}
		if err := pushRepo.Push(gitWriteContext(c), false); err != nil {
			log.Printf("editor git push %s: %v", p.Path, err)
			response["pushError"] = promptRefusal(action, err)
		} else {
			response["pushed"] = true
		}
	}
	// The commit spent the draft, on every device: the panel that sent it
	// empties itself, the others hear it here.
	if s.commitDrafts.Clear(p.Name) {
		s.publishCommitDraft(p.Name)
	}
	s.publishGit(p.Name, true)
	c.JSON(http.StatusOK, response)
}

// editorLogPage is one page of history: small enough for a sheet, large
// enough that paging is the exception.
const editorLogPage = 30

// editorRefsCap bounds one round of the picker's list, per kind and not
// across all of them, so a repository full of tags cannot push the branches
// out. Without a search text it caps the recently moved, with one it caps the
// matches, which is what makes it a page and not the whole world: while the
// browser did the filtering this had to be large enough to hold everything
// somebody might type, and now the typing is answered by git, so it is the
// size of a list a person reads.
const editorRefsCap = 50

// editorFetchMaxAge is how old the last fetch may be before an automatic one
// runs. Opening the git surface and listing remote branches want counts that
// are roughly current, not a network round trip on every glance.
const editorFetchMaxAge = 2 * time.Minute

// handleEditorGitLog answers one page of history, newest first: the file's
// with ?path=, the project's without one. ?skip= pages through it, and the
// answer says whether older commits exist beyond the page.
func (s *Server) handleEditorGitLog(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	rel := c.Query("path")
	if rel != "" {
		if _, err := filesystem.ResolveUnder(p.Path, rel); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
			return
		}
	}
	skip, _ := strconv.Atoi(c.Query("skip"))
	page, err := git.New(p.Path).Log(c.Request.Context(), rel, skip, editorLogPage)
	if err != nil {
		log.Printf("editor git log %s: %v", p.Path, err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "The history could not be read."})
		return
	}
	c.JSON(http.StatusOK, page)
}

// editorRefKinds is what `?kinds=` may name, and the answer when it names
// nothing: the three kinds of name, which is what the branch picker asks for
// and what an older page that knows no parameter at all still gets.
var editorRefKinds = map[string]bool{
	git.KindBranch: true,
	git.KindRemote: true,
	git.KindTag:    true,
	git.KindCommit: true,
}

// handleEditorGitRefs answers one round of a picker's search: the names, and
// with `kinds=…,commit` the commits too. `?q=` is what was typed, and the
// search runs here and not in the browser, because the browser only ever had
// the first `editorRefsCap` names of each kind to search through and a
// repository is not obliged to keep the interesting one among them.
//
// It only reads: a client that wants the remotes up to date first asks the
// quiet fetch for it (`POST .../git/fetch` with auto), which is the one route
// that touches the network, so nothing a GET can be talked into changes
// anything.
func (s *Server) handleEditorGitRefs(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	kinds := []string{git.KindBranch, git.KindRemote, git.KindTag}
	if asked := c.Query("kinds"); asked != "" {
		kinds = kinds[:0]
		for _, kind := range strings.Split(asked, ",") {
			kind = strings.TrimSpace(kind)
			if editorRefKinds[kind] {
				kinds = append(kinds, kind)
			}
		}
	}
	found, err := git.New(p.Path).Refs(c.Request.Context(), git.RefSearch{
		Text:  c.Query("q"),
		Kinds: kinds,
		Limit: editorRefsCap,
	})
	if err != nil {
		log.Printf("editor git refs %s: %v", p.Path, err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "The refs could not be read."})
		return
	}
	c.JSON(http.StatusOK, found)
}
