package web

import (
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/editorintelligence"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/project"
)

type editorSaveForm struct {
	Path    string `form:"path"`
	Content string `form:"content"`
	Version string `form:"version"`
}

type editorMoveForm struct {
	Path      string `form:"path"`
	Dir       string `form:"dir"`
	Overwrite string `form:"overwrite"`
}

type editorPathForm struct {
	Path string `form:"path" binding:"required"`
}

type editorRenameForm struct {
	Path    string `form:"path" binding:"required"`
	NewName string `form:"newName" binding:"required"`
}

type editorPreviewForm struct {
	Content string `form:"content"`
}

type editorHeadingsForm struct {
	Content   string `form:"content"`
	Line      int    `form:"line"`
	Character int    `form:"character"`
}

// handleEditorList returns the directory listing at ?path= as JSON.
func (s *Server) handleEditorList(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	entries, err := filesystem.ListDir(root.Path, c.Query("path"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
		return
	}
	// The signature travels with the listing so the client can hand it back on
	// its watch: it is how the server tells whether the rows a browser shows are
	// still the ones on the disk, without the browser hashing anything itself.
	answer := gin.H{"path": c.Query("path"), "entries": entries, "sig": filesystem.DirSignature(entries)}
	if root.isWorkspace() && c.Query("path") == "" {
		answer["bare"] = !root.holdsFiles(entries)
	}
	c.JSON(http.StatusOK, answer)
}

// handleEditorReadFile returns a file's text content at ?path= as JSON, with
// the version of exactly those bytes: the save carries it back, and that is
// what lets the write refuse to land on a file somebody else has written since
// (see filesystem.WriteFileTextIfUnchanged). Files the editor cannot edit
// (binary or too large) answer with a binary marker and their size, so the
// client can show a viewer or a download instead, and carry no version, there
// is no buffer of them to save.
func (s *Server) handleEditorReadFile(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	content, version, err := filesystem.ReadFileText(root.Path, c.Query("path"))
	// A PDF can be plain text throughout, it still belongs in the viewer.
	if err == nil && strings.EqualFold(filepath.Ext(c.Query("path")), ".pdf") {
		err = filesystem.ErrBinary
	}
	if err != nil {
		if errors.Is(err, filesystem.ErrBinary) || errors.Is(err, filesystem.ErrTooLarge) {
			if _, info, statErr := filesystem.ResolveExistingFile(root.Path, c.Query("path")); statErr == nil {
				c.JSON(http.StatusOK, gin.H{"path": c.Query("path"), "binary": true, "size": info.Size()})
				return
			}
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"path":         c.Query("path"),
		"content":      content,
		"version":      version,
		"editorConfig": filesystem.EditorConfigForFile(root.Path, c.Query("path")),
	})
}

// inlineImageExt lists the raster image types the editor's viewer may load
// inline. Everything else is only served as an attachment; notably SVG, which
// could run scripts when navigated to directly.
var inlineImageExt = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
	".webp": true, ".avif": true, ".bmp": true, ".ico": true,
}

// inlineMediaExt are the types the viewer plays in place. They render in a
// media element, never as a document, so they carry no script risk. Serving
// them inline also keeps Range requests working, which is what lets the player
// seek instead of downloading the whole file first.
var inlineMediaExt = map[string]bool{
	".mp4": true, ".m4v": true, ".webm": true, ".ogv": true, ".mov": true,
	".mp3": true, ".m4a": true, ".wav": true, ".oga": true, ".ogg": true, ".flac": true,
}

