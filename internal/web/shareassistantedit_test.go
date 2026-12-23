package web

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/coder/antigravity"
	coderclaude "github.com/marein/dev-cockpit/internal/coder/claude"
	"github.com/marein/dev-cockpit/internal/coder/codex"
	"github.com/marein/dev-cockpit/internal/coder/copilot"
	"github.com/marein/dev-cockpit/internal/coder/opencode"
	"github.com/marein/dev-cockpit/internal/share"
	"github.com/marein/dev-cockpit/internal/tmux"
)

const noWrite = "The link does not let you write to this assistant."

func (w *writeGuests) editRequest(token, id, route string, form ...string) *http.Request {
	values := url.Values{}
	for i := 0; i < len(form); i += 2 {
		values.Set(form[i], form[i+1])
	}
	req := w.request(token, id, values)
	req.URL.Path += "/editor/" + route
	return req
}

func (w *writeGuests) edit(route string, form ...string) *httptest.ResponseRecorder {
	return w.guestSend(w.editRequest(w.token, w.id, route, form...))
}

func (w *writeGuests) put(t *testing.T, rel, text string) {
	t.Helper()
	at := filepath.Join(w.s.workspace.Dir(w.id), rel)
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (w *writeGuests) holds(t *testing.T, rel, want string) {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(w.s.workspace.Dir(w.id), rel))
	if err != nil || string(text) != want {
		t.Fatalf("%s holds %q, %v, want %q", rel, text, err, want)
	}
}

func (w *writeGuests) absent(t *testing.T, rel string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(w.s.workspace.Dir(w.id), rel)); !os.IsNotExist(err) {
		t.Fatalf("%s stands there, %v", rel, err)
	}
}

func (w *writeGuests) version(t *testing.T, token, rel string) string {
	t.Helper()
	body := w.guest(sharePathPrefix + token + "/assistants/" + w.id + "/files/view?path=" + url.QueryEscape(rel)).Body.String()
	found := regexp.MustCompile(`data-file-version="([^"]+)"`).FindStringSubmatch(body)
	if found == nil {
		t.Fatalf("%s opens without a version: %s", rel, body)
	}
	return found[1]
}

// A guest with Write changes any file of the workspace the way the owner does,
// a save never lands on what somebody else wrote meanwhile.
func TestAGuestWithWriteEditsFiles(t *testing.T) {
	w := newWriteGuests(t)
	events, stop := w.s.bus.Subscribe()
	defer stop()
	const rel = "assistant-files/proof.txt"
	version := w.version(t, w.token, rel)
	rec := w.edit("file", "path", rel, "content", "guest", "version", version)
	var saved struct{ Version string }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &saved) != nil || saved.Version == "" {
		t.Fatalf("the save = %d %s", rec.Code, rec.Body)
	}
	w.holds(t, rel, "guest")
	if ev := <-events; ev.Type != "assistantfiles" {
		t.Fatalf("the save tells %+v", ev)
	}
	w.put(t, rel, "owner")
	for _, stale := range []string{version, saved.Version} {
		refused(t, "a save over a newer text", w.edit("file", "path", rel, "content", "late", "version", stale), http.StatusConflict, "The file changed on disk after it was opened.")
	}
	refused(t, "a save without a version over a file", w.edit("file", "path", rel, "content", "late"), http.StatusBadRequest, newFileNote)
	w.holds(t, rel, "owner")
	if rec := w.edit("rename", "path", rel, "newName", "kept.txt"); rec.Code != http.StatusOK {
		t.Fatalf("the rename = %d %s", rec.Code, rec.Body)
	}
	refused(t, "a rename onto a file", w.edit("rename", "path", "assistant-files/kept.txt", "newName", "secret.txt"), http.StatusBadRequest, "A file or folder with that name already exists.")
	if rec := w.edit("delete", "path", "assistant-files/kept.txt"); rec.Code != http.StatusOK {
		t.Fatalf("the delete = %d %s", rec.Code, rec.Body)
	}
	refused(t, "a save of a deleted file", w.edit("file", "path", "assistant-files/kept.txt", "content", "late", "version", version), http.StatusConflict, "The file no longer exists on disk.")
	refused(t, "making it again", w.edit("file", "path", "assistant-files/kept.txt", "content", "again"), http.StatusBadRequest, newFileNote)
	w.absent(t, "assistant-files/kept.txt")
}

