package web

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/askpass"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/git"
	"github.com/marein/dev-cockpit/internal/project"
)

// gitWriteContext is what a git write runs on: everything the request
// carries, except its cancellation. A browser that goes away, by a closed tab,
// a phone that locked or a line that dropped, must never end a write halfway
// through, because ending one means SIGKILL to the whole process group: a
// checkout stopped mid working copy, or half a clone left in the project
// directory, which git then refuses to clone into ever again. What ends a
// write is its own timeout, minutes long and the package's own, and nothing
// else. A read may keep hanging on the request, there is nobody left to
// answer it anyway.
func gitWriteContext(c *gin.Context) context.Context {
	return context.WithoutCancel(c.Request.Context())
}

// gitInUse is what a second write on the same working copy reads, whichever
// page it came from. It names the repository and not the page, because that
// is what is busy, and not the project either: two projects can share one.
const gitInUse = "Another git action is already running in this repository. Wait for it to finish and try again."

// gitUnknownCopy is what a write reads when the working copy could not even
// be named. It is not the busy refusal: nothing is running, nothing was
// started, and git is what did not answer.
const gitUnknownCopy = "The repository could not be read, so this action was not started. Try again."

// gitWriteKeys names everything one write holds, and it is deliberately more
// than one name.
//
// The working copy is the name that makes two projects in one checkout meet,
// a project below the repository root included: keyed by the project alone
// they would take a lock each and let a checkout and a commit run at each
// other, which is the one thing this lock exists for.
//
// The project path is the name that exists before any repository does, and it
// is the clone's. A clone starts in an empty directory and git creates the
// `.git` in it within the first moments, so the working copy resolves long
// before the clone is through: taken alone, the clone would hold the project
// path while every write arriving a moment later resolves the fresh git
// directory and walks straight past it, for the minutes the clone still runs.
// Both names together close that, and they cost nothing extra, the project
// path is already in hand.
//
// A git that could not be asked ends the write here instead of guessing
// (`git.ErrNoAnswer`, kept apart from "no repository" in `WorkingCopy`): a
// guessed name is a name another write may not take, and two names for one
// working copy are no lock. Resolving costs the one rev-parse every git read
// starts with, milliseconds in front of a write that runs for seconds or
// minutes.
// typedBranchName turns what somebody typed for a new branch into the name
// git takes, see git.NormalizeBranchName, and words the two ways nothing
// usable was typed: nothing at all, or nothing that survives the rule. The
// worktree create and the editor's New branch share it, one rule on the
// server for what either surface sends.
func typedBranchName(raw string) (string, error) {
	typed := strings.TrimSpace(raw)
	if typed == "" {
		return "", errors.New("A name for the new branch is required.")
	}
	name := git.NormalizeBranchName(typed)
	if name == "" {
		return "", fmt.Errorf("%q leaves nothing git takes as a branch name.", typed)
	}
	return name, nil
}

func gitWriteKeys(c *gin.Context, p project.Project) ([]string, bool) {
	key, inRepo, err := git.New(p.Path).WorkingCopy(c.Request.Context())
	if err != nil {
		return nil, false
	}
	if !inRepo {
		return []string{p.Path}, true
	}
	return []string{p.Path, key}, true
}

// takeGitWrite claims the working copy for one write and answers the refusal
// itself: a 409 when somebody else holds it, a 502 when git could not say
// what is being written at all. Every write route starts with it, and the
// caller releases the keys it hands back when the handler returns.
//
// A try and not a wait: the second request would otherwise sit behind a
// checkout for as long as that checkout takes, with a spinner and no way to
// tell the two apart. Refusing says which of the two happened.
func (s *Server) takeGitWrite(c *gin.Context, p project.Project) ([]string, bool) {
	keys, ok := gitWriteKeys(c, p)
	if !ok {
		log.Printf("editor git write %s: the working copy could not be named", p.Path)
		c.JSON(http.StatusBadGateway, gin.H{"error": gitUnknownCopy})
		return nil, false
	}
	if s.gitWrites.try(keys...) {
		return keys, true
	}
	c.JSON(http.StatusConflict, gin.H{"error": gitInUse})
	return nil, false
}

