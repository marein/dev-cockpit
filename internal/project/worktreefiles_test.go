package project

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCopyWorktreeFilesSaysHowFarItCame(t *testing.T) {
	source := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(source, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	named := func(paths []string, err error) func(context.Context, []byte) ([]string, error) {
		return func(context.Context, []byte) ([]string, error) { return paths, err }
	}
	run := func(paths []string, err error) *WorktreeFiles {
		return CopyWorktreeFiles(context.Background(), source, t.TempDir(), named(paths, err))
	}
	if got := CopyWorktreeFiles(context.Background(), source, t.TempDir(), func(context.Context, []byte) ([]string, error) {
		t.Fatal("matched without the file")
		return nil, nil
	}); got != nil {
		t.Fatalf("no file answered %+v", got)
	}
	write(WorktreeIncludeFile, ".env\n")
	write(".env", "KEY=1\n")
	for _, tc := range []struct {
		name  string
		paths []string
		err   error
		want  *WorktreeFiles
	}{
		{"nothing matches", nil, nil, nil},
		{"all", []string{".env"}, nil, &WorktreeFiles{Copied: 1}},
		{"one is gone", []string{".env", "gone"}, nil, &WorktreeFiles{Copied: 1, Err: "1 of 2 files copied, no such file or directory: gone"}},
		{"git fails", nil, errors.New("git ls-files: broken"), &WorktreeFiles{Err: "no files copied, git ls-files: broken"}},
	} {
		if got := run(tc.paths, tc.err); (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
			t.Fatalf("%s answered %+v, want %+v", tc.name, got, tc.want)
		}
	}
	write(WorktreeIncludeFile, strings.Repeat("#", worktreeIncludeMax+1))
	if got := run(nil, nil); got == nil || got.Err != "no files copied, .worktreeinclude is larger than 1 MiB" {
		t.Fatalf("a huge file answered %+v", got)
	}
	if err := errors.Join(os.Remove(filepath.Join(source, WorktreeIncludeFile)), os.Symlink("/dev/zero", filepath.Join(source, WorktreeIncludeFile))); err != nil {
		t.Fatal(err)
	}
	if got := run(nil, nil); got == nil || !strings.HasPrefix(got.Err, "no files copied, ") {
		t.Fatalf("a link out of the project answered %+v", got)
	}
}
