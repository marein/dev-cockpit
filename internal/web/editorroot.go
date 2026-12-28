package web

import (
	"net/http"
	"path"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/recent"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// editorKind says what an editorRoot belongs to. An event names the root in the
// field of this name.
type editorKind string

const (
	projectKind   editorKind = "project"
	assistantKind editorKind = "assistant"
	triggerKind   editorKind = "trigger"
)

// workspaceKey never equals the key of a project, a project name holds no slash.
func (k editorKind) workspaceKey(id string) string { return string(k) + "/" + id }

// editorRoot is the folder an editor works in, a project or the workspace of an
// assistant or a global trigger.
type editorRoot struct {
	Kind editorKind
	// ID is the id of the assistant or the global trigger, or the project's name.
	ID string
	// Key names the root in everything kept per editor.
	Key string
	// Name is the name of the archive that downloads the root.
	Name string
	// Title is the name the page shows for the owner of a workspace.
	Title string
	Path  string
}

func projectRoot(p project.Project) editorRoot {
	return editorRoot{Kind: projectKind, ID: p.Name, Key: p.Name, Name: p.Name, Path: p.Path}
}

// rootOfKey reads the kind and the id back from a Key. It does not check that the
// root still exists.
func rootOfKey(key string) editorRoot {
	if kind, id, ok := strings.Cut(key, "/"); ok {
		return editorRoot{Kind: editorKind(kind), ID: id, Key: key}
	}
	return editorRoot{Kind: projectKind, ID: key, Key: key}
}

// isWorkspace is false for a project. In a workspace the cockpit writes files of
// its own.
func (r editorRoot) isWorkspace() bool { return r.Kind != projectKind }

// findEditorRoot takes the owner of a workspace from :id and a project from
// :name, so an id never opens a project and a name never opens a workspace.
func (s *Server) findEditorRoot(c *gin.Context) (editorRoot, string) {
	if c.Param("id") != "" {
		root, missing := s.findWorkspace(c)
		if missing != "" {
			return editorRoot{}, missing
		}
		var err error
		if root.Path, err = s.editorRootPath(root); err != nil {
			if root.Kind == triggerKind {
				return editorRoot{}, noGlobalTrigger
			}
			return editorRoot{}, noAssistant
		}
		return root, ""
	}
	p, err := s.projects.FindByName(c.Param("name"))
	if err != nil {
		return editorRoot{}, "Project not found."
	}
	return projectRoot(p), ""
}

func (s *Server) editorRootPath(root editorRoot) (string, error) {
	switch root.Kind {
	case assistantKind:
		return s.workspace.Root(root.ID)
	case triggerKind:
		return s.workspace.TriggerRoot(root.ID)
	}
	p, err := s.projects.FindByName(root.ID)
	return p.Path, err
}

// findWorkspace leaves Path empty, so it makes no directory. The route alone
// says whether :id is an assistant or a global trigger.
func (s *Server) findWorkspace(c *gin.Context) (editorRoot, string) {
	root := editorRoot{Kind: assistantKind, ID: c.Param("id"), Name: "workspace"}
	if strings.HasPrefix(c.FullPath(), GlobalTriggersPath+"/") {
		trigger, ok := s.assistants.Events().Global(root.ID)
		if !ok {
			return editorRoot{}, noGlobalTrigger
		}
		root.Kind, root.Title = triggerKind, s.assistantTriggerSummary(trigger)
	} else {
		entry, ok := s.assistantSummary(root.ID)
		if !ok {
			return editorRoot{}, noAssistant
		}
		root.Title = assistantEditorName(entry.Title)
	}
	root.Key = root.Kind.workspaceKey(root.ID)
	return root, ""
}

func (s *Server) editorRoot(c *gin.Context) (editorRoot, bool) {
	root, missing := s.findEditorRoot(c)
	if missing != "" {
		c.JSON(http.StatusNotFound, gin.H{"error": missing})
		return editorRoot{}, false
	}
	return root, true
}

// event names the root in the field of its kind, so a listener for projects
// never takes a workspace for a project.
func (r editorRoot) event(kind string, more map[string]any) eventbus.Event {
	data := map[string]any{string(r.Kind): r.ID}
	for key, value := range more {
		data[key] = value
	}
	return eventbus.Event{Type: kind, Data: data}
}

// editorPlace resolves an entry a write changes or makes, by the rules the
// filesystem package applies to the write.
type editorPlace func(root string) (string, error)

func placeAt(rel string) editorPlace {
	return func(root string) (string, error) { return filesystem.RealRel(root, rel) }
}

func placeUploaded(dir, filename string) editorPlace {
	return func(root string) (string, error) {
		name, err := filesystem.CleanBaseName(filename)
		if err != nil {
			return "", err
		}
		return filesystem.RealRelIn(root, dir, name)
	}
}

func placeMoved(rel, dir string) editorPlace {
	return func(root string) (string, error) {
		source, err := filesystem.ResolveUnder(root, rel)
		if err != nil {
			return "", err
		}
		return filesystem.RealRelIn(root, dir, filepath.Base(source))
	}
}

func placeRenamed(rel, name string) editorPlace {
	return func(root string) (string, error) {
		at, err := filesystem.RealRel(root, rel)
		if err != nil {
			return "", err
		}
		return path.Join(path.Dir(at), strings.TrimSpace(name)), nil
	}
}

// placeCopied is empty for a copy into its own folder, it takes a free name
// there and replaces nothing.
func placeCopied(rel, dir string) editorPlace {
	return func(root string) (string, error) {
		source, err := filesystem.ResolveUnder(root, rel)
		if err != nil {
			return "", err
		}
		into, err := filesystem.ResolveUnder(root, dir)
		if err != nil || into == filepath.Dir(source) {
			return "", err
		}
		return filesystem.RealRelIn(root, dir, filepath.Base(source))
	}
}

func placeExtracted(rel string) editorPlace {
	return func(root string) (string, error) {
		at, err := filesystem.RealRel(root, rel)
		if err != nil {
			return "", err
		}
		stem, _ := filesystem.ArchiveExt(at)
		return stem, nil
	}
}

// mayWrite refuses a write to a generated file and answers the request then.
// Every write route has to call it with each entry it changes or makes.
func (r editorRoot) mayWrite(c *gin.Context, places ...editorPlace) bool {
	if !r.isWorkspace() {
		return true
	}
	for _, place := range places {
		at, err := place(r.Path)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
			return false
		}
		if assistant.IsGenerated(at) {
			c.JSON(http.StatusForbidden, gin.H{"error": generatedFileNote})
			return false
		}
	}
	return true
}

