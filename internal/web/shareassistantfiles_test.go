package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/share"
)

const scriptSVG = `<svg xmlns="http://www.w3.org/2000/svg"><script>fetch("/settings")</script></svg>`

func (w *writeGuests) uploadRequest(t *testing.T, token, id string, files ...[2]string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for _, file := range files {
		part, err := form.CreateFormFile("file", file[0])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(part, file[1])
	}
	_ = form.Close()
	req := httptest.NewRequest(http.MethodPost, sharePathPrefix+token+"/assistants/"+id+"/user-upload", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-CSRF-Token", guestCSRF(token))
	return req
}

func (w *writeGuests) upload(t *testing.T, token, id string, files ...[2]string) []map[string]any {
	t.Helper()
	rec := w.guestSend(w.uploadRequest(t, token, id, files...))
	var answer struct{ Files []map[string]any }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &answer) != nil || len(answer.Files) != len(files) {
		t.Fatalf("the upload = %d %s", rec.Code, rec.Body.String())
	}
	return answer.Files
}

func (w *writeGuests) sendFiles(token, text string, names ...string) *httptest.ResponseRecorder {
	return w.guestSend(w.request(token, w.id, url.Values{"form": {"message"}, "message": {text}, "attachment": names}))
}

func (w *writeGuests) ownerMedia(t *testing.T, name string) *httptest.ResponseRecorder {
	t.Helper()
	r := gin.New()
	r.GET("/assistants/:id/media/*path", w.s.handleAssistantMedia)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assistants/"+w.id+"/media/"+name, nil))
	return rec
}

// A guest's files show and open in the message they came with, for the guest
// and the owner, and what a browser may run is served to both without scripts.
func TestAGuestsFilesOpenForBothOnceTheirMessageWentOut(t *testing.T) {
	w := newWriteGuests(t)
	files := w.upload(t, w.token, w.id, [2]string{"pic.svg", scriptSVG}, [2]string{"index.html", "<script>1</script>"}, [2]string{"page", "<html><script>1</script>"}, [2]string{"note.txt", "hello"}, [2]string{"shot.png", "\x89PNG"})
	for _, file := range files {
		if len(file) != 3 || file["name"] == "" || file["size"] == nil {
			t.Fatalf("the upload answers %+v", file)
		}
	}
	media := sharePathPrefix + w.token + "/assistants/" + w.id + "/media/"
	names := []string{"pic.svg", "index.html", "page", "note.txt", "shot.png"}
	for _, name := range names {
		w.notFound(t, "an unsent "+name, media+"user-upload/"+name)
		w.notFound(t, "an unsent "+name+" by its folder", media+"link-upload/"+w.sh.ID+"/"+name)
		w.notFound(t, "an unsent "+name+" out of the workspace", media+"..%2Flink-upload%2F"+w.sh.ID+"%2F"+name)
	}
	if rec := w.sendFiles(w.token, "", names...); rec.Code != http.StatusOK {
		t.Fatalf("the send = %d %s", rec.Code, rec.Body.String())
	}
	if len(w.news) != 1 || w.news[0].Text != strings.Join(names, ", ") {
		t.Fatalf("the news is %+v", w.news)
	}
	guest, owner := w.guest(sharePathPrefix+w.token+"/assistants/"+w.id).Body.String(), w.get("/assistants/"+w.id)
	for i, name := range names {
		if !strings.Contains(guest, `href="`+media+"user-upload/"+name) || !strings.Contains(owner, `href="/assistants/`+w.id+`/media/user-upload/`+name) {
			t.Fatalf("%s is not linked for both", name)
		}
		for who, rec := range map[string]*httptest.ResponseRecorder{"guest": w.guest(media + "user-upload/" + name), "owner": w.ownerMedia(t, "user-upload/"+name)} {
			sandboxed := rec.Header().Get("Content-Security-Policy") == "sandbox"
			if rec.Code != http.StatusOK || rec.Header().Get("X-Content-Type-Options") != "nosniff" || sandboxed != (who == "guest" || i < 3) {
				t.Fatalf("%s for the %s = %d, sandboxed %v as %s", name, who, rec.Code, sandboxed, rec.Header().Get("Content-Type"))
			}
		}
	}
	rec := w.ownerMedia(t, "user-upload/index.html?download=1")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Disposition") != "attachment; filename=index.html" || rec.Body.String() != "<script>1</script>" {
		t.Fatalf("the download = %d %q", rec.Code, rec.Header().Get("Content-Disposition"))
	}
}

