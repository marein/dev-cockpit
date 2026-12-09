package web

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/coder"
	coderclaude "github.com/marein/dev-cockpit/internal/coder/claude"
	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/ollama"
	"github.com/marein/dev-cockpit/internal/tmux"
)

func hooksSession(t *testing.T, settings string) (s *Server, home string, send func(*http.Request) *httptest.ResponseRecorder, post func(path string, form url.Values, local ...bool) *httptest.ResponseRecorder) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	if settings != "" {
		if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(settings), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, s = modelSettingsServer(t)
	s.coders = []*coder.Manager{coder.NewManager(config.Config{}, tmux.New(), coderclaude.New(t.TempDir(), filepath.Join(t.TempDir(), "inbox"), s.settings, ollama.New(s.settings, "http://127.0.0.1:1/catalog", "")), s.projects)}
	send, token := ownerSession(t, s)
	post = func(path string, form url.Values, local ...bool) *httptest.ResponseRecorder {
		form.Set(csrfFieldName, token)
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if len(local) > 0 && local[0] {
			req = req.WithContext(context.WithValue(req.Context(), localCallKey, true))
		}
		return send(req)
	}
	return s, home, send, post
}

func getBody(t *testing.T, send func(*http.Request) *httptest.ResponseRecorder, path string) string {
	t.Helper()
	rec := send(httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: %d", path, rec.Code)
	}
	return html.UnescapeString(rec.Body.String())
}

