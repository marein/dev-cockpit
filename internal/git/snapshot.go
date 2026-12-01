package git

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// snapshotTimeout bounds one snapshot. The add hashes every file the index
// has not seen in this state yet, untracked ones included, which on a large
// working copy is more than a status poll's budget.
const snapshotTimeout = 30 * time.Second

var treePattern = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// Snapshot writes the working copy of the directory, untracked files that
// git does not ignore included, as a tree object and answers its id, false
// for a directory without a repository. It works on a copy of the index in a
// folder of its own, so the repository's index, HEAD and refs stay as they
// are: what it leaves behind are objects nothing references, which git's own
// gc collects in time.
func (r *Repo) Snapshot(ctx context.Context) (string, bool, error) {
	info, ok, err := r.resolveErr(ctx)
	if !ok {
		return "", false, err
	}
	tmp, err := os.MkdirTemp("", "dc-snapshot-")
	if err != nil {
		return "", true, err
	}
	defer os.RemoveAll(tmp)
	index := filepath.Join(tmp, "index")
	if err := copyIndex(filepath.Join(info.gitDir, "index"), index); err != nil {
		return "", true, err
	}
	w := *r
	w.timeout = snapshotTimeout
	w.env = append(slices.Clone(r.env), "GIT_INDEX_FILE="+index)
	if _, err := w.run(ctx, []string{"add", "--all"}, []string{"."}); err != nil {
		return "", true, err
	}
	out, err := w.run(ctx, []string{"write-tree"}, nil)
	if err != nil {
		return "", true, err
	}
	tree := strings.TrimSpace(string(out))
	if !treePattern.MatchString(tree) {
		return "", true, errors.New("git write-tree answered no tree")
	}
	return tree, true, nil
}

// copyIndex starts the snapshot's index from the repository's, so the add
// only hashes what changed since git last looked. A repository without one
// starts from nothing.
func copyIndex(from, to string) error {
	src, err := os.Open(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	return dst.Close()
}

// TreeChange is one path two snapshots differ in, with the hunks of its
// unified diff. Patch is empty for a binary file, for a change without
// lines (a pure rename, a mode) and for the file git's output cap cut.
type TreeChange struct {
	RevisionChange
	Patch string
}

// TreeDiff is what differs between two snapshots, relative to the directory
// asked like Compare. Truncated says git's output cap cut the list.
type TreeDiff struct {
	Files     []TreeChange
	Truncated bool
}

// DiffTrees compares two snapshots. The statuses and the numbers come from
// the calls Compare makes, the hunks from one patch over the same pair and
// options, which lists the files in the same order: the n-th file header is
// the n-th file. A patch that disagrees on the count carries no hunks.
func (r *Repo) DiffTrees(ctx context.Context, from, to string) (TreeDiff, error) {
	if !treePattern.MatchString(from) || !treePattern.MatchString(to) {
		return TreeDiff{}, ErrRevision
	}
	w := *r
	w.timeout = compareTimeout
	files, truncated, err := w.diffFiles(ctx, from, to)
	if err != nil {
		return TreeDiff{}, err
	}
	patch, err := w.run(ctx, []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "-M", "--relative", from, to}, nil)
	if err != nil {
		return TreeDiff{}, err
	}
	chunks := splitPatch(patch)
	cut := len(patch) >= MaxOutput
	if cut && len(chunks) > 0 {
		chunks = chunks[:len(chunks)-1]
	}
	if len(chunks) > len(files) || (!cut && len(chunks) != len(files)) {
		chunks = nil
	}
	out := TreeDiff{Files: make([]TreeChange, 0, len(files)), Truncated: truncated}
	for i, f := range files {
		change := TreeChange{RevisionChange: f}
		if i < len(chunks) && !f.Binary {
			change.Patch = hunks(chunks[i])
		}
		out.Files = append(out.Files, change)
	}
	return out, nil
}

var fileHeader = []byte("diff --git ")

// splitPatch cuts a patch into its files. A header starts a line; a line of
// a file's content never does, it starts with its mark.
func splitPatch(patch []byte) [][]byte {
	var chunks [][]byte
	start := -1
	for at := 0; at < len(patch); {
		end := bytes.IndexByte(patch[at:], '\n')
		next := len(patch)
		if end >= 0 {
			next = at + end + 1
		}
		if bytes.HasPrefix(patch[at:], fileHeader) {
			if start >= 0 {
				chunks = append(chunks, patch[start:at])
			}
			start = at
		}
		at = next
	}
	if start >= 0 {
		chunks = append(chunks, patch[start:])
	}
	return chunks
}

// hunks is a file's part of a patch from its first hunk on, without the
// header lines that name the paths and the blobs.
func hunks(chunk []byte) string {
	if bytes.HasPrefix(chunk, []byte("@@")) {
		return string(chunk)
	}
	at := bytes.Index(chunk, []byte("\n@@"))
	if at < 0 {
		return ""
	}
	return string(chunk[at+1:])
}