// handleEditorRaw streams the file at ?path= as bytes. With ?download=1, or
// for any type not safe to render inline, it is sent as an attachment.
func (s *Server) handleEditorRaw(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	target, _, err := filesystem.ResolveExistingFile(root.Path, c.Query("path"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	name := filepath.Base(target)
	ext := strings.ToLower(filepath.Ext(name))
	if c.Query("download") == "1" || !(inlineImageExt[ext] || inlineMediaExt[ext]) {
		c.Header("Content-Disposition", attachmentAs(name))
	}
	c.File(target)
}

// handleEditorSaveFile writes editor content back to disk, and only onto the
// file the buffer was loaded from. The version the load path answered comes
// back with the save; a save whose version no longer describes the disk writes
// nothing and is refused with a 409 that names which of the two happened. The
// comparison itself is the filesystem package's, not this handler's, so the
// only place that decides whether a write may land is the one that writes.
//
// Nothing here can force the write, and there is deliberately no flag that
// could: the browser's two dialogs either leave the buffer alone, replace it
// with what is on disk, or write it as a new file where the old one is gone.
// A save without a version is the create path and writes, because a file
// created in the editor is saved before anything ever read it back.
func (s *Server) handleEditorSaveFile(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	var form editorSaveForm
	if err := c.ShouldBind(&form); err != nil || form.Path == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "A file path is required."})
		return
	}
	if !root.mayWrite(c, placeAt(form.Path)) {
		return
	}
	if !guestLoaded(c, form.Version) {
		return
	}
	entry, version, err := filesystem.WriteFileTextIfUnchanged(root.Path, form.Path, []byte(form.Content), form.Version)
	if err != nil {
		if kind := saveConflictKind(err); kind != "" {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "conflict": kind})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"entry": entry, "version": version})
}

// saveConflictKind names the refusal in the one word the browser dispatches on,
// and answers "" for everything that is a plain error. The two are apart
// because the dialogs are: a changed file offers to be read back over the
// buffer, a deleted one offers to be written again, and offering the wrong one
// is offering nothing. It is the save route's own marker, next to the boolean
// `conflict` the move, copy and upload routes answer a taken name with
// (editorWriteError): same field name, two routes, and neither reads the
// other's answers.
func saveConflictKind(err error) string {
	switch {
	case errors.Is(err, filesystem.ErrFileDeleted):
		return "deleted"
	case errors.Is(err, filesystem.ErrFileChanged):
		return "changed"
	}
	return ""
}

// handleEditorCreateFile creates a new empty file.
func (s *Server) handleEditorCreateFile(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	var form editorPathForm
	if err := c.ShouldBind(&form); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "A path is required."})
		return
	}
	if !root.mayWrite(c, placeAt(form.Path)) {
		return
	}
	entry, err := filesystem.CreateFile(root.Path, form.Path)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"entry": entry})
}

// handleEditorCreateDir creates a new directory.
func (s *Server) handleEditorCreateDir(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	var form editorPathForm
	if err := c.ShouldBind(&form); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "A path is required."})
		return
	}
	if !root.mayWrite(c, placeAt(form.Path)) {
		return
	}
	entry, err := filesystem.CreateDir(root.Path, form.Path)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"entry": entry})
}

// handleEditorDeletePath removes a file or directory.
func (s *Server) handleEditorDeletePath(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	var form editorPathForm
	if err := c.ShouldBind(&form); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "A path is required."})
		return
	}
	if !root.mayWrite(c, placeAt(form.Path)) {
		return
	}
	entry, err := filesystem.DeleteEntry(root.Path, form.Path)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"entry": entry})
}

// handleEditorRename renames a file or directory within its parent directory.
func (s *Server) handleEditorRename(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	var form editorRenameForm
	if err := c.ShouldBind(&form); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "A path and a new name are required."})
		return
	}
	if !root.mayWrite(c, placeAt(form.Path), placeRenamed(form.Path, form.NewName)) || !s.guestMayName(c, root, placeRenamed(form.Path, form.NewName)) {
		return
	}
	entry, err := filesystem.RenameEntry(root.Path, form.Path, form.NewName)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
		return
	}
	// Only here the server knows the old and the new name.
	s.entryMoved(root, form.Path, entry.RelPath)
	c.JSON(http.StatusOK, gin.H{"entry": entry})
}