// gitWrite is the one way through for the sheet's write actions. Push, the
// explicit fetch, pull, checkout and clone each differ in a single line, the
// call they make on the repository, and everything around that line is the
// same in the same order: take the working copy, open the askpass bridge,
// hand the repository the bridge, and turn a refusal into a 409 in git's
// words. Written out five times, that order is five places to keep in step.
//
// What is left to a handler is what actually differs: bind its body, name the
// action, and answer. The bookkeeping ends when it returns, so a caller may
// only publish and answer while the answer is true, and must return at once
// when it is false: the refusal has been written by then, and the lock and
// the bridge are already on their way out.
//
// Three writes are deliberately not on this path, because they are not this
// shape. The commit opens its ride-along push's bridge before the commit and
// holds one lock across two calls; the created branch touches nothing that
// could ask and opens no bridge at all; and the quiet fetch holds a lock of
// its own that a commit or a push must never meet.
func (s *Server) gitWrite(c *gin.Context, p project.Project, name string, write func(*git.Repo) error) bool {
	if err := s.runGitWrite(c, p, name, write); err != nil {
		status := http.StatusConflict
		if errors.Is(err, errGitUnknownCopy) {
			status = http.StatusBadGateway
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return false
	}
	return true
}

// errGitUnknownCopy is the one refusal a caller has to tell apart from the
// others: git could not say what is being written, which is the surfaces'
// 502 and not the 409 every decided refusal is.
var errGitUnknownCopy = errors.New(gitUnknownCopy)

// runGitWrite is that same order without an answer: every refusal comes back
// as an error, so a surface that does not speak JSON, the create form's
// clone, can put it in a flash instead. gitWrite is this plus the status
// codes.
func (s *Server) runGitWrite(c *gin.Context, p project.Project, name string, write func(*git.Repo) error) error {
	keys, ok := gitWriteKeys(c, p)
	if !ok {
		log.Printf("git write %s: the working copy could not be named", p.Path)
		return errGitUnknownCopy
	}
	if !s.gitWrites.try(keys...) {
		return errors.New(gitInUse)
	}
	defer s.gitWrites.release(keys...)
	action, prompt, open := s.promptAction(c, p.Name, name)
	if !open {
		return errors.New(gitInUse)
	}
	if action != nil {
		defer action.End()
	}
	repo := git.New(p.Path)
	if prompt != nil {
		repo = repo.WithPrompt(prompt)
	}
	if err := write(repo); err != nil {
		log.Printf("git %s %s: %v", name, p.Path, err)
		return errors.New(promptRefusal(action, err))
	}
	return nil
}

type editorPushRequest struct {
	Force bool `json:"force"`
}

// handleEditorGitPush pushes the current branch to its upstream, on its own,
// without a commit in front of it. force is force-with-lease and sits behind
// the client's explicit confirmation; what git refuses comes back in git's
// words, like the commit's refusals do.
func (s *Server) handleEditorGitPush(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	var req editorPushRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The request could not be read."})
		return
	}
	if !s.gitWrite(c, p, "push", func(repo *git.Repo) error {
		return repo.Push(gitWriteContext(c), req.Force)
	}) {
		return
	}
	// The push moved the remote tracking ref, so ahead is stale everywhere;
	// the base did not move, no open diff has to refetch anything.
	s.publishGit(p.Name, false)
	c.JSON(http.StatusOK, gin.H{"pushed": true})
}

type editorFetchRequest struct {
	Auto bool `json:"auto"`
}

// handleEditorGitFetch fetches the remotes. auto is the quiet path the git
// surface takes when it opens: it only runs when the last fetch is old, so a
// glance costs no network. The explicit action always runs.
func (s *Server) handleEditorGitFetch(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	var req editorFetchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The request could not be read."})
		return
	}
	// fetched is what the answer and the event hang on, so it starts false:
	// a repository without a remote fetches nothing, and telling every open
	// editor that something moved would be a round for nothing.
	fetched := false
	if req.Auto {
		fetched = s.quietFetch(c, p)
		if fetched {
			s.publishGit(p.Name, false)
		}
	} else {
		var ok bool
		if fetched, ok = s.fetchRemotes(c, p); !ok {
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"fetched": fetched})
}

