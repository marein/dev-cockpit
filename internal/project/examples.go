package project

import (
	"bytes"
	"embed"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
)

// PartyPage is the example. It names its directory in examples, whose files
// its project starts with, and the project. The page has a directory of its own
// in there, else its server would hand out the compose file and .git too.
const PartyPage = "party-page"

//go:embed examples
var exampleFiles embed.FS

// ErrExampleTaken says that something else has the name of the example.
var ErrExampleTaken = errors.New("The name " + PartyPage + " is already taken.")

// HasExample reports whether the example's project exists. A project is the
// example's when its compose file is unchanged or began says yes to its
// directory. Anything else of its name answers ErrExampleTaken.
func (r *Repository) HasExample(began func(dir string) bool) (bool, error) {
	compose, err := exampleFiles.ReadFile(path.Join("examples", PartyPage, "compose.yaml"))
	if err != nil {
		return false, err
	}
	root, err := r.EnsureRoot()
	if err != nil {
		return false, err
	}
	dir := filepath.Join(root, PartyPage)
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if info.IsDir() {
		have, err := os.ReadFile(filepath.Join(dir, "compose.yaml"))
		if err == nil && bytes.Equal(have, compose) || began(dir) {
			return true, nil
		}
	}
	return false, ErrExampleTaken
}

// ExampleProject answers the example's project and makes it when there is
// none, made says which. finish completes a new one before it takes its name.
func (r *Repository) ExampleProject(began func(dir string) bool, finish func(dir string) error) (p Project, made bool, err error) {
	there, err := r.HasExample(began)
	if err == nil && !there {
		var files fs.FS
		if files, err = fs.Sub(exampleFiles, path.Join("examples", PartyPage)); err == nil {
			err = placeDirectory(r.Root, PartyPage, files, finish)
		}
		made = err == nil
		if errors.Is(err, ErrExists) {
			// Somebody else took the name in the meantime.
			_, err = r.HasExample(began)
		}
	}
	if err != nil {
		return Project{}, false, err
	}
	p, err = r.FindByName(PartyPage)
	return p, made, err
}

// placeDirectory makes root/name with files in it. It fills and finishes them
// in a hidden directory under root and renames that in one step, so a failure
// leaves nothing under the name. os.Rename replaces no directory, not even an
// empty one made in the meantime.
func placeDirectory(root, name string, files fs.FS, finish func(dir string) error) error {
	staging, err := os.MkdirTemp(root, ".new-project-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	filled := filepath.Join(staging, name)
	if err := os.CopyFS(filled, files); err != nil {
		return err
	}
	if err := finish(filled); err != nil {
		return err
	}
	if err := os.Rename(filled, filepath.Join(root, name)); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return ErrExists
		}
		return err
	}
	return nil
}
