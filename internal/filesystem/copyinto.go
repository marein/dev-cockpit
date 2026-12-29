package filesystem

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
)

const (
	// copyChunk is how much of a file is copied before the context is asked
	// again.
	copyChunk = 8 << 20
	// copyFirstSize is the size up to which a file named by itself is copied
	// before the folders are read.
	copyFirstSize = 1 << 20
	copyWorkers   = 8
	// copySmall is the size up to which files are ordered by path, not by size.
	copySmall = 64 << 10
	copyBatch = 256
)

// CopyTally is how far CopyInto came. Copied counts files and symlinks. Total
// is how many there were to copy, zero when the context ended before that was
// known. Skipped counts what it leaves out on purpose: repositories, FIFOs,
// sockets and devices. Failed counts what could not be copied, Failure is why,
// for one of them.
type CopyTally struct {
	Copied, Total, Skipped, Failed int
	Failure                        error
}

// CopyInto copies the named paths from one directory into another, small files
// first. A path with a trailing slash is a folder with everything below it. A
// path that exists in the target stays as it is and counts nowhere. Files keep
// their content, permissions and modification time, new folders their
// permissions, symlinks their destination. Nothing is read or written outside
// the two directories. When ctx ends it stops and leaves no half file behind.
func CopyInto(ctx context.Context, from, to string, paths []string) (CopyTally, error) {
	source, err := os.OpenRoot(from)
	if err != nil {
		return CopyTally{}, err
	}
	defer source.Close()
	target, err := os.OpenRoot(to)
	if err != nil {
		return CopyTally{}, err
	}
	defer target.Close()
	c := &intoCopy{ctx: ctx, from: source, to: target, dirs: map[string]error{}}
	c.run(paths)
	return c.tally, nil
}

type intoItem struct {
	path string
	size int64
	link bool
}

type intoCopy struct {
	ctx      context.Context
	from, to *os.Root

	mu    sync.Mutex
	tally CopyTally
	// stood counts the files the target had already.
	stood int

	dirMu sync.Mutex
	// dirs holds every folder of the target that was asked for, with why it
	// cannot take a file.
	dirs map[string]error
	// tight are the folders made here whose own mode could block the copying.
	// They get it at the end.
	tight []intoDir
}

type intoDir struct {
	path string
	mode fs.FileMode
}

func (c *intoCopy) run(paths []string) {
	var folders, single []string
	for _, p := range paths {
		if folder, ok := strings.CutSuffix(p, "/"); ok {
			folders = append(folders, folder)
		} else {
			single = append(single, p)
		}
	}
	first, rest := c.stat(single)
	if c.ctx.Err() != nil {
		return
	}
	defer c.tighten()
	found := c.tally.Failed + len(first) + len(rest)
	c.copyAll(first)
	failed := c.tally.Failed
	files, dirs := c.read(folders)
	if c.ctx.Err() != nil && len(folders) > 0 {
		return
	}
	found += c.tally.Failed - failed + len(files)
	c.copyAll(append(rest, files...))
	c.tally.Total = found - c.stood
	for _, dir := range dirs {
		if c.ctx.Err() != nil {
			return
		}
		if err := c.dir(dir); err != nil && c.tally.Failed == 0 {
			c.tally.Total++
			c.failed(dir, err)
		}
	}
}

