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
	"github.com/marein/dev-cockpit/internal/web/render"
)

// editorRoot is the folder an editor works in, a project or the workspace of an
// assistant.
type editorRoot struct {
	// Key names the root in everything kept per editor. An assistant's key holds
	// a slash, a project name cannot.
	Key string
	// Name is the name of the archive that downloads the root.
	Name string
	Path string
	// Assistant is the assistant's id, empty for a project.
	Assistant string
}

const assistantRootPrefix = "assistant/"

func projectRoot(p project.Project) editorRoot {
	return editorRoot{Key: p.Name, Name: p.Name, Path: p.Path}
}

// findEditorRoot takes an assistant from :id and a project from :name, so an
// assistant's id never opens a project and the other way round.
func (s *Server) findEditorRoot(c *gin.Context) (editorRoot, string) {
	if id := c.Param("id"); id != "" {
		if _, ok := s.assistantSummary(id); !ok {
			return editorRoot{}, noAssistant
		}
		dir, err := s.workspace.Root(id)
		if err != nil {
			return editorRoot{}, noAssistant
		}
		return editorRoot{Key: assistantRootPrefix + id, Name: "workspace", Path: dir, Assistant: id}, ""
	}
	p, err := s.projects.FindByName(c.Param("name"))
	if err != nil {
		return editorRoot{}, "Project not found."
	}
	return projectRoot(p), ""
}

func (s *Server) editorRoot(c *gin.Context) (editorRoot, bool) {
	root, missing := s.findEditorRoot(c)
	if missing != "" {
		c.JSON(http.StatusNotFound, gin.H{"error": missing})
		return editorRoot{}, false
	}
	return root, true
}

// event names an assistant in its own field, so a listener for projects never
// takes it for one.
func (r editorRoot) event(kind string, more map[string]any) eventbus.Event {
	data := map[string]any{"project": r.Key}
	if r.Assistant != "" {
		data = map[string]any{"assistant": r.Assistant}
	}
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
	if r.Assistant == "" {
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
	if r.Assistant == "" {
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

// refuseLocalEditor refuses the local socket. An assistant works in its
// workspace with its own tools, so no local process needs these routes.
func (s *Server) refuseLocalEditor(c *gin.Context) {
	if s.localCall(c) {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "Read and write the files in the workspace directly."})
	}
}

// handleAssistantEditor counts as a visit to the assistant, never to a project.
func (s *Server) handleAssistantEditor(c *gin.Context) {
	entry, ok := s.assistantSummary(c.Param("id"))
	root, missing := s.findEditorRoot(c)
	if !ok || missing != "" {
		s.renderError(c, http.StatusNotFound, "Assistant not found", noAssistant)
		return
	}
	s.assistantRecent.Touch(entry.ID)
	name := assistantEditorName(entry)
	data := s.editorData(c, "Files - "+name, "assistants")
	data.Assistant = &render.EditorAssistant{
		ID:        entry.ID,
		Name:      name,
		URL:       "/assistants/" + entry.ID,
		Path:      root.Path,
		FilesDir:  assistant.FilesDirName,
		Generated: strings.Join(assistant.GeneratedFiles(), " "),
		Note:      generatedFileNote,
	}
	c.HTML(http.StatusOK, "project_editor.gohtml", data)
}

func assistantEditorName(entry assistant.Summary) string {
	if name := strings.TrimSpace(entry.Title); name != "" {
		return name
	}
	return "New assistant"
}

// handleAssistantEditorName is how an open editor learns of a new name and of a
// delete.
func (s *Server) handleAssistantEditorName(c *gin.Context) {
	entry, ok := s.assistantSummary(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": noAssistant})
		return
	}
	c.JSON(http.StatusOK, gin.H{"name": assistantEditorName(entry)})
}

func (s *Server) forgetAssistantEditor(id string) {
	s.searchDrafts.Delete(assistantRootPrefix + id)
	s.workspaceFiles.forget(id)
	s.shownFiles.forget(id)
}