// fetchRemotes is the fetch somebody started: the write lock, the askpass
// bridge and git's own words on a refusal, plus the event a fetch that
// brought something owes every open page. It answers whether one ran and
// whether the request is still the caller's to answer, a refusal has written
// its own status by then.
//
// It is a function rather than one handler's body because the create form's
// resync is the same act on another page (handleProjectFetch): one fetch,
// asked for by a person, wherever the button stands.
func (s *Server) fetchRemotes(c *gin.Context, p project.Project) (bool, bool) {
	fetched := false
	if !s.gitWrite(c, p, "fetch", func(repo *git.Repo) error {
		var err error
		fetched, err = repo.Fetch(gitWriteContext(c))
		return err
	}) {
		return false, false
	}
	if fetched {
		s.publishGit(p.Name, false)
	}
	return fetched, true
}

// quietFetchKeys names what the fetch nobody asked for holds. They are the
// working copy's names with a mark of their own in front, so two quiet
// fetches on one working copy still meet: FETCH_HEAD only ages once the running
// one is through, and a sheet plus a branch list on a slow line would otherwise
// start two that fight over the same refs. A commit, a push, a checkout or a
// clone never meet them at all.
//
// Sharing the write lock is what this used to do, and it was the wrong
// question asked twice: that lock is for "somebody is rewriting the working
// copy", and a fetch writes remote refs and touches no file on disk. On a
// remote that does not answer, the quiet fetch behind an opening sheet held
// it for as long as its budget lasted, and every commit and push of those
// minutes was refused as busy with nothing on the page running.
func quietFetchKeys(keys []string) []string {
	quiet := make([]string, 0, len(keys))
	for _, key := range keys {
		quiet = append(quiet, "quiet-fetch\x00"+key)
	}
	return quiet
}

// quietFetch is the fetch the git surface runs on its way in. It stays quiet
// in both directions: it runs uninvited, so it may never open a dialog, and
// it refuses nothing either. A lock it cannot take, a git that cannot say
// what it would be writing, a remote that is not there and a fetch that
// failed all end the same way, with false and no word, because there is
// nothing on the page that said this was happening.
func (s *Server) quietFetch(c *gin.Context, p project.Project) bool {
	keys, named := gitWriteKeys(c, p)
	if !named {
		return false
	}
	quiet := quietFetchKeys(keys)
	if !s.gitWrites.try(quiet...) {
		return false
	}
	defer s.gitWrites.release(quiet...)
	fetched, err := git.New(p.Path).FetchIfStale(gitWriteContext(c), editorFetchMaxAge)
	if err != nil {
		log.Printf("editor git quiet fetch %s: %v", p.Path, err)
		return false
	}
	return fetched
}

// handleEditorGitPull brings the current branch up to its upstream, fast
// forward only: a branch that drifted apart is refused in git's words and the
// working copy stands untouched, there is no merge and no stash behind this
// route. There is nothing to bind, the pull carries no parameters.
func (s *Server) handleEditorGitPull(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	if !s.gitWrite(c, p, "pull", func(repo *git.Repo) error {
		return repo.Pull(gitWriteContext(c))
	}) {
		return
	}
	s.publishGit(p.Name, true)
	c.JSON(http.StatusOK, gin.H{"pulled": true})
}

type editorCheckoutRequest struct {
	Branch string `json:"branch"`
}

// handleEditorGitCheckout switches the working copy to a branch, a remote one
// included, which creates the local tracking branch on the way. Local changes
// the switch would overwrite are git's refusal to make, and it travels back
// in git's words with the working copy untouched.
func (s *Server) handleEditorGitCheckout(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	var req editorCheckoutRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The request could not be read."})
		return
	}
	if !s.gitWrite(c, p, "checkout", func(repo *git.Repo) error {
		return repo.Checkout(gitWriteContext(c), req.Branch)
	}) {
		return
	}
	s.publishGit(p.Name, true)
	c.JSON(http.StatusOK, gin.H{"branch": req.Branch})
}

