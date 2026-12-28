package web

import (
	"bytes"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/share"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// The routes of the Files tab, for the owner and a guest. None of them writes. An
// edit goes through the editor's routes, a guest reaches three of them under
// share.Write.

type fileScope struct {
	id    string
	name  string
	coder string
	base  string
	guest bool
	link  string
}

func (f fileScope) url(route string) string { return f.base + "/files" + route }

func (s *Server) scopeMedia(f fileScope) chatMedia {
	if f.guest {
		return s.guestMedia(f.id, f.base)
	}
	return s.ownerMedia(f.id)
}

func (s *Server) fileScope(c *gin.Context) (fileScope, bool) {
	if g, ok := guestOf(c); ok {
		return fileScope{id: g.assistant.ID, name: assistantEditorName(g.assistant.Title), coder: g.assistant.CoderID, base: guestAssistantURL(g, g.assistant.ID), guest: true, link: g.share.ID}, true
	}
	id := c.Param("id")
	entry, ok := s.assistantSummary(id)
	if !ok {
		c.String(http.StatusNotFound, noAssistant)
		return fileScope{}, false
	}
	return fileScope{id: id, name: assistantEditorName(entry.Title), coder: entry.CoderID, base: "/assistants/" + id}, true
}

func (s *Server) registerAssistantFiles(handle func(method, path string, handlers ...gin.HandlerFunc), before gin.HandlerFunc) {
	handle(http.MethodGet, "/assistants/:id/files", before, s.handleAssistantFiles)
	handle(http.MethodGet, "/assistants/:id/files/view", before, s.handleAssistantFileView)
	handle(http.MethodGet, "/assistants/:id/files/raw/*path", before, s.handleAssistantFileRaw)
	handle(http.MethodPost, "/assistants/:id/files/watch", before, s.handleAssistantFilesWatch)
}

type listedFile struct {
	Path     string `json:"path"`
	Modified string `json:"modified"`
}

// handleAssistantFiles answers the newest files, and none when ?have= names the
// current state of the workspace.
func (s *Server) handleAssistantFiles(c *gin.Context) {
	scope, ok := s.fileScope(c)
	if !ok {
		return
	}
	files, sum := s.listWorkspace(scope.id, false)
	if c.Query("have") == sum {
		c.JSON(http.StatusOK, gin.H{"sum": sum})
		return
	}
	listed := []listedFile{}
	for _, file := range files[:min(len(files), render.FilesMost)] {
		listed = append(listed, listedFile{Path: file.Path, Modified: machineTime(file.Modified)})
	}
	c.JSON(http.StatusOK, gin.H{"sum": sum, "total": len(files), "files": listed})
}

func fileFacts(scope fileScope, file filesystem.RecentFile) render.AssistantFile {
	folder, uploaded := fileFolder(file.Path)
	stamp := stampOf(file)
	return render.AssistantFile{
		Path:     file.Path,
		Name:     path.Base(file.Path),
		Stamp:    stamp,
		Folder:   folder,
		Uploaded: uploaded,
		Size:     filesystem.HumanSize(file.Size),
		Modified: machineTime(file.Modified),
		Raw:      scope.url("/raw/"+escapeMediaPath(file.Path)) + "?v=" + stamp,
	}
}

// fileFolder leaves assistant-files and user-upload out of the name, the head of
// an open file marks an upload.
func fileFolder(rel string) (folder string, uploaded bool) {
	dir := path.Dir(rel)
	top, rest, _ := strings.Cut(dir, "/")
	switch top {
	case assistant.FilesDirName:
		return rest, false
	case assistant.UploadDirName:
		return rest, true
	case ".":
		return "workspace", false
	}
	return dir, false
}

// handleAssistantFileView answers an open view, which sends its stamp as ?have=,
// with 204 for an unchanged file and with the gone view for a missing one.
func (s *Server) handleAssistantFileView(c *gin.Context) {
	scope, ok := s.fileScope(c)
	if !ok {
		return
	}
	rel, target, info, ok := s.openableFile(scope.id, c.Query("path"))
	have, open := c.GetQuery("have")
	if !ok && open {
		c.HTML(http.StatusOK, "assistant_file_gone.gohtml", nil)
		return
	}
	if !ok {
		c.String(http.StatusNotFound, errNoFile.Error())
		return
	}
	access := accessOf(c)
	if access.Can(share.Write) {
		s.shownFiles.add(scope.id, scope.link, rel)
	}
	file := fileFacts(scope, filesystem.RecentFile{Path: rel, Size: info.Size(), Modified: info.ModTime()})
	if have == file.Stamp {
		c.Status(http.StatusNoContent)
		return
	}
	kind := assistant.MediaKind(rel)
	view := render.AssistantFileView{Page: render.Page{Access: access}, File: file, Shows: kind, Owner: scope.name}
	if access.Can(share.Write) {
		view.WriteURL = scope.base + "/editor"
	}
	if !scope.guest {
		view.EditorURL = scope.base + "/editor?file=" + url.QueryEscape(rel)
	}
	if kind == "image" || kind == "video" {
		view.Width, view.Height = assistantMediaSize(kind, target)
	}
	vector := strings.EqualFold(path.Ext(rel), ".svg")
	if isPDF(rel) {
		view.Shows = "pdf"
	} else if kind == "file" || vector {
		s.showText(&view, target, info.Size(), vector)
	}
	if view.Shows == "markdown" && access.Can(share.Write) && s.assistantCoderInstalled(scope.coder) {
		view.Quote = fileQuoteSource(rel, s.scopeMedia(scope))
	}
	c.HTML(http.StatusOK, "assistant_file_view.gohtml", view)
}

func (s *Server) openableFile(id, name string) (rel, target string, info os.FileInfo, ok bool) {
	rel, ok = assistant.CleanWorkspaceRel(name)
	if !ok {
		return "", "", nil, false
	}
	target, err := s.workspace.Files(id).Resolve(rel)
	if err != nil {
		return "", "", nil, false
	}
	info, err = os.Stat(target)
	return rel, target, info, err == nil
}

// guestListedFile lets a guest rename and delete a single file the tab can open,
// never a folder. It answers 400, a 404 tells the page that the link ended.
func (s *Server) guestListedFile(c *gin.Context) {
	if _, _, _, ok := s.openableFile(c.Param("id"), c.PostForm("path")); !ok {
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": errNoFile.Error()})
	}
}

const newFileNote = "You can only save a file you opened. Send a new file with a message."

// guestLoaded keeps a guest's save to a file the guest opened. A save without a
// version makes a file or replaces one unseen, a new file of a guest comes with
// a message.
func guestLoaded(c *gin.Context, version string) bool {
	if _, guest := guestOf(c); !guest || version != "" {
		return true
	}
	c.JSON(http.StatusBadRequest, gin.H{"error": newFileNote})
	return false
}

const coderFileNote = "You cannot use this name. The file would be hidden, or a coder would read it as settings or instructions."

// guestMayName refuses a guest's rename that would give a coder settings or
// instructions. The owner would see them in no message and in no approval.
func (s *Server) guestMayName(c *gin.Context, root editorRoot, place editorPlace) bool {
	if _, guest := guestOf(c); !guest {
		return true
	}
	rel, err := place(root.Path)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
		return false
	}
	if coder.HiddenPath(rel) || slices.ContainsFunc(s.coders, func(co *coder.Manager) bool { return coder.ReadsFromWorkdir(co.Coder(), rel) }) {
		c.JSON(http.StatusForbidden, gin.H{"error": coderFileNote})
		return false
	}
	return true
}

