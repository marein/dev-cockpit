package filesystem

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

type copyDirs struct {
	t        *testing.T
	from, to string
}

func newCopyDirs(t *testing.T) copyDirs {
	return copyDirs{t, t.TempDir(), t.TempDir()}
}

func (d copyDirs) write(root, name, content string, mode fs.FileMode) string {
	d.t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		d.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		d.t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		d.t.Fatal(err)
	}
	return path
}

func (d copyDirs) link(root, points, name string) {
	d.t.Helper()
	if err := os.Symlink(points, filepath.Join(root, name)); err != nil {
		d.t.Fatal(err)
	}
}

func (d copyDirs) copy(ctx context.Context, paths ...string) CopyTally {
	d.t.Helper()
	tally, err := CopyInto(ctx, d.from, d.to, paths)
	if err != nil {
		d.t.Fatal(err)
	}
	return tally
}

func (d copyDirs) want(got CopyTally, copied, total, skipped, failed int) {
	d.t.Helper()
	if got.Copied != copied || got.Total != total || got.Skipped != skipped || got.Failed != failed {
		d.t.Fatalf("the tally is %+v, want %d of %d, %d skipped, %d failed", got, copied, total, skipped, failed)
	}
}

func (d copyDirs) tree(root string) string {
	d.t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil || path == root {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		fmt.Fprintf(&b, "%s %s", info.Mode(), rel)
		switch {
		case info.Mode().IsRegular():
			content, _ := os.ReadFile(path)
			fmt.Fprintf(&b, " %q %s", content, info.ModTime().Truncate(time.Microsecond))
		case info.Mode()&fs.ModeSymlink != 0:
			points, _ := os.Readlink(path)
			b.WriteString(" -> " + points)
		}
		b.WriteByte('\n')
		return nil
	})
	if err != nil {
		d.t.Fatal(err)
	}
	return b.String()
}

