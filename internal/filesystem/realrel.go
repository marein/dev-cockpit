package filesystem

import (
	"os"
	"path/filepath"
)

// RealRel follows the links of the folders above rel, not rel itself: a rename,
// a delete or a write replaces the entry, never what it links to.
func RealRel(root, rel string) (string, error) {
	target, err := ResolveUnder(root, rel)
	if err != nil {
		return "", err
	}
	return realRel(root, target), nil
}

func RealRelIn(root, dirRel, name string) (string, error) {
	dir, err := ResolveUnder(root, dirRel)
	if err != nil {
		return "", err
	}
	return realRel(root, filepath.Join(dir, name)), nil
}

func realRel(root, target string) string {
	if target == filepath.Clean(root) {
		return ""
	}
	dir, rest := filepath.Dir(target), filepath.Base(target)
	for {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return relTo(root, filepath.Join(real, rest))
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return relTo(root, target)
		}
		dir, rest = parent, filepath.Join(filepath.Base(dir), rest)
	}
}

// mkdirUnder never makes root itself, so a deleted root stays deleted.
func mkdirUnder(root, dir string) error {
	if dir == filepath.Clean(root) {
		return nil
	}
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return nil
	}
	if parent := filepath.Dir(dir); parent != dir && IsUnder(parent, root) {
		if err := mkdirUnder(root, parent); err != nil {
			return err
		}
	}
	err := os.Mkdir(dir, 0o755)
	if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
		return nil
	}
	return err
}

func HoldsFile(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}