// The tab offers a guest the owner's controls with Write and none without. The
// editor stays the owner's either way.
func TestTheFilesTabOffersAGuestWhatTheLinkGrants(t *testing.T) {
	w := newWriteGuests(t)
	_, reads := w.linkOf(t, "Bert", []share.Resource{{Kind: share.KindAssistant, Target: w.id}})
	for token, writes := range map[string]bool{w.token: true, reads: false} {
		base := sharePathPrefix + token + "/assistants/" + w.id
		page, view := w.guest(base).Body.String(), w.guest(base+"/files/view?path=assistant-files/proof.txt").Body.String()
		if strings.Contains(page, `write-url="`+base+`/editor"`) != writes || strings.Contains(view, `data-file-write="`+base+`/editor"`) != writes {
			t.Fatalf("writing %v, the tab says where writes go otherwise", writes)
		}
		for _, control := range []string{"data-file-edit>", "data-file-save", "data-file-menu"} {
			if strings.Contains(view, control) != writes {
				t.Fatalf("writing %v, %s stands otherwise", writes, control)
			}
		}
		if strings.Contains(view, "data-file-download>") == writes {
			t.Fatalf("writing %v, the download stands beside the menu that holds it", writes)
		}
		if strings.Contains(page, "editor-url") || strings.Contains(page, "data-files-editor") || strings.Contains(view, "data-file-editor") {
			t.Fatalf("writing %v, a way into the owner's editor", writes)
		}
		for _, route := range []string{"", "/list", "/file?path=assistant-files/proof.txt", "/raw?path=assistant-files/proof.txt", "/archive", "/search?q=proof", "/name"} {
			w.notFound(t, "the editor's "+route, base+"/editor"+route)
		}
	}
	for _, route := range []string{"create", "mkdir", "move", "copy", "extract", "replace", "search-draft", "upload", "preview", "headings", "watch"} {
		if rec := w.edit(route, "path", "assistant-files/x.txt"); rec.Code != http.StatusNotFound {
			t.Fatalf("the editor's %s = %d", route, rec.Code)
		}
	}
	if owner := w.get("/assistants/" + w.id); !strings.Contains(owner, `write-url="/assistants/`+w.id+`/editor" editor-url="/assistants/`+w.id+`/editor"`) {
		t.Fatal("the owner's tab lost its controls")
	}
}

// What the cockpit writes, a folder and anything outside the workspace take no
// write of a guest, by whatever name or link they are reached.
func TestAGuestsEditsStayInTheirFiles(t *testing.T) {
	w := newWriteGuests(t)
	dir := w.s.workspace.Dir(w.id)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	generated := []string{"CLAUDE.md", "AGENTS.md", "cockpit"}
	for _, name := range generated {
		w.put(t, name, "the memory")
	}
	w.put(t, "loose.txt", "loose")
	for name, target := range map[string]string{"up": dir, "memory.txt": filepath.Join(dir, "CLAUDE.md"), "out.txt": outside, "out": filepath.Dir(outside)} {
		if err := os.Symlink(target, filepath.Join(dir, "assistant-files", name)); err != nil {
			t.Fatal(err)
		}
	}
	paths := []string{"claude.md", "./CLAUDE.md", "assistant-files/../CLAUDE.md", "assistant-files/up/CLAUDE.md", "assistant-files/memory.txt", "assistant-files/out.txt", "assistant-files/out/outside.txt", "../../outside.txt", outside, "assistant-files", "assistant-files/up", "", "."}
	for _, rel := range append(paths, generated...) {
		for _, form := range [][]string{{"file", "content", "x"}, {"file", "content", "x", "version", "0"}, {"rename", "newName", "mine.txt"}, {"delete"}} {
			rec := w.edit(form[0], append(form[1:], "path", rel)...)
			if rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden && rec.Code != http.StatusConflict {
				t.Fatalf("%v of %q = %d %s", form, rel, rec.Code, rec.Body)
			}
			if strings.Contains(rec.Body.String(), "the memory") {
				t.Fatalf("%v of %q answers what stands there", form, rel)
			}
		}
	}
	for _, name := range append(generated, "claude.md", "Cockpit", " CLAUDE.md ") {
		refused(t, "taking the name "+name, w.edit("rename", "path", "loose.txt", "newName", name), http.StatusForbidden, generatedFileNote)
	}
	for _, name := range []string{"../x.txt", "assistant-files/x.txt", "..", ""} {
		if rec := w.edit("rename", "path", "loose.txt", "newName", name); rec.Code != http.StatusBadRequest {
			t.Fatalf("the name %q = %d", name, rec.Code)
		}
	}
	for _, name := range generated {
		w.holds(t, name, "the memory")
	}
	w.holds(t, "loose.txt", "loose")
	w.holds(t, "assistant-files/proof.txt", "proof")
	if text, _ := os.ReadFile(outside); string(text) != "outside" {
		t.Fatalf("a file outside holds %q", text)
	}
}

