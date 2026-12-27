package assistant

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/plaintext"
)

// stagedFiles are the copies --file asked for before they stand in the folder of
// their trigger. The zero value holds none.
type stagedFiles struct {
	dir   string
	names []string
}

// stageFiles copies the files of a spec beside the workspaces of the triggers.
// It runs before the reactor's lock, a large file must not hold up a fire. A
// directory a crash leaves there goes with SweepTriggerOrphans.
func (s *Store) stageFiles(spec TriggerSpec) (staged stagedFiles, err error) {
	if len(spec.Files) == 0 {
		return staged, nil
	}
	if err := os.MkdirAll(s.triggersDir(), 0o700); err != nil {
		return staged, err
	}
	if staged.dir, err = os.MkdirTemp(s.triggersDir(), "files-"); err != nil {
		return staged, err
	}
	for _, path := range spec.Files {
		if err := staged.add(path); err != nil {
			staged.drop()
			return stagedFiles{}, err
		}
	}
	return staged, nil
}

func (f *stagedFiles) add(path string) error {
	shown := truncateRunes(plaintext.Visible(path), 500)
	if !filepath.IsAbs(path) {
		return fmt.Errorf("The file %s needs an absolute path.", shown)
	}
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("The file %s does not exist.", shown)
	case err != nil:
		return fmt.Errorf("The file %s cannot be read.", shown)
	case info.IsDir():
		return fmt.Errorf("%s is a folder, --file takes a file.", shown)
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s is not a regular file.", shown)
	}
	name := filepath.Base(path)
	target := filepath.Join(f.dir, name)
	if _, err := os.Lstat(target); err == nil {
		return fmt.Errorf("Two files are called %s. Each needs a name of its own.", plaintext.Visible(name))
	}
	if err := filesystem.CopyFile(path, target, info.Mode().Perm()); err != nil {
		return fmt.Errorf("The file %s could not be copied: %w.", shown, err)
	}
	f.names = append(f.names, name)
	return nil
}

func (f stagedFiles) drop() {
	if f.dir != "" {
		_ = os.RemoveAll(f.dir)
	}
}

// placeFiles moves the staged files into the folder of a global trigger, which
// it makes if it is missing. Each move is one rename, so a run reads the old
// file or the new one. Under the reactor's lock.
func (r *Reactor) placeFiles(id string, staged stagedFiles) error {
	if _, err := r.service.workdirs.TriggerWorkdir(id); err != nil {
		return err
	}
	folder := r.service.workdirs.TriggerFiles(id).FolderPath()
	for _, name := range staged.names {
		if info, err := os.Lstat(filepath.Join(folder, name)); err == nil && info.IsDir() {
			return fmt.Errorf("%s of the trigger is a folder, a file cannot replace it.", CopiedFiles([]string{name}))
		}
	}
	for _, name := range staged.names {
		if err := os.Rename(filepath.Join(staged.dir, name), filepath.Join(folder, name)); err != nil {
			return fmt.Errorf("The file %s could not be copied: %w.", plaintext.Visible(name), err)
		}
	}
	return nil
}

// CopiedFiles names the copies of these files the way a task names them.
func CopiedFiles(paths []string) string {
	names := make([]string, 0, len(paths))
	for _, path := range paths {
		names = append(names, plaintext.Visible(triggerFilesDirName+"/"+filepath.Base(path)))
	}
	return strings.Join(names, ", ")
}
