package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// A cockpit that stops leaves no half file behind and no worktree that misses
// something without news of it.
func TestAStoppingCockpitSettlesItsWorktrees(t *testing.T) {
	gin.SetMode(gin.TestMode)
	root, state := t.TempDir(), t.TempDir()
	source := worktreeSourceRepo(t, root, "app")
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(source, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".git/info/exclude", ".env\nhuge\n")
	write(".env", "KEY=1\n")
	write("huge", "")
	if err := os.Truncate(filepath.Join(source, "huge"), 1<<40); err != nil {
		t.Skipf("no sparse file of this size here: %v", err)
	}
	s := &Server{cfg: config.Config{StateDir: state}, projects: worktreeProjects(t, root), gitWrites: newGitWrites(), bus: eventbus.New()}
	var failed []WorktreeFailure
	s.SetWorktreeFailed(func(f WorktreeFailure) { failed = append(failed, f) })
	r := gin.New()
	r.POST("/projects", s.handleProjectCreate)
	create := func(branch string) *httptest.ResponseRecorder {
		form := url.Values{"create": {render.WorktreeChoice("app")}, "branch_mode": {"new"}, "new_branch": {branch}, "start": {"master"}}
		req := httptest.NewRequest(http.MethodPost, "/projects", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	script := func(content string) {
		t.Helper()
		if err := project.SavePostScript(s.postScriptPath(), content); err != nil {
			t.Fatal(err)
		}
	}
	stopWhen := func(branch, name string) (release func()) {
		t.Helper()
		go create(branch)
		path := filepath.Join(root, "app-"+branch, name)
		for range 5000 {
			if info, err := os.Stat(path); err == nil && info.Size() > 0 {
				return s.SettleWorktrees()
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("%s never came", path)
		return nil
	}

	write(project.WorktreeIncludeFile, ".env\nhuge\n")
	script("#!/bin/sh\ntouch ran\n")
	release := stopWhen("copying", "huge")
	if len(failed) != 1 || failed[0].Project != "app-copying" || failed[0].Files != "the cockpit stopped, 1 of 2 files copied" ||
		failed[0].PostScript == nil || failed[0].PostScript.Err != "not started, the cockpit stopped" {
		t.Fatalf("a stop while copying rang %+v", failed)
	}
	for name, want := range map[string]bool{".env": true, "huge": false, "ran": false} {
		if _, err := os.Stat(filepath.Join(root, "app-copying", name)); (err == nil) != want {
			t.Fatalf("%s stands: %v, want %v", name, err == nil, want)
		}
	}
	if rec := create("late"); rec.Code == http.StatusOK || !strings.Contains(rec.Body.String(), "cockpit is stopping") {
		t.Fatalf("a create of a stopping cockpit answered %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "app-late")); err == nil {
		t.Fatal("a stopping cockpit made a worktree")
	}
	release()

	failed = nil
	script("#!/bin/sh\necho 1 > ran\nexec sleep 3\n")
	write(project.WorktreeIncludeFile, ".env\n")
	stopWhen("script", "ran")()
	if len(failed) != 0 {
		t.Fatalf("a stop with every file copied rang %+v", failed)
	}
	if err := os.Remove(filepath.Join(source, project.WorktreeIncludeFile)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(source, project.WorktreeIncludeFile), 0o700); err != nil {
		t.Fatal(err)
	}
	stopWhen("both", "ran")()
	if len(failed) != 1 || failed[0].Files == "" || failed[0].PostScript != nil {
		t.Fatalf("a stop after files were missed rang %+v", failed)
	}
}