// editorWriteError answers a failed write. A name that is already taken gets a
// 409 with a conflict flag, so the browser can ask whether to overwrite instead
// of ending the drag or the upload with a plain error.
func editorWriteError(c *gin.Context, err error) {
	if errors.Is(err, filesystem.ErrExists) {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "conflict": true})
		return
	}
	c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
}

// handleEditorMove moves a file or folder into another folder, keeping its name.
// It backs the drag and drop in the file tree.
func (s *Server) handleEditorMove(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	var form editorMoveForm
	if err := c.ShouldBind(&form); err != nil || form.Path == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "A path and a target folder are required."})
		return
	}
	if !root.mayWrite(c, placeAt(form.Path), placeMoved(form.Path, form.Dir)) {
		return
	}
	entry, err := filesystem.MoveEntry(root.Path, form.Path, form.Dir, form.Overwrite == "1")
	if err != nil {
		editorWriteError(c, err)
		return
	}
	s.entryMoved(root, form.Path, entry.RelPath)
	c.JSON(http.StatusOK, gin.H{"entry": entry})
}

// handleEditorExtract unpacks a tar, tar.gz or zip into a new folder next to it.
func (s *Server) handleEditorExtract(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	var form editorPathForm
	if err := c.ShouldBind(&form); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "A file path is required."})
		return
	}
	if !root.mayWrite(c, placeExtracted(form.Path)) {
		return
	}
	entry, err := filesystem.ExtractArchive(root.Path, form.Path)
	if err != nil {
		editorWriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"entry": entry})
}

// handleEditorArchive streams a folder as a tar.gz. Both server platforms write
// it from the standard library, and macOS, Linux and Windows all unpack it with
// their built in tar.
func (s *Server) handleEditorArchive(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	dir, err := filesystem.ResolveUnder(root.Path, c.Query("path"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
		return
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Folder not found."})
		return
	}
	name := filepath.Base(dir)
	if dir == filepath.Clean(root.Path) {
		name = root.Name
	}
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Type", "application/gzip")
	c.Header("Content-Disposition", "attachment; filename=\""+name+".tar.gz\"")
	// The size is unknown up front, so this streams; an error mid stream can only
	// truncate the download, it is logged and the connection closed.
	if err := filesystem.WriteTarGz(c.Writer, dir, name); err != nil {
		log.Printf("editor archive %s: %v", dir, err)
		c.Abort()
	}
}

// handleEditorCopy copies a file or folder into another folder. It backs the
// copy and paste entries in the tree menu, whose clipboard lives in the browser.
func (s *Server) handleEditorCopy(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	var form editorMoveForm
	if err := c.ShouldBind(&form); err != nil || form.Path == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "A path and a target folder are required."})
		return
	}
	if !root.mayWrite(c, placeCopied(form.Path, form.Dir)) {
		return
	}
	entry, err := filesystem.CopyEntry(root.Path, form.Path, form.Dir, form.Overwrite == "1")
	if err != nil {
		editorWriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"entry": entry})
}

// handleEditorFiles answers one quick open query with the best matching paths,
// feeding the quick open palette. With ?path= it answers for that directory
// only; the paths stay relative to the project either way.
//
// It used to ship the project's whole file list and let the browser filter it,
// which meant the list was capped and everything past the cap was unreachable:
// in a large project the palette could not open a file in src/ at all. Now the
// match runs here against a cached index of every path, and only the handful of
// paths the palette renders goes over the wire.
func (s *Server) handleEditorFiles(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	res, err := s.quickOpen.Query(root.Path, c.Query("q"), c.Query("path"), s.exclusions(), filesystem.QuickOpenLimit)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"files": res.Paths,
		// truncated means "there are more matches than the ones shown", which is
		// what the palette's footnote reports.
		"truncated": res.Total > len(res.Paths),
		"total":     res.Total,
		"indexed":   res.Indexed,
	})
}

