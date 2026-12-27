package assistant

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/markdown"
)

// Files is the workspace of one assistant or one global trigger as an answer
// written there links into it: a link is read in the workspace of whoever wrote
// the answer, which is where its instructions tell it to write. The zero value
// resolves nothing.
type Files struct{ dir, folder string }

// Files is the workspace of one assistant.
func (s *Workspace) Files(instanceID string) Files {
	if s == nil || !ValidID(instanceID) {
		return Files{}
	}
	return s.assistantFiles(instanceID)
}

// TriggerFiles is the workspace of one global trigger.
func (s *Workspace) TriggerFiles(triggerID string) Files {
	if s == nil || !ValidID(triggerID) {
		return Files{}
	}
	return s.triggerFiles(triggerID)
}

func (s *Workspace) assistantFiles(id string) Files {
	return Files{dir: s.Dir(id), folder: FilesDirName}
}

func (s *Workspace) triggerFiles(id string) Files {
	return Files{dir: s.TriggerDir(id), folder: triggerFilesDirName}
}

// TriggerFolderPattern is the FolderPath of every global trigger, with <id> in
// place of the id.
func (s *Workspace) TriggerFolderPattern() string { return s.triggerFiles("<id>").FolderPath() }

// Folder is the name of the folder for files in the workspace.
func (f Files) Folder() string { return f.folder }

// FolderPath is the path of that folder.
func (f Files) FolderPath() string { return filepath.Join(f.dir, f.folder) }

// InFolder reports whether a relative path in an answer leads into that folder.
func (f Files) InFolder(rel string) bool {
	top, _, below := strings.Cut(strings.TrimPrefix(rel, "./"), "/")
	// TODO(v2.0.0): Global triggers used to write into assistant-files. Old
	// answers and tasks still name it.
	return below && (top == f.folder || top == FilesDirName)
}

// GeneratedFiles are the files the cockpit writes at the top of every
// workspace.
func GeneratedFiles() []string { return slices.Clone(generatedFiles) }

// IsGenerated also covers the temporary file a generated one is written
// through, it holds the same text.
func IsGenerated(rel string) bool {
	top, _, _ := strings.Cut(rel, "/")
	return isGeneratedWorkspaceFile(top)
}

func isGeneratedWorkspaceFile(rel string) bool {
	rel = tempPattern.ReplaceAllString(strings.ToLower(rel), "")
	return slices.ContainsFunc(generatedFiles, func(name string) bool {
		return strings.EqualFold(name, rel)
	})
}

// Resolve turns a path an answer mentions into an absolute path inside the
// workspace. Anything pointing outside is refused, so a rendered answer can
// never link to a file its writer does not own.
func (f Files) Resolve(rel string) (string, error) {
	if f.dir == "" {
		return "", errors.New("Invalid workspace.")
	}
	if strings.TrimSpace(rel) == "" {
		return "", errors.New("A file is required.")
	}
	clean, ok := CleanWorkspaceRel(rel)
	if !ok {
		return "", errors.New("Refusing to access a file outside the workspace.")
	}
	if isGeneratedWorkspaceFile(clean) {
		return "", errors.New("File not found.")
	}
	target := filepath.Join(f.dir, filepath.FromSlash(clean))
	if !filesystem.IsUnder(target, f.dir) {
		return "", errors.New("Refusing to access a file outside the workspace.")
	}
	// The name alone is not the file. A turn writes into this workspace, so it
	// can put a link in there that points anywhere, and a check on the
	// spelling would serve whatever it points at. What counts is where the path
	// really lands.
	real, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", errors.New("File not found.")
	}
	root, err := filepath.EvalSymlinks(f.dir)
	if err != nil {
		root = f.dir
	}
	if !filesystem.IsUnder(real, root) || real == root {
		return "", errors.New("Refusing to access a file outside the workspace.")
	}
	realRel, err := filepath.Rel(root, real)
	if err != nil || isGeneratedWorkspaceFile(filepath.ToSlash(realRel)) {
		return "", errors.New("File not found.")
	}
	info, err := os.Stat(real)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("File not found.")
	}
	return real, nil
}

