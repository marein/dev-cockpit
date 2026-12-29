package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/settings"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// The files are in the worktree before the lists hear of the project and before
// the post script runs. A failed copy and a failed script ring once, together.
func TestWorktreeCreateCopiesTheIgnoredFilesFirst(t *testing.T) {
	gin.SetMode(gin.TestMode)
	root, state := t.TempDir(), t.TempDir()
	source := worktreeSourceRepo(t, root, "app")
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(source, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".git/info/exclude", ".env\nlocal\n")
	write(".env", "KEY=1\n")
	write("local", "mine\n")
	write(project.WorktreeIncludeFile, ".env\nlocal\n")
	bus := eventbus.New()
	s := &Server{cfg: config.Config{StateDir: state}, projects: worktreeProjects(t, root), gitWrites: newGitWrites(), bus: bus, settings: settings.New(filepath.Join(state, "settings.json"))}
	var failed []WorktreeFailure
	s.SetWorktreeFailed(func(f WorktreeFailure) { failed = append(failed, f) })
	r := gin.New()
	r.POST("/projects", s.handleProjectCreate)
	r.POST("/settings/projects/worktrees", s.handleSettingsProjectsWorktreesSave)
	create := func(branch string) (map[string]any, string) {
		t.Helper()
		form := url.Values{"create": {render.WorktreeChoice("app")}, "branch_mode": {"new"}, "new_branch": {branch}, "start": {"master"}}
		req := httptest.NewRequest(http.MethodPost, "/projects", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		answer := map[string]any{}
		if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("create answered %d: %s", rec.Code, rec.Body.String())
		}
		return answer, filepath.Join(root, "app-"+branch)
	}
	if err := project.SavePostScript(s.postScriptPath(), "#!/bin/sh\ncat .env local\nexit 3\n"); err != nil {
		t.Fatal(err)
	}

	events, stop := bus.Subscribe()
	defer stop()
	copied := make(chan bool, 1)
	go func() {
		for ev := range events {
			if ev.Type == "projects" {
				_, err := os.Stat(filepath.Join(root, "app-one", ".env"))
				copied <- err == nil
				return
			}
		}
	}()
	made, _ := create("one")
	if made["files_copied"] != float64(2) || made["files_error"] != "" || made["post_script_output"] != "KEY=1\nmine\n" {
		t.Fatalf("unexpected answer %v", made)
	}
	if !<-copied {
		t.Fatal("the lists heard of the project before its files were there")
	}
	if len(failed) != 1 || failed[0].Files != "" || failed[0].PostScript == nil {
		t.Fatalf("a failed script alone rang %+v", failed)
	}

	if err := os.Remove(filepath.Join(source, project.WorktreeIncludeFile)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(source, project.WorktreeIncludeFile), 0o700); err != nil {
		t.Fatal(err)
	}
	made, _ = create("two")
	if made["files_error"] != "no files copied, .worktreeinclude is not a regular file" || made["post_script_error"] != "exit status 3" {
		t.Fatalf("unexpected answer %v", made)
	}
	if len(failed) != 2 || failed[1].Files == "" || failed[1].PostScript == nil || failed[1].Project != "app-two" {
		t.Fatalf("both failures rang %+v", failed)
	}

	s.settings.Set(project.WorktreeIncludeSettingKey, "off")
	if made, _ = create("three"); made["files_error"] != nil || made["files_copied"] != nil {
		t.Fatalf("switched off it answered %v", made)
	}
}

// The switch is on when never set and follows a form that posts it. A post
// without it leaves it alone, and a refused script keeps what was picked and
// saves nothing.
func TestTheWorktreeFilesSwitchIsSavedWithTheForm(t *testing.T) {
	const path = "/settings/projects/worktrees"
	ss := newSharingSession(t)
	want := func(when, page, stored string, on bool) {
		t.Helper()
		if got := ss.s.settings.Get(project.WorktreeIncludeSettingKey); got != stored {
			t.Fatalf("%s: stored %q, want %q", when, got, stored)
		}
		_, tag, _ := strings.Cut(page, `id="worktree-include"`)
		tag, _, _ = strings.Cut(tag, ">")
		if strings.Contains(tag, " checked") != on {
			t.Fatalf("%s: the switch reads %q, want on %v", when, tag, on)
		}
	}
	saved := func(when string, form url.Values, stored string, on bool) {
		t.Helper()
		if rec := ss.post(path, form); rec.Code != http.StatusSeeOther {
			t.Fatalf("%s: the save answered %d", when, rec.Code)
		}
		want(when, ss.get(path), stored, on)
	}
	want("never set", ss.get(path), "", true)
	saved("a form without the switch", url.Values{"post_script": {""}}, "", true)
	saved("off", url.Values{"worktree_include": {"off"}, "post_script": {""}}, "off", false)
	saved("the script alone", url.Values{"post_script": {"#!/bin/sh\n"}}, "off", false)
	refused := ss.post(path, url.Values{"worktree_include": {"off", "on"}, "post_script": {"no interpreter"}})
	want("a refused script", refused.Body.String(), "off", true)
	if !strings.Contains(refused.Body.String(), "no interpreter") {
		t.Fatal("the refused script lost what was typed")
	}
	saved("on again", url.Values{"worktree_include": {"off", "on"}, "post_script": {""}}, "on", true)
}

func TestAnAssistantsPostScriptLeavesTheWorktreeFilesSwitch(t *testing.T) {
	f := newPostScriptFixture(t)
	setApprovalAsks(f.s.settings, approvalWorktreePostScript, false)
	f.s.settings.Set(project.WorktreeIncludeSettingKey, "off")
	f.postScriptAs(t, http.MethodPost, f.owner, "#!/bin/sh\n")
	if f.postScript() == "" || f.s.worktreeInclude() {
		t.Fatalf("the script reads %q, the switch is on: %v", f.postScript(), f.s.worktreeInclude())
	}
}
