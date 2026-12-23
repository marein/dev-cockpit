package filesystem

import (
	"cmp"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"
)

type RecentFile struct {
	Path     string
	Size     int64
	Modified time.Time
}

// RecentFiles lists the regular files below root, last written first. A missing
// root holds none.
func RecentFiles(root string, ex Exclusions, keep func(rel string) bool) ([]RecentFile, error) {
	paths, err := listAllFiles(root, ex, runtime.NumCPU())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	files := make([]RecentFile, 0, len(paths))
	for _, rel := range paths {
		if !keep(rel) {
			continue
		}
		info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, RecentFile{Path: rel, Size: info.Size(), Modified: info.ModTime()})
	}
	slices.SortStableFunc(files, func(a, b RecentFile) int {
		return cmp.Or(b.Modified.Compare(a.Modified), cmp.Compare(a.Path, b.Path))
	})
	return files, nil
}
