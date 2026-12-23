package filesystem

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRecentFilesStandByAge(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	for i, rel := range []string{"new.txt", "sub/older.txt", ".git/objects/x", "skip.me", "a/oldest.txt"} {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(rel), 0o644); err != nil {
			t.Fatal(err)
		}
		at := now.Add(-time.Duration(i) * time.Hour)
		if err := os.Chtimes(full, at, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("/etc/hostname", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	files, err := RecentFiles(root, DefaultExclusionSet(), func(rel string) bool { return !strings.HasPrefix(rel, "skip") })
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, file := range files {
		got = append(got, file.Path)
	}
	if want := []string{"new.txt", "sub/older.txt", "a/oldest.txt"}; !slices.Equal(got, want) {
		t.Fatalf("files %v, want %v", got, want)
	}
	if files, err := RecentFiles(filepath.Join(root, "nowhere"), DefaultExclusionSet(), func(string) bool { return true }); err != nil || len(files) != 0 {
		t.Fatalf("a missing root answers %v, %v", files, err)
	}
}