func TestCopyIntoKeepsContentModesTimesAndLinks(t *testing.T) {
	d := newCopyDirs(t)
	old := d.write(d.from, "nm/pkg/run.sh", "#!/bin/sh\n", 0o755)
	if err := os.Chtimes(old, time.Unix(1e9, 5e3), time.Unix(1e9, 5e3)); err != nil {
		t.Fatal(err)
	}
	d.write(d.from, "nm/pkg/key", "s", 0o600)
	d.write(d.from, "nm/pkg/ro", "", 0o444)
	d.write(d.from, "nm/shared", "x", 0o666)
	d.write(d.from, "nm/ü -\nn", "x", 0o640)
	d.write(d.from, "nm/locked/in/file", "x", 0o400)
	for _, dir := range []string{"nm/.bin", "nm/empty", "nm/private"} {
		if err := os.Mkdir(filepath.Join(d.from, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	d.link(d.from, "../pkg/run.sh", "nm/.bin/run")
	d.link(d.from, "/etc/passwd", "nm/.bin/out")
	d.link(d.from, "gone", "nm/.bin/dangling")
	d.link(d.from, "pkg", "nm/dir")
	for _, dir := range []string{"nm/locked/in", "nm/locked"} {
		if err := os.Chmod(filepath.Join(d.from, dir), 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = os.Chmod(filepath.Join(d.from, dir), 0o755)
			_ = os.Chmod(filepath.Join(d.to, dir), 0o755)
		})
	}
	before := d.tree(d.from)
	d.want(d.copy(context.Background(), "nm/"), 10, 10, 0, 0)
	if got := d.tree(d.to); got != before {
		t.Fatalf("copied\n%s\nwant\n%s", got, before)
	}
	if after := d.tree(d.from); after != before {
		t.Fatalf("the source changed\n%s\nwas\n%s", after, before)
	}
}

func TestCopyIntoNeverOverwritesAndNeverLeavesTheTarget(t *testing.T) {
	d := newCopyDirs(t)
	outside := t.TempDir()
	for _, name := range []string{"kept", "linked", "out/a", "out/deep/b", "file/c", "in/d", "new"} {
		d.write(d.from, name, "source", 0o644)
	}
	d.write(d.to, "kept", "branch", 0o644)
	d.write(d.to, "file", "branch", 0o644)
	d.write(d.to, "real/x", "branch", 0o644)
	d.link(d.to, filepath.Join(outside, "target"), "linked")
	d.link(d.to, outside, "out")
	d.link(d.to, "real", "in")
	got := d.copy(context.Background(), "kept", "linked", "out/a", "out/deep/", "file/c", "in/d", "new")
	d.want(got, 1, 5, 0, 4)
	if !strings.HasPrefix(got.Failure.Error(), "the target has a file or symlink where a folder belongs: ") {
		t.Fatalf("the failure reads %q", got.Failure)
	}
	if left, _ := os.ReadDir(outside); len(left) != 0 {
		t.Fatalf("written outside the target: %v", left)
	}
	for name, want := range map[string]string{"kept": "branch", "file": "branch", "new": "source"} {
		if content, _ := os.ReadFile(filepath.Join(d.to, name)); string(content) != want {
			t.Fatalf("%s holds %q, want %q", name, content, want)
		}
	}
	if _, err := os.Lstat(filepath.Join(d.to, "real/d")); err == nil {
		t.Fatal("a symlink in place of a folder was followed")
	}
}

func TestCopyIntoNamesWhatBlocksAFolder(t *testing.T) {
	d := newCopyDirs(t)
	d.write(d.from, "config/deep/local.json", "x", 0o644)
	if err := os.MkdirAll(filepath.Join(d.from, "cache/empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	d.write(d.to, "config", "branch", 0o644)
	d.write(d.to, "cache/empty", "branch", 0o644)
	for named, blocks := range map[string]string{"config/deep/local.json": "config", "config/": "config", "cache/": "cache/empty"} {
		got := d.copy(context.Background(), named)
		d.want(got, 0, 1, 0, 1)
		if want := "the target has a file or symlink where a folder belongs: " + blocks; got.Failure.Error() != want {
			t.Fatalf("the failure of %s reads %q, want %q", named, got.Failure, want)
		}
	}
}

func TestCopyIntoSkipsWhatIsNoFileAndGoesOnAfterAFailure(t *testing.T) {
	d := newCopyDirs(t)
	d.write(d.from, "v/a", "x", 0o644)
	d.write(d.from, "v/repo/.git/HEAD", "x", 0o644)
	d.write(d.from, "v/repo/file", "x", 0o644)
	d.write(d.from, "v/tree/.git", "gitdir: /gone", 0o644)
	if err := syscall.Mkfifo(filepath.Join(d.from, "v/fifo"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(d.from, "fifo"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := d.copy(context.Background(), "gone", "fifo", "v/", "vanished/")
	d.want(got, 1, 3, 4, 2)
	if got.Failure.Error() != "no such file or directory: gone" {
		t.Fatalf("the failure reads %q", got.Failure)
	}
	if tree := d.tree(d.to); strings.Contains(tree, "repo") || strings.Contains(tree, "tree") || !strings.Contains(tree, "v/a") {
		t.Fatalf("copied\n%s", tree)
	}
}

func TestCopyIntoReportsWhatItMayNotRead(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	d := newCopyDirs(t)
	d.write(d.from, "v/a", "x", 0o644)
	d.write(d.from, "v/secret", "x", 0)
	d.write(d.from, "v/closed/b", "x", 0o644)
	closed := filepath.Join(d.from, "v/closed")
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o755) })
	got := d.copy(context.Background(), "v/")
	d.want(got, 1, 3, 0, 2)
	if got.Failure.Error() != "permission denied: v/closed" {
		t.Fatalf("the failure reads %q", got.Failure)
	}
}

// The small files are there and no half file is left when the time is up in
// the middle of a big one.
func TestCopyIntoStopsWithoutAHalfFile(t *testing.T) {
	d := newCopyDirs(t)
	d.write(d.from, "a/huge", "", 0o644)
	if err := os.Truncate(filepath.Join(d.from, "a/huge"), 1<<40); err != nil {
		t.Skipf("no sparse file of this size here: %v", err)
	}
	for i := range 50 {
		d.write(d.from, fmt.Sprintf("a/z%02d", i), "x", 0o644)
	}
	d.write(d.from, ".env", "x", 0o600)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for {
			info, err := os.Stat(filepath.Join(d.to, "a/huge"))
			small, _ := filepath.Glob(filepath.Join(d.to, "a/z*"))
			if err == nil && info.Size() > 0 && len(small) == 50 {
				time.Sleep(20 * time.Millisecond)
				cancel()
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	d.want(d.copy(ctx, "a/", ".env"), 51, 52, 0, 0)
	if _, err := os.Lstat(filepath.Join(d.to, "a/huge")); err == nil {
		t.Fatal("a half file is left")
	}
}
