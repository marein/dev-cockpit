package filesystem

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// CopyEntry copies the file or directory at root/rel into the directory
// root/dirRel. Copying into its own folder duplicates the entry under a free
// "name copy" name; anywhere else a taken name is ErrExists unless overwrite
// replaces what stands there, a folder with everything below it included. The
// replacement is built beside the old one and swapped in whole, so the answer
// to "replace it" is the same for a folder as for a file.
func CopyEntry(root, rel, dirRel string, overwrite bool) (Entry, error) {
	source, err := ResolveUnder(root, rel)
	if err != nil {
		return Entry{}, err
	}
	if filepath.Clean(source) == filepath.Clean(root) {
		return Entry{}, errors.New("Refusing to copy the project root.")
	}
	info, err := os.Lstat(source)
	if err != nil {
		return Entry{}, errors.New("File or folder not found.")
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return Entry{}, errors.New("Only files and folders can be copied.")
	}
	dir, err := ResolveUnder(root, dirRel)
	if err != nil {
		return Entry{}, err
	}
	if dirInfo, err := os.Stat(dir); err != nil || !dirInfo.IsDir() {
		return Entry{}, errors.New("Target folder not found.")
	}
	// A directory cannot be copied into itself, the walk would never end.
	if info.IsDir() && IsUnder(dir, source) {
		return Entry{}, errors.New("Cannot copy a folder into itself.")
	}
	dest := filepath.Join(dir, filepath.Base(source))
	replacing := false
	if dest == source {
		if dest, err = freeCopyName(source); err != nil {
			return Entry{}, err
		}
	} else if _, err := os.Lstat(dest); err == nil {
		if !overwrite {
			return Entry{}, ErrExists
		}
		if err := canReplace(source, dest); err != nil {
			return Entry{}, err
		}
		replacing = true
	}
	switch {
	case replacing:
		err = replaceWithCopy(source, dest, info)
	case info.IsDir():
		err = copyTree(source, dest)
	default:
		err = copyFile(source, dest, info.Mode().Perm())
	}
	if err != nil {
		return Entry{}, err
	}
	copied, err := os.Stat(dest)
	if err != nil {
		return Entry{}, err
	}
	return entryFromInfo(copied, relTo(root, dest)), nil
}

// canReplace answers whether what stands at dest may be replaced by source. A
// replacement takes the old one out of the way whole, so the one thing it must
// never do is take the source with it: that is a folder holding the very thing
// that is about to overwrite it.
func canReplace(source, dest string) error {
	if IsUnder(source, dest) {
		return errors.New("Cannot replace a folder with something inside it.")
	}
	return nil
}

// replaceWithCopy puts a copy of source where dest stands, whatever stands
// there and however much of it. The copy is built beside dest first and only
// swapped in once it is whole, so a copy that fails halfway leaves the old one
// exactly as it was, and the source is never touched at all.
func replaceWithCopy(source, dest string, info os.FileInfo) error {
	staged, err := stagingName(dest)
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(staged) }()
	if info.IsDir() {
		err = copyTree(source, staged)
	} else {
		err = copyFile(source, staged, info.Mode().Perm())
	}
	if err != nil {
		return err
	}
	return swapIn(staged, dest)
}

// swapIn puts what stands at source where dest stands. A plain file onto a
// plain file is one rename and stays that way. With a directory on either side
// rename refuses, so what stands is moved aside first and dropped only once the
// new one is in place: a swap that fails then puts the old one back instead of
// leaving nothing there at all.
func swapIn(source, dest string) error {
	sourceInfo, err := os.Lstat(source)
	if err != nil {
		return err
	}
	destInfo, err := os.Lstat(dest)
	if err != nil {
		return err
	}
	if !sourceInfo.IsDir() && !destInfo.IsDir() {
		return os.Rename(source, dest)
	}
	aside, err := stagingName(dest)
	if err != nil {
		return err
	}
	if err := os.Rename(dest, aside); err != nil {
		return err
	}
	if err := os.Rename(source, dest); err != nil {
		_ = os.Rename(aside, dest)
		return err
	}
	// The swap is done, so a failure to drop the old one is not a failed
	// replacement; it leaves a directory behind and nothing else.
	_ = os.RemoveAll(aside)
	return nil
}

// stagingName picks a free name beside dest for the half built replacement and
// for what it replaces. The leading dot keeps it out of the way for the moment
// it exists, and the counter keeps two replacements at once apart.
func stagingName(dest string) (string, error) {
	dir := filepath.Dir(dest)
	base := filepath.Base(dest)
	for i := 1; i < 100; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf(".%s.replacing-%d", base, i))
		if _, err := os.Lstat(candidate); err != nil {
			return candidate, nil
		}
	}
	return "", errors.New("Could not make room for the replacement.")
}

// freeCopyName picks "name copy", then "name copy 2" and so on, keeping the
// extension where there is one.
func freeCopyName(source string) (string, error) {
	dir := filepath.Dir(source)
	base := filepath.Base(source)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; i < 100; i++ {
		suffix := " copy"
		if i > 1 {
			suffix = fmt.Sprintf(" copy %d", i)
		}
		candidate := filepath.Join(dir, stem+suffix+ext)
		if _, err := os.Lstat(candidate); err != nil {
			return candidate, nil
		}
	}
	return "", errors.New("Too many copies of that name already.")
}

// copyFile writes source to dest through a temp file in the same directory, so
// a failed copy never leaves a half written file behind.
func copyFile(source, dest string, mode os.FileMode) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".copy-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// copyTree copies a directory recursively. Anything that is not a regular file
// or a directory (symlinks, sockets) is skipped rather than followed, so a copy
// can never reach outside the project.
func copyTree(source, dest string) error {
	return filepath.WalkDir(source, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			if err := os.Mkdir(target, info.Mode().Perm()); !errors.Is(err, fs.ErrExist) {
				return err
			}
			return nil
		case info.Mode().IsRegular():
			return copyFile(p, target, info.Mode().Perm())
		default:
			return nil
		}
	})
}