// stat looks at the files named by themselves and parts the small ones from the
// rest.
func (c *intoCopy) stat(paths []string) (small, large []intoItem) {
	var mu sync.Mutex
	each(c.ctx, paths, func(p string) {
		info, err := c.from.Lstat(p)
		if err != nil {
			c.failed(p, err)
			return
		}
		item, ok := c.item(p, info)
		if !ok {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if item.size <= copyFirstSize {
			small = append(small, item)
		} else {
			large = append(large, item)
		}
	})
	return small, large
}

func (c *intoCopy) item(p string, info fs.FileInfo) (intoItem, bool) {
	switch {
	case info.Mode().IsRegular():
		return intoItem{path: p, size: info.Size()}, true
	case info.Mode()&fs.ModeSymlink != 0:
		return intoItem{path: p, link: true}, true
	}
	c.mu.Lock()
	c.tally.Skipped++
	c.mu.Unlock()
	return intoItem{}, false
}

func (c *intoCopy) failed(p string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tally.Failed++
	if c.tally.Failure != nil {
		return
	}
	var blocked noFolderError
	if errors.As(err, &blocked) {
		c.tally.Failure = blocked
		return
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		err = errno
	}
	c.tally.Failure = fmt.Errorf("%w: %s", err, p)
}

// read lists the files below the folders and every folder on the way, level by
// level.
func (c *intoCopy) read(level []string) (files []intoItem, dirs []string) {
	var mu sync.Mutex
	for len(level) > 0 && c.ctx.Err() == nil {
		var next []string
		each(c.ctx, level, func(folder string) {
			infos, err := c.readDir(folder)
			if err != nil {
				c.failed(folder, err)
				return
			}
			var here []intoItem
			var below []string
			for _, info := range infos {
				if info.Name() == ".git" {
					c.mu.Lock()
					c.tally.Skipped++
					c.mu.Unlock()
					return
				}
				p := path.Join(folder, info.Name())
				if info.IsDir() {
					below = append(below, p)
				} else if item, ok := c.item(p, info); ok {
					here = append(here, item)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			dirs = append(dirs, folder)
			files = append(files, here...)
			next = append(next, below...)
		})
		level = next
	}
	return files, dirs
}

func (c *intoCopy) readDir(folder string) ([]fs.FileInfo, error) {
	dir, err := c.from.OpenFile(folder, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return dir.Readdir(-1)
}

// copyAll copies the small files by path, then the others by size. Up to
// copyBatch small files in a row from one folder share one open of it, resolving
// the path of each one costs more than copying it.
func (c *intoCopy) copyAll(items []intoItem) {
	slices.SortFunc(items, func(a, b intoItem) int {
		return cmp.Or(cmp.Compare(max(a.size, copySmall), max(b.size, copySmall)), strings.Compare(a.path, b.path))
	})
	var batches []intoBatch
	for _, item := range items {
		dir, name := path.Split(item.path)
		if n := len(batches) - 1; n >= 0 && batches[n].dir == dir && len(batches[n].items) < copyBatch && item.size <= copySmall {
			batches[n].items = append(batches[n].items, intoItem{path: name, size: item.size, link: item.link})
			continue
		}
		batches = append(batches, intoBatch{dir: dir, items: []intoItem{{path: name, size: item.size, link: item.link}}})
	}
	each(c.ctx, batches, c.copyBatch)
}

// intoBatch is files of one folder, their paths are their names in it.
type intoBatch struct {
	dir   string
	items []intoItem
}

func (c *intoCopy) copyBatch(batch intoBatch) {
	dir := path.Clean(batch.dir)
	from, to, err := c.open(dir)
	if err != nil {
		for _, item := range batch.items {
			c.failed(batch.dir+item.path, err)
		}
		return
	}
	defer from.Close()
	defer to.Close()
	copied, stood := 0, 0
	for _, item := range batch.items {
		if c.ctx.Err() != nil {
			break
		}
		var err error
		if item.link {
			err = copyLink(from, to, item.path)
		} else {
			err = c.file(from, to, item.path)
		}
		switch {
		case err == nil:
			copied++
		case errors.Is(err, errStands):
			stood++
		case c.ctx.Err() == nil:
			c.failed(batch.dir+item.path, err)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tally.Copied += copied
	c.stood += stood
}

// open opens a folder on both sides, a missing one is made in the target first.
func (c *intoCopy) open(dir string) (from, to *os.Root, err error) {
	if err := c.dir(dir); err != nil {
		return nil, nil, err
	}
	if from, err = c.from.OpenRoot(dir); err != nil {
		return nil, nil, err
	}
	if to, err = c.to.OpenRoot(dir); err != nil {
		from.Close()
		return nil, nil, err
	}
	return from, to, nil
}

var errStands = errors.New("exists already")

// noFolderError is the path in the target that blocks a folder. It names itself
// because it can lie above the file that was not copied.
type noFolderError string

func (p noFolderError) Error() string {
	return "the target has a file or symlink where a folder belongs: " + string(p)
}

func copyLink(from, to *os.Root, name string) error {
	points, err := from.Readlink(name)
	if err != nil {
		return err
	}
	return stands(to.Symlink(points, name))
}

func (c *intoCopy) file(from, to *os.Root, name string) (err error) {
	// A FIFO that took the file's place would block the open otherwise.
	in, err := from.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("not a regular file")
	}
	out, err := to.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return stands(err)
	}
	defer func() {
		err = cmp.Or(err, out.Close())
		if err != nil {
			_ = to.Remove(name)
		}
	}()
	for {
		_, err := io.CopyN(out, in, copyChunk)
		if err == io.EOF {
			break
		}
		if err = cmp.Or(err, c.ctx.Err()); err != nil {
			return err
		}
	}
	at := syscall.NsecToTimeval(info.ModTime().UnixMicro() * 1000)
	_ = syscall.Futimes(int(out.Fd()), []syscall.Timeval{at, at})
	return out.Chmod(info.Mode().Perm())
}

func stands(err error) error {
	if errors.Is(err, fs.ErrExist) {
		return errStands
	}
	return err
}

// dir makes a folder of the source in the target, with every folder above it.
// One that exists stays as it is, a symlink in its place is not followed.
func (c *intoCopy) dir(p string) error {
	if p == "." {
		return nil
	}
	c.dirMu.Lock()
	defer c.dirMu.Unlock()
	return c.makeDir(p)
}

func (c *intoCopy) makeDir(p string) error {
	if err, asked := c.dirs[p]; asked {
		return err
	}
	var err error
	if above := path.Dir(p); above != "." {
		err = c.makeDir(above)
	}
	if err == nil {
		err = c.makeOne(p)
	}
	c.dirs[p] = err
	return err
}

func (c *intoCopy) makeOne(p string) error {
	if info, err := c.to.Lstat(p); err == nil {
		if !info.IsDir() {
			return noFolderError(p)
		}
		return nil
	}
	info, err := c.from.Lstat(p)
	if err != nil {
		return err
	}
	if err := c.to.Mkdir(p, 0o700); err != nil {
		return err
	}
	mode := info.Mode().Perm()
	if mode&0o700 != 0o700 {
		c.tight = append(c.tight, intoDir{path: p, mode: mode})
		return nil
	}
	return c.to.Chmod(p, mode)
}

// tighten gives the tight folders their own mode, the deepest first.
func (c *intoCopy) tighten() {
	for _, dir := range slices.Backward(c.tight) {
		if err := c.to.Chmod(dir.path, dir.mode); err != nil {
			c.failed(dir.path, err)
		}
	}
}

// each runs do for every item in their order, several at once, until ctx ends.
func each[T any](ctx context.Context, items []T, do func(T)) {
	next := make(chan T)
	var wg sync.WaitGroup
	for range min(copyWorkers, max(2, runtime.NumCPU()), len(items)) {
		wg.Go(func() {
			for item := range next {
				do(item)
			}
		})
	}
feed:
	for _, item := range items {
		select {
		case <-ctx.Done():
			break feed
		case next <- item:
		}
	}
	close(next)
	wg.Wait()
}
