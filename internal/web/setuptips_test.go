package web

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/coder"
	coderclaude "github.com/marein/dev-cockpit/internal/coder/claude"
	"github.com/marein/dev-cockpit/internal/ollama"
	"github.com/marein/dev-cockpit/internal/tmux"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// tips reads each tip off the page in its order, a read one with a mark.
func (ss setupSession) tips(page string) []string {
	var out []string
	for _, part := range strings.Split(page, `data-setup-tip="`)[1:] {
		id, rest, _ := strings.Cut(part, `"`)
		if summary, _, _ := strings.Cut(rest, "</summary>"); strings.Contains(summary, "data-setup-tip-read") {
			id += "+"
		}
		out = append(out, id)
	}
	return out
}

// withClaudeAndGit is a cockpit that offers every tip.
func (ss setupSession) withClaudeAndGit() {
	bin := ss.t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		ss.t.Fatal(err)
	}
	ss.t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	claude := coderclaude.New(ss.t.TempDir(), "", ss.s.settings, ollama.New(ss.s.settings, "http://127.0.0.1:1/catalog", ""))
	ss.s.coders = []*coder.Manager{coder.NewManager(ss.s.cfg, tmux.New(), claude, ss.s.projects)}
	ss.s.setup = ss.s.newSetup()
}

func TestEverySetupTipIsWholeAndLeadsToItsPlace(t *testing.T) {
	ss := newSetupSession(t)
	ss.withClaudeAndGit()
	list := ss.s.setupTips()
	if len(list) < 10 || len(list) > 15 || list[0].ID != "install" || len(list[0].view.Ways) != 3 {
		t.Fatalf("%d tips, the first is %+v", len(list), list[0].view)
	}
	var ids []string
	for _, tip := range list {
		v := tip.view
		if slices.Contains(ids, tip.ID) || v.Icon == "" || v.Title == "" || v.Text == "" || (v.Link == "") != (v.LinkText == "") || utf8.RuneCountInString(v.Title) > 40 {
			t.Fatalf("tip %+v", v)
		}
		ids = append(ids, tip.ID)
		if _, spot, ok := strings.Cut(v.Link, "#"); ok && !strings.Contains(ss.get(v.Link), `id="`+spot+`"`) {
			t.Fatalf("%s leads to %s, which has no such place", tip.ID, v.Link)
		}
	}
	if got := ss.tips(ss.get(setupPath)); !slices.Equal(got, ids) {
		t.Fatalf("the page lists %v, want %v", got, ids)
	}
}

func TestATipIsReadForGood(t *testing.T) {
	ss := newSetupSession(t)
	read := func(id string) int { return ss.post(setupPath, url.Values{"form": {"read"}, "id": {id}}).Code }
	fresh := ss.tips(ss.get(setupPath))
	if code := read("nobody"); code != http.StatusBadRequest {
		t.Fatalf("an unknown tip answered %d", code)
	}
	if code := read(fresh[0]); code != http.StatusSeeOther {
		t.Fatalf("reading a tip answered %d", code)
	}
	ss.s.setup = ss.s.newSetup()
	for _, path := range []string{setupPath, setupPath + "/items"} {
		if got := ss.tips(ss.get(path)); got[0] != fresh[0]+"+" || !slices.Equal(got[1:], fresh[1:]) {
			t.Fatalf("after a restart %s lists %v", path, got)
		}
	}
	ss.want("a read tip changes no item", "messengers=open push=open browser-extension=open forge=open", 4)
	for _, id := range fresh[1:] {
		read(id)
	}
	ss.want("every tip read", "messengers=open push=open browser-extension=open forge=open", 4)
}

func TestATipThisInstanceCannotDoIsAbsent(t *testing.T) {
	ss := newSetupSession(t)
	ss.withClaudeAndGit()
	stands := func(id string) bool { return slices.Contains(ss.tips(ss.get(setupPath)), id) }
	if !stands("status-line") || !stands("worktree-script") {
		t.Fatal("claude or git is here and its tip is not")
	}
	ss.s.coders = nil
	if stands("status-line") {
		t.Fatal("the status line's tip stands without claude")
	}
	t.Setenv("PATH", t.TempDir())
	if stands("worktree-script") {
		t.Fatal("the worktrees' tip stands without git")
	}
	assistants := len(ss.s.assistants.Coders()) > 0
	for _, id := range []string{"mention", "skill", "quote", "trigger", "line-comments"} {
		if stands(id) != assistants {
			t.Fatalf("%s stands %v with assistants %v", id, !assistants, assistants)
		}
	}
	for _, tip := range ss.s.setupTips() {
		if !tip.Offered() && ss.post(setupPath, url.Values{"form": {"read"}, "id": {tip.ID}}).Code != http.StatusBadRequest {
			t.Fatalf("%s is absent and can be read", tip.ID)
		}
	}
	if data := ss.s.setupData(render.Page{}); len(data.Tips) == 0 || data.Tips[0].ID != "install" {
		t.Fatalf("tips %+v", data.Tips)
	}
}