const generatedFileNote = "The cockpit writes CLAUDE.md, AGENTS.md and cockpit itself, so they cannot be changed here."

// keeps tells a replacement which files to leave out, nil for a project.
func (r editorRoot) keeps() func(rel string) bool {
	if !r.isWorkspace() {
		return nil
	}
	return func(rel string) bool {
		at, err := filesystem.RealRel(r.Path, rel)
		return err != nil || assistant.IsGenerated(at)
	}
}

// holdsFiles ignores the generated files.
func (r editorRoot) holdsFiles(entries []filesystem.Entry) bool {
	for _, entry := range entries {
		if entry.IsDir && filesystem.HoldsFile(filepath.Join(r.Path, entry.Name)) {
			return true
		}
		if !entry.IsDir && !assistant.IsGenerated(entry.RelPath) {
			return true
		}
	}
	return false
}

const noAssistant = "There is no such assistant."

func (s *Server) assistantSummary(id string) (assistant.Summary, bool) {
	for _, entry := range s.assistants.List() {
		if entry.ID == id {
			return entry, true
		}
	}
	return assistant.Summary{}, false
}

// refuseLocalEditor refuses the local socket. An assistant and a global trigger
// work in their workspace with their own tools, so no local process needs these
// routes.
func (s *Server) refuseLocalEditor(c *gin.Context) {
	if s.localCall(c) {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "Read and write the files in the workspace directly."})
	}
}

func (s *Server) handleAssistantEditor(c *gin.Context) {
	s.workspaceEditor(c, "assistants", "Assistant not found", s.assistantRecent, render.EditorWorkspace{
		Noun:     "assistant",
		ListName: "Assistants",
		ListURL:  "/assistants",
		FilesDir: s.workspace.Files(c.Param("id")).Folder(),
		Bare:     "Files the assistant writes and files you send it show here.",
	})
}

// handleTriggerEditor makes the workspace of an older trigger that has none. If
// that fails, workspaceEditor answers 404.
func (s *Server) handleTriggerEditor(c *gin.Context) {
	_ = s.assistants.Events().EnsureWorkdir(c.Param("id"))
	s.workspaceEditor(c, "triggers", "Global trigger not found", s.triggerRecent, render.EditorWorkspace{
		Noun:     "global trigger",
		ListName: "Global triggers",
		ListURL:  GlobalTriggersPath,
		FilesDir: s.workspace.TriggerFiles(c.Param("id")).Folder(),
		Bare:     "Files the global trigger writes and files you upload show here.",
	})
}

// workspaceEditor counts as a visit to the owner of the workspace, never to a
// project.
func (s *Server) workspaceEditor(c *gin.Context, area, notFound string, visits *recent.Store, view render.EditorWorkspace) {
	root, missing := s.findEditorRoot(c)
	if missing != "" {
		s.renderError(c, http.StatusNotFound, notFound, missing)
		return
	}
	visits.Touch(root.ID)
	view.Key, view.Name, view.Path = root.Key, root.Title, root.Path
	view.URL = view.ListURL + "/" + root.ID
	view.Generated, view.Note = strings.Join(assistant.GeneratedFiles(), " "), generatedFileNote
	data := s.editorData(c, "Files - "+root.Title, area)
	data.Workspace = &view
	c.HTML(http.StatusOK, "project_editor.gohtml", data)
}

func assistantEditorName(title string) string {
	if name := strings.TrimSpace(title); name != "" {
		return name
	}
	return "New assistant"
}

// handleWorkspaceEditorName is how an open editor learns of a new name and of a
// delete.
func (s *Server) handleWorkspaceEditorName(c *gin.Context) {
	root, missing := s.findWorkspace(c)
	if missing != "" {
		c.JSON(http.StatusNotFound, gin.H{"error": missing})
		return
	}
	c.JSON(http.StatusOK, gin.H{"name": root.Title})
}

func (s *Server) forgetAssistantEditor(id string) {
	s.searchDrafts.Delete(assistantKind.workspaceKey(id))
	s.trust.Forget(assistantKind.workspaceKey(id))
	s.workspaceFiles.forget(id)
	s.shownFiles.forget(id)
}