type editorCloneRequest struct {
	URL string `json:"url"`
}

// handleEditorGitClone fills a project that is not a repository yet, straight
// into the project directory. git's refusals travel back in its words: a
// directory that already holds anything, and a remote that wants credentials
// this host cannot produce on its own.
func (s *Server) handleEditorGitClone(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	var req editorCloneRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The request could not be read."})
		return
	}
	// This is the write the project path key exists for: the directory holds no
	// repository at the start and a `.git` moments later, so the name the clone
	// took would stop being the name a second write resolves. The project path
	// is the same at both ends and holds for the clone's whole run.
	if !s.gitWrite(c, p, "clone", func(repo *git.Repo) error {
		return repo.Clone(gitWriteContext(c), req.URL)
	}) {
		return
	}
	s.publishGit(p.Name, true)
	c.JSON(http.StatusOK, gin.H{"cloned": true})
}

type editorBranchRequest struct {
	Branch string `json:"branch"`
}

// handleEditorGitBranch creates a branch at the current HEAD and switches to
// it. The commit under HEAD does not move, so the event says the base stood.
// The name is normalized here the way the client previews it, see
// typedBranchName, and the answer names the branch as it was made.
// Nothing on this path can ask anything, so no bridge is opened here and the
// request carries no prompt key to open one with; the client agrees, it runs
// this action with `ask: false` and has no key to send.
func (s *Server) handleEditorGitBranch(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	var req editorBranchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The request could not be read."})
		return
	}
	name, err := typedBranchName(req.Branch)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	writeKeys, ok := s.takeGitWrite(c, p)
	if !ok {
		return
	}
	defer s.gitWrites.release(writeKeys...)
	if err := git.New(p.Path).CreateBranch(gitWriteContext(c), name); err != nil {
		log.Printf("editor git branch %s: %v", p.Path, err)
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	s.publishGit(p.Name, false)
	c.JSON(http.StatusOK, gin.H{"branch": name})
}

type editorTagRequest struct {
	SHA     string `json:"sha"`
	Tag     string `json:"tag"`
	Message string `json:"message"`
	Push    bool   `json:"push"`
}

// handleEditorGitTag names a commit and, when asked, sends that tag to the
// remote. The two are one write and one bridge, like the commit and its
// ride-along push: the bridge is opened before the tag is created, because a
// refused bridge has to refuse the whole request, and a tag whose push is
// refused stands as a tag, so the answer stays a 200 and carries `pushed`
// with `pushError` beside it. Nothing here moves the working copy or HEAD, so
// the event says the base stood; what moved is a name every open editor shows
// in its history.
func (s *Server) handleEditorGitTag(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	var req editorTagRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The request could not be read."})
		return
	}
	writeKeys, ok := s.takeGitWrite(c, p)
	if !ok {
		return
	}
	defer s.gitWrites.release(writeKeys...)
	var action *askpass.Action
	var prompt *git.Prompt
	if req.Push {
		var open bool
		if action, prompt, open = s.promptAction(c, p.Name, "push tag"); !open {
			c.JSON(http.StatusConflict, gin.H{"error": gitInUse})
			return
		}
		if action != nil {
			defer action.End()
		}
	}
	if err := git.New(p.Path).Tag(gitWriteContext(c), req.Tag, req.SHA, req.Message); err != nil {
		log.Printf("editor git tag %s: %v", p.Path, err)
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	response := gin.H{"tag": req.Tag, "pushed": false}
	if req.Push {
		repo := git.New(p.Path)
		if prompt != nil {
			repo = repo.WithPrompt(prompt)
		}
		if err := repo.PushTag(gitWriteContext(c), req.Tag); err != nil {
			log.Printf("editor git push tag %s: %v", p.Path, err)
			response["pushError"] = promptRefusal(action, err)
		} else {
			response["pushed"] = true
		}
	}
	s.publishGit(p.Name, false)
	c.JSON(http.StatusOK, response)
}