// editorPollKey marks a POST below /editor that writes nothing. The two watch
// renewals are exactly that, a poll that carries a body, and they run every few
// seconds for as long as an editor is open: dropping the quick open index on
// them would rebuild it around the clock and defeat the one thing the file tick
// is careful about, which is to touch that index only where a directory really
// moved.
const editorPollKey = "editorPoll"

func editorPoll(c *gin.Context) { c.Set(editorPollKey, true) }

// invalidateQuickOpenAfterWrite drops the project's quick open index after a
// request that changed the tree, so a file is findable the moment it exists
// instead of after the staleness bound expires. Reads pass straight through.
func (s *Server) invalidateQuickOpenAfterWrite(c *gin.Context) {
	// Every route below /editor is editor action for the project, which is
	// what the language server lifetime measures; the lsp routes stay off
	// this group so their status poll never counts. A watch renewal counts
	// too: the page it comes from is open in front of somebody.
	if name := c.Param("name"); name != "" {
		s.intel.Touch(name)
	}
	c.Next()
	if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead {
		return
	}
	if c.GetBool(editorPollKey) {
		return
	}
	if c.Writer.Status() >= http.StatusMultipleChoices {
		return
	}
	if root, missing := s.findEditorRoot(c); missing == "" {
		s.quickOpen.Invalidate(root.Path)
		s.workspaceWritten(root, "", "")
	}
}

// handleEditorFilters answers what the palette's two filters can be set to in
// this project: the folders to scope to with the number of files under each,
// and the file name patterns that actually occur, the most common first. Both
// come out of the quick open index the palette already stands on, so this is
// one pass over paths that are in memory and never a walk of its own. The
// browser holds the answer and filters it while somebody types, which is why
// there is one route here and not one request per keystroke.
func (s *Server) handleEditorFilters(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	facts, err := s.quickOpen.Facts(root.Path, s.exclusions())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
		return
	}
	c.JSON(http.StatusOK, facts)
}

// handleEditorSearch greps the project for the ?q= substring, or with ?re=1
// for the regex, and returns the matching lines, feeding the find in files
// palette. ?path= keeps the walk inside one project relative folder, ?file=
// filters the file names and ?case=1 makes the match mind its case; a request
// carrying none of them searches the whole project
// the way it always did, and the paths in the answer stay relative to the
// project root either way. A pattern that does not compile, and a folder that
// is not one, answer a 400 with the message, which the palette shows like any
// other search error.
func (s *Server) handleEditorSearch(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	q := strings.TrimSpace(c.Query("q"))
	if len(q) < 2 {
		c.JSON(http.StatusOK, gin.H{"matches": []filesystem.SearchMatch{}, "truncated": false})
		return
	}
	opt := filesystem.SearchOptions{
		Folder:        c.Query("path"),
		Mask:          filesystem.ParseFileMask(c.Query("file")),
		CaseSensitive: c.Query("case") == "1",
	}
	matches, truncated, err := filesystem.SearchFiles(root.Path, q, c.Query("re") == "1", s.exclusions(), opt)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"matches": matches, "truncated": truncated})
}

// maxSearchDraftField bounds one stored palette field. It is far beyond any
// query somebody types and only refuses a body that cannot be one.
const maxSearchDraftField = 4 << 10

// handleEditorSearchDraft serves the palette's stored inputs, so a search
// survives a jump into a hit, a reload and the walk from a phone to a desktop.
// It is also what a device catching up after the searchdraft event pulls.
// A project that never had one answers empty with no timestamp, which is what
// tells the palette to leave what it holds alone.
func (s *Server) handleEditorSearchDraft(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	draft := s.searchDrafts.Get(root.Key)
	updated := ""
	if !draft.UpdatedAt.IsZero() {
		updated = draft.UpdatedAt.Format(time.RFC3339Nano)
	}
	c.JSON(http.StatusOK, gin.H{
		"query":     draft.Query,
		"replace":   draft.Replace,
		"folder":    draft.Folder,
		"mask":      draft.Mask,
		"regex":     draft.Regex,
		"case":      draft.Case,
		"updatedAt": updated,
	})
}

