package web

import (
	"fmt"
	"hash/fnv"
	"log"
	"path/filepath"
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/filesystem"
)

// workspaceWalkShare makes the tick wait at least 20 times as long as the last
// walk took, so a huge workspace does not keep the disk busy.
const workspaceWalkShare = 20

// workspaceFiles holds the listing of every workspace a Files tab shows. While
// one is watched, its tick walks the disk and the pulls read what it found.
type workspaceFiles struct {
	mu    sync.Mutex
	roots map[string]*workspaceListing
}

type workspaceListing struct {
	until   time.Time
	running bool

	// walk is held while the disk is read, so pulls at the same time share one
	// walk.
	walk    sync.Mutex
	started time.Time
	took    time.Duration
	fresh   bool
	files   []filesystem.RecentFile
	sum     string
}

func newWorkspaceFiles() *workspaceFiles {
	return &workspaceFiles{roots: map[string]*workspaceListing{}}
}

func (w *workspaceFiles) of(id string) (*workspaceListing, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	entry := w.roots[id]
	if entry == nil {
		entry = &workspaceListing{}
		w.roots[id] = entry
	}
	return entry, entry.running
}

// read walks a watched workspace only when again is set or moved was called.
func (w *workspaceFiles) read(id string, again bool, walk func() []filesystem.RecentFile) ([]filesystem.RecentFile, string) {
	asked := time.Now()
	entry, watched := w.of(id)
	entry.walk.Lock()
	defer entry.walk.Unlock()
	if entry.fresh && ((watched && !again) || entry.started.After(asked)) {
		return entry.files, entry.sum
	}
	entry.started = time.Now()
	entry.files = walk()
	entry.took = time.Since(entry.started)
	entry.sum = sumOf(entry.files)
	entry.fresh = true
	return entry.files, entry.sum
}

// moved makes the next read walk the disk.
func (w *workspaceFiles) moved(id string) {
	entry, _ := w.of(id)
	entry.walk.Lock()
	defer entry.walk.Unlock()
	entry.fresh = false
}

// watch extends the window of a workspace. It returns the listing when the
// caller has to start its tick, nil when the tick runs.
func (w *workspaceFiles) watch(id string, now time.Time) *workspaceListing {
	entry, _ := w.of(id)
	w.mu.Lock()
	defer w.mu.Unlock()
	entry.until = now.Add(fileWatchWindow)
	if entry.running {
		return nil
	}
	entry.running = true
	return entry
}

// goesOn forgets the workspace once its window is over.
func (w *workspaceFiles) goesOn(id string, entry *workspaceListing, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.roots[id] != entry {
		return false
	}
	if now.Before(entry.until) {
		return true
	}
	delete(w.roots, id)
	return false
}

func (w *workspaceFiles) forget(id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.roots, id)
}

func sumOf(files []filesystem.RecentFile) string {
	h := fnv.New64a()
	for _, file := range files {
		_, _ = fmt.Fprintf(h, "%s\x00%s\x00", file.Path, stampOf(file))
	}
	return fmt.Sprintf("%016x", h.Sum64())
}

func stampOf(file filesystem.RecentFile) string {
	return fmt.Sprintf("%x-%x", file.Size, file.Modified.UnixNano())
}

// listWorkspace makes no directory, so a visit leaves the workspace untouched.
func (s *Server) listWorkspace(id string, again bool) ([]filesystem.RecentFile, string) {
	return s.workspaceFiles.read(id, again, func() []filesystem.RecentFile {
		root, err := filepath.EvalSymlinks(s.workspace.Dir(id))
		if err != nil {
			return nil
		}
		files, err := filesystem.RecentFiles(root, s.exclusions(), func(rel string) bool { return !assistant.IsGenerated(rel) })
		if err != nil {
			log.Printf("files of assistant %s: %v", id, err)
		}
		return files
	})
}

// watchWorkspace returns false when the file poll is off.
func (s *Server) watchWorkspace(id string) bool {
	if s.editorSettings().FilePollSeconds <= 0 {
		return false
	}
	if entry := s.workspaceFiles.watch(id, time.Now()); entry != nil {
		s.workspaceFiles.moved(id)
		go s.pollWorkspace(id, entry)
	}
	return true
}

func (s *Server) pollWorkspace(id string, entry *workspaceListing) {
	_, sum := s.listWorkspace(id, false)
	for {
		seconds := s.editorSettings().FilePollSeconds
		if seconds <= 0 {
			s.workspaceFiles.forget(id)
			return
		}
		entry.walk.Lock()
		rest := max(time.Duration(seconds)*time.Second, entry.took*workspaceWalkShare)
		entry.walk.Unlock()
		time.Sleep(rest)
		if !s.workspaceFiles.goesOn(id, entry, time.Now()) {
			return
		}
		if _, now := s.listWorkspace(id, true); now != sum {
			sum = now
			s.publishWorkspace(id, "", "")
		}
	}
}

// publishWorkspace carries both paths when the cockpit itself renamed or moved
// an entry.
func (s *Server) publishWorkspace(id, from, to string) {
	data := map[string]string{"assistant": id}
	if from != "" {
		data["from"], data["to"] = from, to
	}
	s.bus.Publish(eventbus.Event{Type: "assistantfiles", Data: data})
}

func (s *Server) workspaceWritten(root editorRoot, from, to string) {
	if root.Assistant == "" {
		return
	}
	s.workspaceFiles.moved(root.Assistant)
	s.publishWorkspace(root.Assistant, from, to)
}