// A guest names in a message only what they uploaded through their own link. A
// file that waits for its message stands in no Files tab, and a path a guest
// types opens a file of the workspace as it does for the owner, never one the
// cockpit writes.
func TestAGuestSendsNoFileButTheirOwn(t *testing.T) {
	w := newWriteGuests(t)
	_, twin := w.linkOf(t, "Anna", []share.Resource{{Kind: share.KindAssistant, Target: w.id, Permissions: []share.Permission{share.Write}}})
	w.upload(t, twin, w.id, [2]string{"twin.txt", "x"})
	uploads, _ := w.s.assistants.UploadDir(w.id)
	if err := os.MkdirAll(uploads, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uploads, "owners.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"twin.txt", "owners.txt", "proof.txt", "../../workspace/assistant-files/secret.txt"} {
		refused(t, "naming "+name, w.sendFiles(w.token, "hi", name), http.StatusBadRequest, name+" is no longer available. Remove it or attach it again.")
	}
	base := sharePathPrefix + w.token + "/assistants/" + w.id
	if files, _ := w.s.listWorkspace(w.id, true); len(files) == 0 || slices.ContainsFunc(files, func(file filesystem.RecentFile) bool { return strings.Contains(file.Path, "twin") }) {
		t.Fatalf("the Files tab lists %+v", files)
	}
	for _, path := range []string{"user-upload/twin.txt", "link-upload/" + w.sh.ID + "/twin.txt"} {
		for _, address := range []string{base + "/files/raw/" + path, base + "/files/view?path=" + url.QueryEscape(path)} {
			if rec := w.guest(address); rec.Code != http.StatusNotFound {
				t.Fatalf("a waiting file at %s = %d", address, rec.Code)
			}
		}
	}
	secret, rules := filepath.Join(w.s.workspace.Dir(w.id), assistant.FilesDirName, "secret.txt"), filepath.Join(w.s.workspace.Dir(w.id), "CLAUDE.md")
	if rec := w.write(w.token, w.id, "see "+secret+" and "+rules); rec.Code != http.StatusOK {
		t.Fatalf("the send = %d", rec.Code)
	}
	if page := w.guest(base).Body.String(); !strings.Contains(page, base+"/media/assistant-files/secret.txt") || strings.Contains(page, base+"/media/CLAUDE.md") {
		t.Fatal("the guest's words link no file, or one the cockpit writes")
	}
	w.notFound(t, "a file of the cockpit a guest named", base+"/media/CLAUDE.md")
}

// An upload stands under the same grant as a message, read once the file is
// in, and stores nothing when it is refused.
func TestAnUploadIsRefusedWithoutWrite(t *testing.T) {
	const denied = "The link does not let you write to this assistant."
	w := newWriteGuests(t)
	file := [2]string{"note.txt", strings.Repeat("x", maxHeldBody+10)}
	refused(t, "another assistant of the link", w.guestSend(w.uploadRequest(t, w.token, w.other, file)), http.StatusForbidden, denied)
	forged := w.uploadRequest(t, w.token, w.id, file)
	forged.Header.Set("X-CSRF-Token", "x")
	if rec := w.guestSend(forged); rec.Code != http.StatusForbidden {
		t.Fatalf("a forged token = %d", rec.Code)
	}
	local := w.uploadRequest(t, w.token, w.id, file)
	if rec := w.guestSend(local.WithContext(context.WithValue(local.Context(), localCallKey, true))); rec.Code != http.StatusForbidden {
		t.Fatalf("the local socket = %d", rec.Code)
	}
	refused(t, "an upload without a file", w.guestSend(w.uploadRequest(t, w.token, w.id)), http.StatusBadRequest, "Pick a file first.")
	entry := share.Resource{Kind: share.KindAssistant, Target: w.id}
	held := w.uploadRequest(t, w.token, w.id, file)
	held.Body = io.NopCloser(&lateBody{Reader: held.Body, meanwhile: func() {
		if err := w.s.shares.Apply(w.sh.ID, share.Change{Grants: []share.Resource{entry}}); err != nil {
			t.Fatal(err)
		}
	}})
	refused(t, "a file held back past Write", w.guestSend(held), http.StatusForbidden, denied)
	for _, id := range []string{w.id, w.other} {
		dir, _ := w.s.assistants.LinkUploadDir(w.sh.ID, id)
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Fatalf("a refused upload left %d files", len(left))
		}
	}
	if err := w.s.shares.Revoke(w.sh.ID); err != nil {
		t.Fatal(err)
	}
	if rec := w.guestSend(w.uploadRequest(t, w.token, w.id, file)); rec.Code != http.StatusNotFound {
		t.Fatalf("a revoked link = %d", rec.Code)
	}
}

// A body past what waits in memory arrives whole, and one file up to the
// owner's limit goes in.
func TestALargeFileOfAGuestArrivesWhole(t *testing.T) {
	w := newWriteGuests(t)
	w.s.cfg.MaxRequestBodySize = 3<<20 + uploadEnvelope
	whole := strings.Repeat("0123456789abcdef", 3<<20/16)
	w.upload(t, w.token, w.id, [2]string{"big.log", whole})
	refused(t, "a file over the limit", w.guestSend(w.uploadRequest(t, w.token, w.id, [2]string{"big.log", whole + "x"})), http.StatusRequestEntityTooLarge, "That file is too large.")
	dir, _ := w.s.assistants.LinkUploadDir(w.sh.ID, w.id)
	if body, err := os.ReadFile(filepath.Join(dir, "big.log")); err != nil || string(body) != whole {
		t.Fatalf("%d bytes arrived, %v", len(body), err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Fatalf("%d files wait", len(left))
	}
}