type editorSearchDraftRequest struct {
	Query   string `json:"query"`
	Replace string `json:"replace"`
	Folder  string `json:"folder"`
	Mask    string `json:"mask"`
	Regex   bool   `json:"regex"`
	Case    bool   `json:"case"`
}

// handleEditorSearchDraftSave stores what the palette holds. The client sends
// it in bundles and once more when the palette closes, never per keystroke.
// A save that moved something is published as the searchdraft event, so the
// palette standing open on another device follows along.
func (s *Server) handleEditorSearchDraftSave(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	var req editorSearchDraftRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The request could not be read."})
		return
	}
	for _, field := range []string{req.Query, req.Replace, req.Folder, req.Mask} {
		if len(field) > maxSearchDraftField {
			c.JSON(http.StatusBadRequest, gin.H{"error": "That is too long to keep."})
			return
		}
	}
	draft, changed := s.searchDrafts.Save(root.Key, searchDraft{
		Query:   req.Query,
		Replace: req.Replace,
		Folder:  req.Folder,
		Mask:    req.Mask,
		Regex:   req.Regex,
		Case:    req.Case,
	})
	if changed {
		s.publishSearchDraft(root)
	}
	response := gin.H{"saved": true}
	if !draft.UpdatedAt.IsZero() {
		response["updatedAt"] = draft.UpdatedAt.Format(time.RFC3339Nano)
	}
	c.JSON(http.StatusOK, response)
}

// handleEditorReplace answers what a replacement would change, and with
// ?apply=1 performs it. It stands on the search's own machinery: the same
// folder through ResolveUnder, the same mask, the same regex option, so a
// replacement can never reach what the search in front of it did not show.
//
// The answer counts every occurrence in the scope, not only the ones the
// preview carries: the button says what pressing it costs, and a list capped at
// MaxSearchMatches must never be mistaken for the size of the job. A file the
// browser holds unsaved stops the whole job before anything is written, which
// is a 409 naming those files.
func (s *Server) handleEditorReplace(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	q := strings.TrimSpace(c.PostForm("q"))
	if len(q) < 2 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Type at least 2 characters to replace."})
		return
	}
	line, _ := strconv.Atoi(c.PostForm("line"))
	req := filesystem.ReplaceRequest{
		Query:       q,
		Replacement: c.PostForm("to"),
		UseRegex:    c.PostForm("re") == "1",
		Options: filesystem.SearchOptions{
			Folder:        c.PostForm("path"),
			Mask:          filesystem.ParseFileMask(c.PostForm("file")),
			CaseSensitive: c.PostForm("case") == "1",
		},
		OnlyPath: c.PostForm("only"),
		OnlyLine: line,
		Dirty:    strings.Split(c.PostForm("dirty"), "\n"),
		Skip:     root.keeps(),
	}
	if c.PostForm("apply") != "1" {
		report, err := filesystem.PreviewReplace(root.Path, req, s.exclusions())
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
			return
		}
		c.JSON(http.StatusOK, report)
		return
	}
	report, err := filesystem.ApplyReplace(root.Path, req, s.exclusions())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
		return
	}
	if len(report.Blocked) > 0 {
		c.JSON(http.StatusConflict, gin.H{
			"error":   "Save or close these files first, nothing was replaced: " + strings.Join(report.Blocked, ", "),
			"blocked": report.Blocked,
		})
		return
	}
	c.JSON(http.StatusOK, report)
}

