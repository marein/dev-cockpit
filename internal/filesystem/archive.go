package filesystem

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// WriteTarGz streams dir as a gzipped tar, with prefix as the single top level
// folder inside the archive. Only directories and regular files go in, anything
// else (symlinks, sockets) is skipped so the archive stays inside the project.
func WriteTarGz(w io.Writer, dir, prefix string) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	walkErr := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !d.IsDir() && !info.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		name := prefix
		if rel != "." {
			name = path.Join(prefix, filepath.ToSlash(rel))
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = name
		if d.IsDir() {
			header.Name += "/"
		}
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
	if walkErr != nil {
		_ = tw.Close()
		_ = gz.Close()
		return walkErr
	}
	if err := tw.Close(); err != nil {
		_ = gz.Close()
		return err
	}
	return gz.Close()
}

// Extract limits keep a crafted archive from filling the disk.
const (
	maxExtractBytes = 1 << 30 // 1 GiB unpacked
	maxExtractFiles = 20000
)

// ArchiveExt reports whether the name looks like an archive the editor can
// unpack, and returns the name without that extension.
func ArchiveExt(name string) (string, bool) {
	lower := strings.ToLower(name)
	for _, ext := range []string{".tar.gz", ".tgz", ".tar", ".zip"} {
		if strings.HasSuffix(lower, ext) && len(lower) > len(ext) {
			return name[:len(name)-len(ext)], true
		}
	}
	return "", false
}

// ExtractArchive unpacks root/rel into a new folder next to it, named after the
// archive. The folder name is free by construction, so nothing is overwritten.
// Only directories and regular files are written; anything else in the archive
// (symlinks, devices, paths that would leave the folder) is skipped.
func ExtractArchive(root, rel string) (Entry, error) {
	target, err := ResolveUnder(root, rel)
	if err != nil {
		return Entry{}, err
	}
	info, err := os.Stat(target)
	if err != nil || !info.Mode().IsRegular() {
		return Entry{}, errors.New("File not found.")
	}
	stem, ok := ArchiveExt(filepath.Base(target))
	if !ok {
		return Entry{}, errors.New("That file is not a tar, tar.gz or zip archive.")
	}
	dest, err := freeName(filepath.Join(filepath.Dir(target), stem))
	if err != nil {
		return Entry{}, err
	}
	if err := os.Mkdir(dest, 0o755); err != nil {
		return Entry{}, err
	}
	if strings.HasSuffix(strings.ToLower(target), ".zip") {
		err = extractZip(target, dest)
	} else {
		err = extractTar(target, dest)
	}
	if err != nil {
		_ = os.RemoveAll(dest)
		return Entry{}, err
	}
	out, err := os.Stat(dest)
	if err != nil {
		return Entry{}, err
	}
	return entryFromInfo(out, relTo(root, dest)), nil
}

// freeName returns base, or base with a counter, whichever is not taken yet.
func freeName(base string) (string, error) {
	for i := 1; i < 100; i++ {
		candidate := base
		if i > 1 {
			candidate = fmt.Sprintf("%s %d", base, i)
		}
		if _, err := os.Lstat(candidate); err != nil {
			return candidate, nil
		}
	}
	return "", errors.New("Too many folders with that name already.")
}

// extractPath joins the entry name onto dest and refuses anything that would
// land outside it.
func extractPath(dest, name string) (string, bool) {
	clean := path.Clean("/" + strings.ReplaceAll(name, "\\", "/"))
	out := filepath.Join(dest, filepath.FromSlash(strings.TrimPrefix(clean, "/")))
	if out == dest || !IsUnder(out, dest) {
		return "", false
	}
	return out, true
}

func extractTar(archive, dest string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	var reader io.Reader = f
	if !strings.HasSuffix(strings.ToLower(archive), ".tar") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return errors.New("That file is not a readable tar.gz archive.")
		}
		defer gz.Close()
		reader = gz
	}
	tr := tar.NewReader(reader)
	var written int64
	var count int
	for {
		header, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return errors.New("That file is not a readable archive.")
		}
		out, ok := extractPath(dest, header.Name)
		if !ok {
			continue
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := mkdirUnder(dest, out); err != nil {
				return err
			}
		case tar.TypeReg:
			count++
			written += header.Size
			if count > maxExtractFiles || written > maxExtractBytes {
				return errors.New("The archive is too large to unpack here.")
			}
			if err := mkdirUnder(dest, filepath.Dir(out)); err != nil {
				return err
			}
			if err := writeStream(out, tr, os.FileMode(header.Mode).Perm()); err != nil {
				return err
			}
		}
	}
}

func extractZip(archive, dest string) error {
	r, err := zip.OpenReader(archive)
	if err != nil {
		return errors.New("That file is not a readable zip archive.")
	}
	defer r.Close()
	var written uint64
	var count int
	for _, entry := range r.File {
		out, ok := extractPath(dest, entry.Name)
		if !ok {
			continue
		}
		if entry.FileInfo().IsDir() {
			if err := mkdirUnder(dest, out); err != nil {
				return err
			}
			continue
		}
		if !entry.FileInfo().Mode().IsRegular() {
			continue
		}
		count++
		written += entry.UncompressedSize64
		if count > maxExtractFiles || written > maxExtractBytes {
			return errors.New("The archive is too large to unpack here.")
		}
		if err := mkdirUnder(dest, filepath.Dir(out)); err != nil {
			return err
		}
		rc, err := entry.Open()
		if err != nil {
			return err
		}
		err = writeStream(out, rc, entry.Mode().Perm())
		_ = rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// writeStream writes one extracted entry, capped so a lying header cannot make
// it run away.
func writeStream(out string, src io.Reader, mode os.FileMode) error {
	if mode == 0 {
		mode = 0o644
	}
	f, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(src, maxExtractBytes))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}