// Rel is an absolute path inside the workspace as the path its addresses
// carry, and false for a path outside it. It reads no disk.
func (f Files) Rel(absolute string) (string, bool) {
	if f.dir == "" {
		return "", false
	}
	return relInside(f.dir, absolute)
}

func relInside(root, target string) (string, bool) {
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return CleanWorkspaceRel(filepath.ToSlash(rel))
}

func (f Files) absToRel(abs string) (string, bool) {
	raw := strings.TrimSpace(abs)
	if f.dir == "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.Contains(raw, "://") || strings.ContainsAny(raw, "\\\x00") || slices.Contains(strings.Split(raw, "/"), "..") {
		return "", false
	}
	cleaned := filepath.Clean(raw)
	root := filepath.Clean(f.dir)
	if rel, ok := relInside(root, cleaned); ok {
		return rel, true
	}
	if realRoot, err := filepath.EvalSymlinks(root); err == nil && realRoot != root {
		return relInside(realRoot, cleaned)
	}
	return "", false
}

// Link resolves the destination of a link in an answer, a path inside the
// workspace or an absolute one into it. A relative link may be percent encoded.
// An absolute path is never decoded: it may name an attachment whose name holds
// a %.
func (f Files) Link(destination string) (rel, real string, ok bool) {
	if rel, real, ok = f.link(destination); ok {
		return rel, real, true
	}
	if decoded, err := url.PathUnescape(destination); err == nil && decoded != destination && !filepath.IsAbs(strings.TrimSpace(destination)) {
		return f.link(decoded)
	}
	return "", "", false
}

// LinkSpaces rewrites an answer so that Markdown also reads a link to a file
// of the workspace whose path holds spaces.
func (f Files) LinkSpaces(answer string) string {
	return markdown.LinkSpaces(answer, func(destination string) bool {
		_, _, ok := f.Link(destination)
		return ok
	})
}

func (f Files) link(destination string) (rel, real string, ok bool) {
	raw := strings.TrimSpace(destination)
	if raw == "" || strings.Contains(raw, "://") || strings.HasPrefix(raw, "#") || strings.HasPrefix(raw, "//") {
		return "", "", false
	}
	if strings.HasPrefix(raw, "/") {
		return f.Absolute(raw)
	}
	rel, ok = CleanWorkspaceRel(raw)
	if !ok {
		return "", "", false
	}
	real, err := f.Resolve(rel)
	if err != nil {
		return "", "", false
	}
	return rel, real, true
}

// Gone returns the path of a link whose file is missing. It covers the paths
// InFolder takes and user-upload alone, any other path may never have named a
// file. It skips a destination with #, ?, % or :, its path is unclear.
func (f Files) Gone(destination string) (string, bool) {
	raw := strings.TrimSpace(destination)
	if f.dir == "" || strings.ContainsAny(raw, "#?%:") {
		return "", false
	}
	rel, ok := CleanWorkspaceRel(raw)
	if strings.HasPrefix(raw, "/") {
		rel, ok = f.absToRel(raw)
	}
	if !ok || (!f.InFolder(rel) && !strings.HasPrefix(rel, UploadDirName+"/")) {
		return "", false
	}
	_, err := os.Lstat(filepath.Join(f.dir, filepath.FromSlash(rel)))
	return rel, errors.Is(err, os.ErrNotExist)
}

// Absolute resolves an absolute path into the workspace.
func (f Files) Absolute(target string) (rel, real string, ok bool) {
	rel, ok = f.absToRel(target)
	if !ok {
		return "", "", false
	}
	real, err := f.Resolve(rel)
	if err != nil {
		return "", "", false
	}
	return rel, real, true
}