// handleEditorUpload stores multipart file uploads into the directory at the
// dir form field. The global request body limit caps the upload size.
func (s *Server) handleEditorUpload(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	form, err := c.MultipartForm()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Please choose a file to upload."})
		return
	}
	files := form.File["files"]
	if len(files) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Please choose a file to upload."})
		return
	}
	dir := c.PostForm("dir")
	overwrite := c.PostForm("overwrite") == "1"
	createDirs := c.PostForm("dirs") == "1"
	for _, header := range files {
		if !root.mayWrite(c, placeUploaded(dir, header.Filename)) {
			return
		}
	}
	entries := make([]filesystem.Entry, 0, len(files))
	for _, header := range files {
		src, err := header.Open()
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
			return
		}
		entry, saveErr := filesystem.SaveUpload(root.Path, dir, header.Filename, src, overwrite, createDirs)
		closeErr := src.Close()
		if saveErr != nil {
			editorWriteError(c, saveErr)
			return
		}
		if closeErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, closeErr)})
			return
		}
		entries = append(entries, entry)
	}
	c.JSON(http.StatusOK, gin.H{"entries": entries})
}

// handleEditorPreview renders posted markdown to safe HTML for the editor's
// preview pane.
func (s *Server) handleEditorPreview(c *gin.Context) {
	if _, ok := s.editorRoot(c); !ok {
		return
	}
	var form editorPreviewForm
	if err := c.ShouldBind(&form); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Preview content is required."})
		return
	}
	html, err := renderMarkdownPreview(form.Content)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Markdown could not be rendered."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"html": html})
}

// handleEditorHeadings answers the headings of posted markdown as the
// structure of its file, the one around the cursor's 0-based line and
// UTF-16 character marked.
func (s *Server) handleEditorHeadings(c *gin.Context) {
	if _, ok := s.editorRoot(c); !ok {
		return
	}
	var form editorHeadingsForm
	if err := c.ShouldBind(&form); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body."})
		return
	}
	if len(form.Content) > filesystem.MaxEditableBytes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The document is too large for its headings."})
		return
	}
	c.JSON(http.StatusOK, editorintelligence.MarkdownStructure(form.Content, form.Line, form.Character))
}

// editorWatchRequest is what one client says it has on the screen: the open
// tabs and the unfolded folders, each with the token this client holds for it,
// plus the id of that screen. The id is what makes the union a union: without
// it two browsers on one project would overwrite each other's scope and each
// would only ever be watched for as long as it was the last one to renew. The
// tokens are the server's own answers handed back, a file's version and a
// folder's listing signature, and they are what lets the first round compare
// the disk against the screen instead of against itself.
type editorWatchRequest struct {
	Client string        `json:"client"`
	Files  []watchedPath `json:"files"`
	Dirs   []watchedPath `json:"dirs"`
}

// handleEditorWatch registers one client's scope for a short window, the way
// the git watch registers its interest. That window is what keeps the project's
// file tick running, so a page renews it while it is open and the tick ends
// once the last editor is gone. Watching false means there is nothing to renew,
// because the poll is turned off.
func (s *Server) handleEditorWatch(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	var req editorWatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The watch could not be read."})
		return
	}
	watching := s.watchFiles(root, req.Client, req.Files, req.Dirs, s.editorSettings())
	c.JSON(http.StatusOK, gin.H{"watching": watching, "seconds": int(fileWatchWindow / time.Second)})
}

// entryMoved takes along what goes by the path: a project's line comments, the
// open file of a Files tab.
func (s *Server) entryMoved(root editorRoot, from, to string) {
	if root.isWorkspace() {
		s.workspaceWritten(root, from, to)
		return
	}
	if s.lineComments.Rename(root.Key, from, to) {
		s.publishLineComments(root.Key)
	}
}

// editorProject resolves the project for a JSON editor request, writing a JSON
// error and returning false when it cannot be found.
func (s *Server) editorProject(c *gin.Context) (project.Project, bool) {
	p, err := s.projects.FindByName(c.Param("name"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Project not found."})
		return project.Project{}, false
	}
	return p, true
}