type editorTagNameRequest struct {
	Tag string `json:"tag"`
	// Remote says whether the deletion reaches past this repository. It is
	// never implied: what a remote holds is what everybody else sees.
	Remote bool `json:"remote"`
}

// handleEditorGitTagPush sends a tag that already exists, which is the half
// the create dialog leaves behind when its box stays unticked, and the only
// way to publish a tag a coder made on the command line.
func (s *Server) handleEditorGitTagPush(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	var req editorTagNameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The request could not be read."})
		return
	}
	if !s.gitWrite(c, p, "push tag", func(repo *git.Repo) error {
		return repo.PushTag(gitWriteContext(c), req.Tag)
	}) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"tag": req.Tag, "pushed": true})
}

// handleEditorGitTagDelete takes a tag away here, and on the remote when that
// was asked for. The two are one write and one bridge: the local deletion
// stands whatever the remote answers, so a refused remote deletion comes back
// beside a 200 like the commit's push does, and the client says both halves.
func (s *Server) handleEditorGitTagDelete(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	var req editorTagNameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The request could not be read."})
		return
	}
	writeKeys, ok := s.takeGitWrite(c, p)
	if !ok {
		return
	}
	defer s.gitWrites.release(writeKeys...)
	var action *askpass.Action
	var prompt *git.Prompt
	if req.Remote {
		var open bool
		if action, prompt, open = s.promptAction(c, p.Name, "delete tag"); !open {
			c.JSON(http.StatusConflict, gin.H{"error": gitInUse})
			return
		}
		if action != nil {
			defer action.End()
		}
	}
	if err := git.New(p.Path).DeleteTag(gitWriteContext(c), req.Tag); err != nil {
		log.Printf("editor git tag delete %s: %v", p.Path, err)
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	response := gin.H{"tag": req.Tag, "remote": false}
	if req.Remote {
		repo := git.New(p.Path)
		if prompt != nil {
			repo = repo.WithPrompt(prompt)
		}
		if err := repo.DeleteRemoteTag(gitWriteContext(c), req.Tag); err != nil {
			log.Printf("editor git tag delete remote %s: %v", p.Path, err)
			response["remoteError"] = promptRefusal(action, err)
		} else {
			response["remote"] = true
		}
	}
	s.publishGit(p.Name, false)
	c.JSON(http.StatusOK, response)
}

type editorRevertRequest struct {
	Path string `json:"path"`
}

// handleEditorGitRevert discards what the working copy carries under one path,
// a file or a directory, back to HEAD: tracked changes are restored, staged
// edits included, and what has no state in HEAD is deleted, which the client's
// confirmation says before this is called. A local action like the created
// branch: nothing on this path can ask anything, so no bridge is opened and
// the client runs it with ask false. What git refuses travels back in git's
// words; the base does not move, so the event says the worktree did.
func (s *Server) handleEditorGitRevert(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	var req editorRevertRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The request could not be read."})
		return
	}
	if req.Path == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "A path is required."})
		return
	}
	if _, err := filesystem.ResolveUnder(p.Path, req.Path); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
		return
	}
	writeKeys, ok := s.takeGitWrite(c, p)
	if !ok {
		return
	}
	defer s.gitWrites.release(writeKeys...)
	if err := git.New(p.Path).Revert(gitWriteContext(c), req.Path); err != nil {
		log.Printf("editor git revert %s: %v", p.Path, err)
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	s.publishGit(p.Name, false)
	c.JSON(http.StatusOK, gin.H{"reverted": true})
}

// handleEditorGitWatch registers one client's interest in a project for a short
// window. That window is what keeps the project's poller running, so a page
// renews it while it is open and nothing polls once the last editor is gone.
// Watching false means there is nothing to renew, either because git or because
// the poll is turned off.
func (s *Server) handleEditorGitWatch(c *gin.Context) {
	p, ok := s.editorProject(c)
	if !ok {
		return
	}
	watching := s.watchProjectGit(p, s.editorSettings())
	c.JSON(http.StatusOK, gin.H{"watching": watching, "seconds": int(gitWatchWindow / time.Second)})
}
