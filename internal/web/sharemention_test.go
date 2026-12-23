package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
	coderclaude "github.com/marein/dev-cockpit/internal/coder/claude"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/ollama"
	"github.com/marein/dev-cockpit/internal/share"
	"github.com/marein/dev-cockpit/internal/tmux"
)

// mentionGuests is writeGuests with shop on Anna's link beside the assistants
// and one skill of the assistant's coder.
func mentionGuests(t *testing.T) *writeGuests {
	t.Helper()
	w := newWriteGuests(t)
	w.s.quickOpen = filesystem.NewQuickOpenCache()
	home := isolateSkillEnv(t)
	writeTestSkill(t, filepath.Join(home, ".claude", "skills"), "review", "---\nname: review\ndescription: Review the diff\n---\nbody\n")
	w.s.coders = []*coder.Manager{coder.NewManager(w.s.cfg, tmux.New(), coderclaude.New(t.TempDir(), "", w.s.settings, ollama.New(w.s.settings, "http://127.0.0.1:1/catalog", "")), w.s.projects)}
	w.change(t, share.Change{Add: []share.Resource{{Kind: share.KindProject, Target: "shop"}}})
	return w
}

func (w *writeGuests) change(t *testing.T, c share.Change) {
	t.Helper()
	if err := w.s.shares.Apply(w.sh.ID, c); err != nil {
		t.Fatal(err)
	}
}

// ask is a GET of the message box for JSON, below the link's address.
func (w *writeGuests) ask(token, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, sharePathPrefix+token+path, nil)
	req.Header.Set("Accept", "application/json")
	return w.guestSend(req)
}

// The @ of a guest offers the projects of their link and the files in them. A
// project off the link answers like one that does not exist, by name too, and
// the lookup reads the link as it stands.
func TestAGuestMentionsTheProjectsOfTheirLinkAlone(t *testing.T) {
	w := mentionGuests(t)
	bound := "?assistant=" + w.id
	files := func(name string) string { return "/mention/files" + bound + "&q=&project=" + url.QueryEscape(name) }
	projects := func() string {
		t.Helper()
		rec := w.guest(sharePathPrefix + w.token + "/mention/projects" + bound)
		if rec.Code != http.StatusOK {
			t.Fatalf("the projects = %d %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	if body := projects(); strings.Count(body, "data-project-name=") != 1 || !strings.Contains(body, `data-project-name="shop"`) || strings.Contains(body, "blog") {
		t.Fatalf("the projects read %s", body)
	}
	rec := w.ask(w.token, files("shop"))
	var got mentionAnswer
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || len(got.Files) != 1 || got.Files[0].Path != "README.md" || !strings.HasSuffix(got.Files[0].Ref, "/shop/README.md") {
		t.Fatalf("the files of shop = %d %s", rec.Code, rec.Body.String())
	}
	for _, name := range []string{"blog", "nope", "../blog", "shop/../blog", ""} {
		refused(t, "the files of "+name, w.ask(w.token, files(name)), http.StatusNotFound, "Project not found.")
	}
	w.change(t, share.Change{Remove: []share.Resource{{Kind: share.KindProject, Target: "shop"}}})
	if body := projects(); strings.Contains(body, "data-project-name") {
		t.Fatalf("a project off the link is offered: %s", body)
	}
	refused(t, "the files of a project off the link", w.ask(w.token, files("shop")), http.StatusNotFound, "Project not found.")
}

// The / of a guest offers what the owner's offers on that assistant.
func TestAGuestReadsTheSkillsTheOwnerReads(t *testing.T) {
	w := mentionGuests(t)
	path := "/assistants/" + w.id + "/skills"
	rec, owner := w.ask(w.token, path), w.get(path)
	if rec.Code != http.StatusOK || rec.Body.String() != owner || !strings.Contains(owner, `"name":"review"`) {
		t.Fatalf("the guest reads %d %s, the owner %s", rec.Code, rec.Body.String(), owner)
	}
}

// Without Write neither answers: on the assistant of the link that has none,
// on a link that grants none, after the grant went and after the link ended.
// A request naming no assistant of the link is the plain 404.
func TestTheMessageBoxReadsStandUnderWrite(t *testing.T) {
	w := mentionGuests(t)
	_, reads := w.linkOf(t, "Bert", []share.Resource{{Kind: share.KindAssistant, Target: w.id}, {Kind: share.KindProject, Target: "shop"}})
	paths := func(id string) []string {
		return []string{"/mention/projects?assistant=" + id, "/mention/files?project=shop&q=&assistant=" + id, "/assistants/" + id + "/skills"}
	}
	const denied = "The link does not let you write to this assistant."
	const gone = "The page you're looking for doesn't exist or has moved."
	for _, path := range paths(w.other) {
		refused(t, "the assistant without Write, "+path, w.ask(w.token, path), http.StatusForbidden, denied)
	}
	for _, path := range paths(w.id) {
		refused(t, "the link without Write, "+path, w.ask(reads, path), http.StatusForbidden, denied)
	}
	for _, path := range append(paths("nope"), "/mention/projects", "/mention/files?project=shop&q=") {
		refused(t, "no assistant of the link, "+path, w.ask(w.token, path), http.StatusNotFound, gone)
	}
	w.change(t, share.Change{Grants: []share.Resource{{Kind: share.KindAssistant, Target: w.id}}})
	for _, path := range paths(w.id) {
		refused(t, "after Write went, "+path, w.ask(w.token, path), http.StatusForbidden, denied)
	}
	if err := w.s.shares.Revoke(w.sh.ID); err != nil {
		t.Fatal(err)
	}
	for _, path := range paths(w.id) {
		refused(t, "after the revoke, "+path, w.ask(w.token, path), http.StatusNotFound, gone)
	}
}

// Only a skill the coder lists opens a guest's prompt, a command of the coder's
// own stays text.
func TestAGuestsSlashIsMarkedOnlyForAListedSkill(t *testing.T) {
	w := mentionGuests(t)
	for text, want := range map[string]bool{"/review now": true, "/clear": false, "/reviews": false, "hi /review": false, "/etc/hosts": false} {
		if rec := w.write(w.token, w.id, text); rec.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", text, rec.Code, rec.Body.String())
		}
		stored := w.messages(t, w.id)
		at := slices.IndexFunc(stored, func(m assistant.Message) bool { return m.Content == text })
		if at < 0 || stored[at].From == nil || stored[at].From.Skill != want {
			t.Fatalf("%s is not stored with skill %v: %+v", text, want, stored)
		}
	}
}
