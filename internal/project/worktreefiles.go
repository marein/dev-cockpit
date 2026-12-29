package project

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"syscall"
	"time"

	"github.com/marein/dev-cockpit/internal/filesystem"
)

const (
	// WorktreeFilesTimeout bounds finding and copying the files of a new
	// worktree. The create request waits for it.
	WorktreeFilesTimeout = 15 * time.Second

	// WorktreeIncludeFile names the ignored files a new worktree gets, in
	// .gitignore syntax.
	WorktreeIncludeFile = ".worktreeinclude"

	// WorktreeIncludeSettingKey switches the copying off, on when never set.
	WorktreeIncludeSettingKey = "worktree-include"
)

const worktreeIncludeMax = 1 << 20

// WorktreeFiles is the outcome of copying: how many files were copied, how many
// nested repositories and special files were left out, and why not every file
// was copied, empty when all were.
type WorktreeFiles struct {
	Copied  int
	Skipped int
	Err     string
}

// CopyWorktreeFiles copies the files the project's .worktreeinclude names into
// its new worktree. ignored answers which ignored paths the patterns match. It
// answers nil when there is nothing to copy. The caller ends ctx only when the
// cockpit stops.
func CopyWorktreeFiles(ctx context.Context, source, worktree string, ignored func(ctx context.Context, patterns []byte) ([]string, error)) *WorktreeFiles {
	patterns, err := readWorktreeInclude(source)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return &WorktreeFiles{Err: "no files copied, " + err.Error()}
	}
	ctx, cancel := context.WithTimeout(ctx, WorktreeFilesTimeout)
	defer cancel()
	paths, err := ignored(ctx, patterns)
	if ctx.Err() != nil {
		return &WorktreeFiles{Err: "no files copied, " + stopReason(ctx)}
	}
	if err != nil {
		return &WorktreeFiles{Err: "no files copied, " + err.Error()}
	}
	if len(paths) == 0 {
		return nil
	}
	tally, err := filesystem.CopyInto(ctx, source, worktree, paths)
	if err != nil {
		return &WorktreeFiles{Err: "no files copied, " + err.Error()}
	}
	files := &WorktreeFiles{Copied: tally.Copied, Skipped: tally.Skipped}
	switch {
	case ctx.Err() != nil && tally.Total == 0:
		files.Err = fmt.Sprintf("%s, files copied: %d", stopReason(ctx), tally.Copied)
	case ctx.Err() != nil && tally.Copied < tally.Total:
		files.Err = fmt.Sprintf("%s, %d of %d files copied", stopReason(ctx), tally.Copied, tally.Total)
	case tally.Failed > 0:
		files.Err = fmt.Sprintf("%d of %d files copied, %s", tally.Copied, tally.Total, tally.Failure)
	case tally.Copied == 0 && tally.Skipped == 0:
		return nil
	}
	return files
}

func stopReason(ctx context.Context) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Sprintf("stopped after %s", WorktreeFilesTimeout)
	}
	return "the cockpit stopped"
}

// readWorktreeInclude reads the file of the working copy, whether it is
// committed or not. A symlink out of the project is not followed.
func readWorktreeInclude(source string) ([]byte, error) {
	root, err := os.OpenRoot(source)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file, err := root.OpenFile(WorktreeIncludeFile, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New(WorktreeIncludeFile + " is not a regular file")
	}
	patterns, err := io.ReadAll(io.LimitReader(file, worktreeIncludeMax+1))
	if err != nil {
		return nil, err
	}
	if len(patterns) > worktreeIncludeMax {
		return nil, errors.New(WorktreeIncludeFile + " is larger than 1 MiB")
	}
	return patterns, nil
}