func isPDF(name string) bool { return strings.EqualFold(path.Ext(name), ".pdf") }

func mayShowText(size int64) (why string, ok bool) {
	if size > render.MaxFileShown {
		return "This file is too large to show here.", false
	}
	return "", true
}

// opensInTab answers whether a file linked in a thread gets a control that opens
// it in the Files tab. A text and a PDF do. It reads only the start of the file,
// because a thread asks it for every file it links. The open view finds a NUL
// that comes later.
func opensInTab(name, target string) bool {
	file, err := os.Open(target)
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return false
	}
	if isPDF(name) {
		return true
	}
	if _, ok := mayShowText(info.Size()); !ok {
		return false
	}
	head := make([]byte, 8<<10)
	n, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false
	}
	return bytes.IndexByte(head[:n], 0) < 0
}

// showText keeps an SVG shown as a picture, its text is for the edit.
func (s *Server) showText(view *render.AssistantFileView, target string, size int64, vector bool) {
	if !vector {
		view.Shows = ""
	}
	why, ok := mayShowText(size)
	if !ok {
		view.Why = why
		return
	}
	text, version, err := filesystem.ReadFileText(filepath.Dir(target), filepath.Base(target))
	if err != nil {
		if !errors.Is(err, filesystem.ErrBinary) {
			view.Why = "This file could not be read."
		}
		return
	}
	view.Text, view.Version = text, version
	view.CanEdit = view.WriteURL != "" && utf8.ValidString(text)
	if vector {
		return
	}
	view.Shows = "text"
	switch strings.ToLower(path.Ext(view.File.Path)) {
	case ".md", ".markdown":
		if html, err := renderMarkdownPreview(text); err == nil {
			view.Shows, view.HTML = "markdown", template.HTML(html)
		}
	case ".html", ".htm":
		view.Shows = "html"
	}
}

// handleAssistantFileRaw sandboxes the file for the owner too: an assistant may
// have written into it what a stranger's page said.
func (s *Server) handleAssistantFileRaw(c *gin.Context) {
	scope, ok := s.fileScope(c)
	if !ok {
		return
	}
	if err := serveWorkspaceFile(c, s.workspace.Files(scope.id), strings.TrimPrefix(c.Param("path"), "/"), true); err != nil {
		c.String(http.StatusNotFound, errNoFile.Error())
	}
}

func (s *Server) handleAssistantFilesWatch(c *gin.Context) {
	scope, ok := s.fileScope(c)
	if !ok {
		return
	}
	watching := s.watchWorkspace(scope.id)
	_, sum := s.listWorkspace(scope.id, false)
	c.JSON(http.StatusOK, gin.H{"watching": watching, "seconds": int(fileWatchWindow / time.Second), "sum": sum})
}
