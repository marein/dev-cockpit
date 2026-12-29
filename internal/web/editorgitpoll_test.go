package web

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
)

// A change that comes and goes between two rounds of the poller leaves nothing
// for them to find. A page that read it meanwhile still hears that git moved,
// and hears nothing more once it read again.
func TestAPageHearsOfAChangeTakenBackBetweenTwoRounds(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"changes", "compare", "aside"} {
		worktreeSourceRepo(t, root, name)
	}
	s, raw := ownerPages(t, worktreeProjects(t, root))
	s.settings.Set(editorGitPollSecondsKey, "1")
	inst, err := s.assistants.Create("claude")
	if err != nil {
		t.Fatal(err)
	}
	assistant.NewJobs(assistant.NewStore(s.cfg.StateDir)).Of(inst.ID).Save(assistant.Job{Terminal: "t", Project: "aside", CoderID: "claude", DoneWhen: "x", State: assistant.JobSteering, CreatedAt: time.Now().UTC()})
	reads := map[string]string{
		"changes": "/projects/changes/editor/git/changes",
		"compare": "/projects/compare/editor/git/compare?worktree=1",
		"aside":   assistantProjectViewPath + "?assistant=" + inst.ID + "&project=aside&section=changes",
	}
	read := func() {
		t.Helper()
		for _, path := range reads {
			if rec := raw(http.MethodGet, path, "", ""); rec.Code != http.StatusOK {
				t.Fatalf("%s answered %d: %s", path, rec.Code, rec.Body)
			}
		}
	}
	events, stop := s.bus.Subscribe()
	defer stop()
	// heard answers which projects were signalled, within during or, given all,
	// as soon as every one was.
	heard := func(during time.Duration, all bool) map[string]bool {
		got := map[string]bool{}
		for end := time.After(during); !all || len(got) < len(reads); {
			select {
			case ev := <-events:
				if data, ok := ev.Data.(map[string]any); ok && ev.Type == "git" {
					got[data["project"].(string)] = true
				}
			case <-end:
				return got
			}
		}
		return got
	}

	read()
	for _, p := range s.projects.List() {
		s.watchProjectGit(p, s.editorSettings())
		t.Cleanup(func() { s.gitWatchers.release(p.Name) })
	}
	if got := heard(2500*time.Millisecond, false); len(got) != 0 {
		t.Fatalf("nothing moved, yet the pages heard %v", got)
	}
	for _, p := range s.projects.List() {
		if err := os.WriteFile(filepath.Join(p.Path, "loose.txt"), []byte("one\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read()
	for _, p := range s.projects.List() {
		if err := os.Remove(filepath.Join(p.Path, "loose.txt")); err != nil {
			t.Fatal(err)
		}
	}
	if got := heard(15*time.Second, true); len(got) != len(reads) {
		t.Fatalf("of the pages that read the change only these heard of it: %v", got)
	}
	heard(2500*time.Millisecond, false)
	read()
	if again := heard(2500*time.Millisecond, false); len(again) != 0 {
		t.Fatalf("the pages read again, yet they heard %v", again)
	}
}