// A guest's new file comes with a message, so no save makes one, and no rename
// hands a coder settings or instructions.
func TestAGuestsEditsMakeNoFileAndNoCoderConfig(t *testing.T) {
	w := newWriteGuests(t)
	for _, co := range []coder.Coder{&antigravity.Coder{}, &coderclaude.Coder{}, &codex.Coder{}, &copilot.Coder{}, &opencode.Coder{}} {
		w.s.coders = append(w.s.coders, coder.NewManager(w.s.cfg, tmux.New(), co, w.s.projects))
	}
	dir := w.s.workspace.Dir(w.id)
	w.put(t, "loose.txt", "loose")
	w.put(t, ".claude/notes.txt", "notes")
	if err := os.Symlink(filepath.Join(dir, ".claude"), filepath.Join(dir, "assistant-files", "way")); err != nil {
		t.Fatal(err)
	}
	version := w.version(t, w.token, "loose.txt")
	for _, rel := range []string{"new.txt", "assistant-files/new.txt", ".mcp.json", "CLAUDE.local.md", "opencode.json", ".claude/settings.json", "assistant-files/way/settings.json", "new/new.txt"} {
		refused(t, "making "+rel, w.edit("file", "path", rel, "content", "x"), http.StatusBadRequest, newFileNote)
		refused(t, "making "+rel+" with a version", w.edit("file", "path", rel, "content", "x", "version", version), http.StatusConflict, "The file no longer exists on disk.")
		byQuery := w.editRequest(w.token, w.id, "file", "path", rel, "content", "x")
		byQuery.URL.RawQuery = "version=" + version
		if rec := w.guestSend(byQuery); rec.Code < 400 {
			t.Fatalf("making %s with the version in the address = %d", rel, rec.Code)
		}
		w.absent(t, rel)
	}
	for _, name := range []string{
		".mcp.json", ".env", " .mcp.json", "CLAUDE.local.md", "claude.LOCAL.md", "CLAUDE.md.", "CLAUDE.local.md. .", "AGENTS.override.md", "GEMINI.md", "opencode.json", "opencode.jsonc",
	} {
		refused(t, "the name "+name, w.edit("rename", "path", "loose.txt", "newName", name), http.StatusForbidden, coderFileNote)
		byQuery := w.editRequest(w.token, w.id, "rename", "path", "loose.txt")
		byQuery.URL.RawQuery = url.Values{"newName": {name}}.Encode()
		refused(t, "the name "+name+" in the address", w.guestSend(byQuery), http.StatusForbidden, coderFileNote)
	}
	for _, name := range []string{"CLAUDE.md", "AGENTS.md", "CLAUDE.local.md"} {
		refused(t, "the name "+name+" in a folder", w.edit("rename", "path", "assistant-files/proof.txt", "newName", name), http.StatusForbidden, coderFileNote)
	}
	for _, rel := range []string{".claude/notes.txt", "assistant-files/way/notes.txt"} {
		refused(t, "a rename in a hidden folder of "+rel, w.edit("rename", "path", rel, "newName", "settings.json"), http.StatusForbidden, coderFileNote)
	}
	w.holds(t, "loose.txt", "loose")
	w.holds(t, "assistant-files/proof.txt", "proof")
	w.holds(t, ".claude/notes.txt", "notes")
	for from, name := range map[string]string{"loose.txt": "claude-notes.md", "assistant-files/proof.txt": "my opencode.json.txt"} {
		if rec := w.edit("rename", "path", from, "newName", name); rec.Code != http.StatusOK {
			t.Fatalf("the plain name %q = %d %s", name, rec.Code, rec.Body)
		}
	}
	owner := gin.New()
	owner.POST("/assistants/:id/editor/file", w.s.handleEditorSaveFile)
	owner.POST("/assistants/:id/editor/rename", w.s.handleEditorRename)
	for route, form := range map[string]url.Values{"file": {"path": {"new.json"}, "content": {"{}"}}, "rename": {"path": {"claude-notes.md"}, "newName": {"CLAUDE.local.md"}}} {
		req := httptest.NewRequest(http.MethodPost, "/assistants/"+w.id+"/editor/"+route, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		if owner.ServeHTTP(rec, req); rec.Code != http.StatusOK {
			t.Fatalf("the owner's %s = %d %s", route, rec.Code, rec.Body)
		}
	}
}

// Every edit stands under Write of its own assistant, read once the request is
// in.
func TestAGuestsEditsEndWithTheirGrant(t *testing.T) {
	const gone = "The page you're looking for doesn't exist or has moved."
	w := newWriteGuests(t)
	_, reads := w.linkOf(t, "Bert", []share.Resource{{Kind: share.KindAssistant, Target: w.id}})
	const rel = "assistant-files/proof.txt"
	edits := map[string][]string{"file": {"path", rel, "content", "x", "version", w.version(t, w.token, rel)}, "rename": {"path", rel, "newName", "x"}, "delete": {"path", rel}}
	entry := share.Resource{Kind: share.KindAssistant, Target: w.id}
	for route, form := range edits {
		refused(t, route+" without Write", w.guestSend(w.editRequest(reads, w.id, route, form...)), http.StatusForbidden, noWrite)
		refused(t, route+" at the link's other assistant", w.guestSend(w.editRequest(w.token, w.other, route, form...)), http.StatusForbidden, noWrite)
		refused(t, route+" at an assistant off the link", w.guestSend(w.editRequest(w.token, "00000000-0000-4000-8000-000000000000", route, form...)), http.StatusNotFound, gone)
		forged := w.editRequest(w.token, w.id, route, form...)
		forged.Header.Set("X-CSRF-Token", guestCSRF(reads))
		if rec := w.guestSend(forged); rec.Code != http.StatusForbidden {
			t.Fatalf("%s with another link's CSRF token = %d", route, rec.Code)
		}
		local := w.editRequest(w.token, w.id, route, form...)
		if rec := w.guestSend(local.WithContext(context.WithValue(local.Context(), localCallKey, true))); rec.Code != http.StatusForbidden {
			t.Fatalf("%s over the local socket = %d", route, rec.Code)
		}
		for what, tc := range map[string]struct {
			meanwhile func(id string) error
			code      int
			words     string
		}{
			"Write taken away":      {func(id string) error { return w.s.shares.Apply(id, share.Change{Grants: []share.Resource{entry}}) }, http.StatusForbidden, noWrite},
			"the assistant removed": {func(id string) error { return w.s.shares.Apply(id, share.Change{Remove: []share.Resource{entry}}) }, http.StatusNotFound, gone},
			"the link revoked":      {w.s.shares.Revoke, http.StatusNotFound, gone},
		} {
			sh, token := w.linkOf(t, "Anna", []share.Resource{
				{Kind: share.KindAssistant, Target: w.id, Permissions: []share.Permission{share.Write}},
				{Kind: share.KindAssistant, Target: w.other},
			})
			req := w.editRequest(token, w.id, route, form...)
			req.Body = io.NopCloser(&lateBody{Reader: req.Body, meanwhile: func() {
				if err := tc.meanwhile(sh.ID); err != nil {
					t.Fatalf("%s: %v", what, err)
				}
			}})
			refused(t, route+" held back, "+what, w.guestSend(req), tc.code, tc.words)
		}
	}
	w.holds(t, rel, "proof")
}
