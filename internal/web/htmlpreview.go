package web

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"maps"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/share"
)

// An HTML preview runs the scripts of a file, so its page has an origin of its
// own. No cookie reaches that origin, which is why these routes stand outside
// the session. The page's address answers an empty page, @dc/html-preview sends
// it the text. The files beside it open with a key. The page's scripts can read
// the key and pass it on, so a key ends after htmlKeyLife and opens only what a
// page is made of.
const (
	htmlPreviewPath = "/html-preview"
	htmlKeyLife     = time.Hour
)

// htmlPreviewPolicy keeps the page off the cockpit's origin at every address,
// not only inside the frame. Only the cockpit frames it, so no other site can
// show a page of its own under the cockpit's address.
const htmlPreviewPolicy = "sandbox allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox; form-action 'none'; frame-ancestors 'self'"

// htmlFileTypes are the files a page loads beside pictures, video and audio.
// cors lets the page read the bytes of a file, browsers load a module or a font
// no other way.
var htmlFileTypes = map[string]struct {
	kind string
	cors bool
}{
	".css": {"text/css; charset=utf-8", false}, ".svg": {"image/svg+xml", false},
	".js": {"text/javascript; charset=utf-8", true}, ".mjs": {"text/javascript; charset=utf-8", true},
	".woff": {"font/woff", true}, ".woff2": {"font/woff2", true}, ".ttf": {"font/ttf", true}, ".otf": {"font/otf", true},
}

// htmlKey opens the files below one editor's root. A guest's key holds the link
// it was given for.
type htmlKey struct {
	token string
	root  editorRoot
	link  *share.Share
	until time.Time
}

func (k htmlKey) guest() string {
	if k.link == nil {
		return ""
	}
	return k.link.ID
}

func (k htmlKey) owner() string { return k.guest() + " " + k.root.Key }

// htmlKeys holds the keys by the hash of their token. A restart ends them, so an
// editor asks for its key before every run of a page.
type htmlKeys struct {
	mu   sync.Mutex
	open map[[sha256.Size]byte]htmlKey
}

// give answers the key of a root again while it has more than half its life left,
// so there are never more than two for one root and link.
func (h *htmlKeys) give(key htmlKey, now time.Time) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	maps.DeleteFunc(h.open, func(_ [sha256.Size]byte, k htmlKey) bool { return !now.Before(k.until) })
	for _, k := range h.open {
		if k.owner() == key.owner() && k.until.Sub(now) > htmlKeyLife/2 {
			return k.token
		}
	}
	secret := make([]byte, 32)
	_, _ = rand.Read(secret)
	key.token, key.until = base64.RawURLEncoding.EncodeToString(secret), now.Add(htmlKeyLife)
	if h.open == nil {
		h.open = map[[sha256.Size]byte]htmlKey{}
	}
	h.open[sha256.Sum256([]byte(key.token))] = key
	return key.token
}

func (h *htmlKeys) find(token string, now time.Time) (htmlKey, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	k, ok := h.open[sha256.Sum256([]byte(token))]
	return k, ok && now.Before(k.until)
}

// handleEditorHTMLPreview answers the address below which the editor's files
// run as pages, once the caller trusts them.
func (s *Server) handleEditorHTMLPreview(c *gin.Context) {
	root, ok := s.editorRoot(c)
	if !ok {
		return
	}
	c.Header("Cache-Control", "no-store")
	if !s.trust.Has(trustingGuest(c), root.Key) {
		c.JSON(http.StatusForbidden, gin.H{"error": "HTML files run as pages only after they are trusted."})
		return
	}
	key := htmlKey{root: root}
	if g, ok := guestOf(c); ok {
		key.link = &g.share
	}
	c.JSON(http.StatusOK, gin.H{"address": htmlPreviewPath + "/" + s.htmlKeys.give(key, time.Now()) + "/"})
}

// handleHTMLPreview answers every HTML file with the same empty page, whatever
// the key, so the address tells nothing and a page that loads itself again
// never lands on the login.
func (s *Server) handleHTMLPreview(c *gin.Context) {
	c.Header("Content-Security-Policy", htmlPreviewPolicy)
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Content-Type-Options", "nosniff")
	rel := strings.TrimPrefix(c.Param("path"), "/")
	if ext := strings.ToLower(path.Ext(rel)); ext == ".html" || ext == ".htm" {
		c.Header("Cache-Control", "no-cache")
		c.HTML(http.StatusOK, "html_preview.gohtml", nil)
		return
	}
	if !s.serveHTMLFile(c, rel) {
		c.String(http.StatusNotFound, "File not found.")
	}
}

func (s *Server) serveHTMLFile(c *gin.Context, rel string) bool {
	key, ok := s.htmlKeys.find(c.Param("key"), time.Now())
	if !ok {
		return false
	}
	dir, ok := s.htmlKeyRoot(key)
	if !ok {
		return false
	}
	target, info, err := filesystem.ResolveExistingFile(dir, rel)
	if err != nil {
		return false
	}
	// A guest gets no file the Files tab would not open.
	if key.link != nil && key.root.isWorkspace() {
		if _, err := s.workspace.Files(key.root.ID).Resolve(rel); err != nil {
			return false
		}
	}
	// A symlink counts as the file it leads to.
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	target, err = filepath.EvalSymlinks(target)
	if err != nil {
		return false
	}
	at, err := filepath.Rel(realDir, target)
	if err != nil || hiddenPath(rel) || hiddenPath(at) {
		return false
	}
	ext := strings.ToLower(filepath.Ext(at))
	kind := htmlFileTypes[ext]
	if kind.kind == "" {
		if !inlineImageExt[ext] && !inlineMediaExt[ext] {
			return false
		}
		kind.kind = mime.TypeByExtension(ext)
	}
	file, err := os.Open(target)
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }()
	if kind.kind != "" {
		c.Header("Content-Type", kind.kind)
	}
	if kind.cors {
		c.Header("Access-Control-Allow-Origin", "null")
	}
	c.Header("Cache-Control", "private, no-cache")
	http.ServeContent(c.Writer, c.Request, "", info.ModTime(), file)
	return true
}

// htmlKeyRoot looks the root up again, so a key opens nothing of a root that is
// gone, left the guest's link or is no longer trusted.
func (s *Server) htmlKeyRoot(key htmlKey) (string, bool) {
	if !s.trust.Has(key.guest(), key.root.Key) {
		return "", false
	}
	if key.link != nil {
		link, ok := s.shares.Current(*key.link)
		if !ok || !s.linkHolds(link, key.root) {
			return "", false
		}
	}
	dir, err := s.editorRootPath(key.root)
	return dir, err == nil
}

func (s *Server) linkHolds(link share.Share, root editorRoot) bool {
	if root.Kind == assistantKind {
		_, ok := link.Resource(share.KindAssistant, root.ID)
		return ok
	}
	_, ok := s.liveShareProject(link, root.ID)
	return ok && root.Kind == projectKind
}

func hiddenPath(rel string) bool {
	for part := range strings.SplitSeq(filepath.ToSlash(rel), "/") {
		if strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}