func TestAHookIsCreatedShownWithItsScriptAndDeleted(t *testing.T) {
	s, home, send, post := hooksSession(t, `{"theme": "dark"}`)
	script := filepath.Join(home, ".claude", "gate.sh")
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho gate-logic\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	base := s.coderBase(s.coders[0]) + "/hooks"
	rec := post(base, url.Values{"event": {"Stop"}, "command": {"bash " + script}, "timeout": {"30"}, "status_message": {"Gating"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != base {
		t.Fatalf("create answered %d to %q", rec.Code, rec.Header().Get("Location"))
	}
	list := getBody(t, send, base)
	if !strings.Contains(list, "Hook created.") || !strings.Contains(list, ">Gating<") || !strings.Contains(list, "30s · gate.sh") {
		t.Fatal("the list does not show the created hook by its status message, timeout and script")
	}
	if strings.Contains(list, "bash "+script) || strings.Contains(list, "/delete") {
		t.Fatal("the list shows the full command or a delete")
	}
	hooks, _ := coder.HookRepositoryOf(s.coders[0].Coder()).List()
	var created coder.Hook
	for _, h := range hooks {
		if h.Command == "bash "+script {
			created = h
		}
	}
	if view := getBody(t, send, base+"/"+created.ID); !strings.Contains(view, `action="`+base+"/"+created.ID+`/delete"`) {
		t.Fatal("the hook's page offers no delete")
	}
	edit := getBody(t, send, base+"/"+created.ID+"/edit")
	if !strings.Contains(edit, "<dc-code-view") || !strings.Contains(edit, "echo gate-logic") {
		t.Fatal("the edit page does not show the script")
	}

	rec = post(base+"/"+created.ID+"/delete", url.Values{})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("delete answered %d", rec.Code)
	}
	data, _ := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if strings.Contains(string(data), "gate.sh") || !strings.Contains(string(data), `"theme": "dark"`) {
		t.Fatalf("after the delete the file holds %s", data)
	}
}

func TestARefusedHookRendersTheFormAgainWithWhatWasSentAndTheErrorAtItsField(t *testing.T) {
	s, home, _, post := hooksSession(t, "")
	base := s.coderBase(s.coders[0]) + "/hooks"
	rec := post(base, url.Values{"event": {"Stop"}, "command": {"echo kept"}, "timeout": {"-5"}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a negative timeout answered %d", rec.Code)
	}
	body := html.UnescapeString(rec.Body.String())
	if !strings.Contains(body, "echo kept") || !strings.Contains(body, `id="hook_timeout-error"`) || !strings.Contains(body, `value="-5"`) {
		t.Fatal("the form does not keep what was sent or misses the error at the timeout")
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); !os.IsNotExist(err) {
		t.Fatal("a refused hook wrote the file")
	}
}

func TestAManagedHookIsShownButItsEditAndDeleteAreRefusedWithTheManagedNote(t *testing.T) {
	s, home, send, post := hooksSession(t, "")
	repo := coder.HookRepositoryOf(s.coders[0].Coder())
	managed := coder.Hook{}
	hooks, _ := repo.List()
	for _, h := range hooks {
		if h.Managed {
			managed = h
			break
		}
	}
	if managed.ID == "" {
		t.Fatal("no managed hook listed")
	}
	base := s.coderBase(s.coders[0]) + "/hooks"
	if list := getBody(t, send, base); !strings.Contains(list, `title="`+managedHookNote+`"`) {
		t.Fatal("the cockpit's row carries no managed note")
	}
	for _, rec := range []*httptest.ResponseRecorder{
		send(httptest.NewRequest(http.MethodGet, base+"/"+managed.ID+"/edit", nil)),
		post(base+"/"+managed.ID, url.Values{"event": {"Stop"}, "command": {"x"}}),
		post(base+"/"+managed.ID+"/delete", url.Values{}),
	} {
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != base {
			t.Fatalf("answered %d to %q", rec.Code, rec.Header().Get("Location"))
		}
		if list := getBody(t, send, base); !strings.Contains(list, managedHookNote) {
			t.Fatal("the refusal carries no managed note")
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); !os.IsNotExist(err) {
		t.Fatal("a refused managed hook wrote the file")
	}
}

func TestTheCockpitsHooksRenderAsOneRowNotOnePerEvent(t *testing.T) {
	s, _, send, _ := hooksSession(t, "")
	hooks, _ := coder.HookRepositoryOf(s.coders[0].Coder()).List()
	var managed []coder.Hook
	for _, h := range hooks {
		if h.Managed {
			managed = append(managed, h)
		}
	}
	if len(managed) < 2 {
		t.Fatalf("%d managed hooks, the test needs several", len(managed))
	}
	list := getBody(t, send, s.coderBase(s.coders[0])+"/hooks")
	if n := strings.Count(list, "Reports each turn to the cockpit"); n != 1 {
		t.Fatalf("the cockpit's hooks stand in %d rows", n)
	}
	if !strings.Contains(list, fmt.Sprintf("On %d events", len(managed))) {
		t.Fatal("the cockpit's row does not count its events")
	}
	for _, h := range managed {
		if strings.Count(list, `data-hook="`+h.ID+`"`) != 1 {
			t.Fatalf("the %s hook is not one event of the cockpit's row", h.Event)
		}
	}
}

func TestAHookCannotBeWrittenOverTheLocalSocket(t *testing.T) {
	s, home, _, post := hooksSession(t, "")
	base := s.coderBase(s.coders[0]) + "/hooks"
	rec := post(base, url.Values{"event": {"Stop"}, "command": {"x"}}, true)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), hooksLocalRefusal) {
		t.Fatalf("a local create answered %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); !os.IsNotExist(err) {
		t.Fatal("a local call wrote the file")
	}
}

func TestAHookPageShowsOnlyTheFilesItsCommandNamesWhateverTheRequestAsks(t *testing.T) {
	s, home, send, post := hooksSession(t, "")
	dir := filepath.Join(home, ".claude", "hooks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "gate.sh")
	besideSecret := filepath.Join(dir, "secret.txt")
	homeSecret := filepath.Join(home, ".env")
	for path, text := range map[string]string{
		script:       "echo named-script-text\n",
		besideSecret: "beside-secret-text\n",
		homeSecret:   "home-secret-text\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	base := s.coderBase(s.coders[0]) + "/hooks"
	if rec := post(base, url.Values{"event": {"Stop"}, "command": {"bash " + script}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("create answered %d", rec.Code)
	}
	var id string
	hooks, _ := coder.HookRepositoryOf(s.coders[0].Coder()).List()
	for _, h := range hooks {
		if h.Command == "bash "+script {
			id = h.ID
		}
	}

	var bodies []string
	for _, secret := range []string{besideSecret, homeSecret, "../../.env", "~/.env"} {
		q := "?" + url.Values{"path": {secret}, "file": {secret}, "script": {secret}}.Encode()
		for _, path := range []string{base + "/" + id + "/edit" + q, base + "/" + id + q, base + q} {
			rec := send(httptest.NewRequest(http.MethodGet, path, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s: %d", path, rec.Code)
			}
			bodies = append(bodies, html.UnescapeString(rec.Body.String()))
		}
		rec := send(httptest.NewRequest(http.MethodGet, base+"/"+url.PathEscape(secret)+"/edit", nil))
		bodies = append(bodies, html.UnescapeString(rec.Body.String()))
	}
	for _, body := range bodies {
		if strings.Contains(body, "beside-secret-text") || strings.Contains(body, "home-secret-text") {
			t.Fatal("a page shows a file no hook names")
		}
	}
	if !strings.Contains(bodies[0], "echo named-script-text") {
		t.Fatal("the edit page does not show the named script")
	}
}
