package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/project"
)

func localTagsServer(t *testing.T) (*Server, *gin.Engine, *project.Repository, string, <-chan eventbus.Event) {
	t.Helper()
	projects, root := tagsFixture(t)
	s, _ := ownerPages(t, projects)
	s.createProject = NewProjectCreator(projects, s.bus)
	events, cancel := s.bus.Subscribe()
	t.Cleanup(cancel)
	r := gin.New()
	s.registerRoutes(r)
	return s, r, projects, root, events
}

func sendLocal(r *gin.Engine, method, path, contentType, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), localCallKey, true))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func drainEvents(events <-chan eventbus.Event) []string {
	var kinds []string
	for {
		select {
		case ev := <-events:
			kinds = append(kinds, ev.Type)
		default:
			return kinds
		}
	}
}

func TestProjectCreateWithTagsValidatesBeforeMkdir(t *testing.T) {
	_, r, projects, root, events := localTagsServer(t)

	// Invalid tag MUST fail before creating the directory on disk.
	rec := sendLocal(r, http.MethodPost, "/projects", "application/x-www-form-urlencoded",
		url.Values{"project_name": {"ghost"}, "tag": {"good", "bad name"}}.Encode())
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid tag answered %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "ghost")); !os.IsNotExist(err) {
		t.Fatalf("invalid tag left a directory behind: %v", err)
	}
	if states, err := projects.TagStates(); err != nil || len(states) != 0 {
		t.Fatalf("invalid tag created tags: %+v, %v", states, err)
	}
	if got := drainEvents(events); len(got) != 0 {
		t.Fatalf("refused create published events: %v", got)
	}

	// Blank tag refused before mkdir.
	rec = sendLocal(r, http.MethodPost, "/projects", "application/x-www-form-urlencoded",
		url.Values{"project_name": {"ghost2"}, "tag": {"   "}}.Encode())
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("blank tag answered %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "ghost2")); !os.IsNotExist(err) {
		t.Fatalf("blank tag left a directory behind: %v", err)
	}

	// Pre-create one tag to verify case insensitive reuse.
	if _, err := projects.CreateTag("Backend", "pink"); err != nil {
		t.Fatal(err)
	}
	drainEvents(events)

	// Valid create with tags creates directory, assigns tags, publishes projects event.
	rec = sendLocal(r, http.MethodPost, "/projects", "application/x-www-form-urlencoded",
		url.Values{"project_name": {"alpha"}, "tag": {"backend", "fresh"}}.Encode())
	if rec.Code != http.StatusOK {
		t.Fatalf("valid create answered %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Name string    `json:"name"`
		Path string    `json:"path"`
		Tags []tagView `json:"tags"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if created.Name != "alpha" || len(created.Tags) != 2 || created.Tags[0].Name != "Backend" || created.Tags[0].Color != "pink" || created.Tags[1].Name != "fresh" {
		t.Fatalf("unexpected answer: %+v", created)
	}
	if evs := drainEvents(events); !slices.Contains(evs, "projects") {
		t.Fatalf("create did not publish projects event: %v", evs)
	}

	// Existing non-empty project refused without modifying its tags or creating new tags.
	if err := os.WriteFile(filepath.Join(root, "alpha", "keep.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec = sendLocal(r, http.MethodPost, "/projects", "application/x-www-form-urlencoded",
		url.Values{"project_name": {"alpha"}, "tag": {"unused-new"}}.Encode())
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("duplicate project answered %d %s", rec.Code, rec.Body.String())
	}
	states, err := projects.TagStates()
	if err != nil || len(states) != 2 {
		t.Fatalf("duplicate project created tags: %+v, %v", states, err)
	}
}

func TestAssistantTagRoutesCRUDAndGuards(t *testing.T) {
	_, r, projects, _, events := localTagsServer(t)

	// Empty list.
	rec := sendLocal(r, http.MethodGet, settingsTagsPath, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("empty list answered %d %s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Tags []tagStateView `json:"tags"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil || len(listed.Tags) != 0 {
		t.Fatalf("empty list = %s, %v", rec.Body.String(), err)
	}

	// project-tag-new without color and with color.
	rec = sendLocal(r, http.MethodPost, settingsTagsNewPath, "application/json", `{"name":"go"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("project-tag-new go answered %d %s", rec.Code, rec.Body.String())
	}
	if !slices.Contains(drainEvents(events), "projects") {
		t.Fatal("project-tag-new did not publish projects event")
	}
	rec = sendLocal(r, http.MethodPost, settingsTagsNewPath, "application/json", `{"name":"golang","color":"teal"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("project-tag-new golang answered %d %s", rec.Code, rec.Body.String())
	}
	drainEvents(events)

	// Duplicate refused with 409.
	rec = sendLocal(r, http.MethodPost, settingsTagsNewPath, "application/json", `{"name":"GO"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate project-tag-new answered %d %s", rec.Code, rec.Body.String())
	}

	// project-tag-set replace, patch, clear, and worktree refusal.
	rec = sendLocal(r, http.MethodPost, "/projects/main/tags/set", "application/json", `{"tags":["GO","api"]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("project-tag-set replace answered %d %s", rec.Code, rec.Body.String())
	}
	if !slices.Contains(drainEvents(events), "projects") {
		t.Fatal("project-tag-set did not publish projects event")
	}
	if got := shownTags(tagsOf(t, projects, "main")); len(got) != 2 || !strings.HasPrefix(got[0], "api:") || !strings.HasPrefix(got[1], "go:") {
		t.Fatalf("main tags = %v", got)
	}

	rec = sendLocal(r, http.MethodPost, "/projects/main/tags/set", "application/json", `{"add":["web"],"remove":["API"]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("project-tag-set patch answered %d %s", rec.Code, rec.Body.String())
	}
	if !slices.Contains(drainEvents(events), "projects") {
		t.Fatal("project-tag-set patch did not publish projects event")
	}
	if got := shownTags(tagsOf(t, projects, "main")); len(got) != 2 || !strings.HasPrefix(got[0], "go:") || !strings.HasPrefix(got[1], "web:") {
		t.Fatalf("main tags after patch = %v", got)
	}

	// Worktree refused.
	rec = sendLocal(r, http.MethodPost, "/projects/feature/tags/set", "application/json", `{"tags":["go"]}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "worktree") {
		t.Fatalf("worktree set answered %d %s", rec.Code, rec.Body.String())
	}

	// project-tag-edit: case only rename allowed, rename onto another existing tag refused with 409 pointing to project-tag-merge.
	rec = sendLocal(r, http.MethodPost, settingsTagsEditPath, "application/json", `{"tag":"go","name":"Go","color":"pink"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("project-tag-edit case+color answered %d %s", rec.Code, rec.Body.String())
	}
	if !slices.Contains(drainEvents(events), "projects") {
		t.Fatal("project-tag-edit did not publish projects event")
	}
	rec = sendLocal(r, http.MethodPost, settingsTagsEditPath, "application/json", `{"tag":"golang","name":"go"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "project-tag-merge") {
		t.Fatalf("project-tag-edit merge attempt answered %d %s", rec.Code, rec.Body.String())
	}
	if got := drainEvents(events); len(got) != 0 {
		t.Fatalf("refused project-tag-edit published events: %v", got)
	}

	// No-op edit publishes no event.
	rec = sendLocal(r, http.MethodPost, settingsTagsEditPath, "application/json", `{"tag":"Go","name":"Go","color":"pink"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"changed":false`) {
		t.Fatalf("noop project-tag-edit answered %d %s", rec.Code, rec.Body.String())
	}
	if got := drainEvents(events); len(got) != 0 {
		t.Fatalf("noop project-tag-edit published events: %v", got)
	}

	// project-tag-list shows canonical order with projects.
	rec = sendLocal(r, http.MethodGet, settingsTagsPath, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("project-tag-list answered %d %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listed.Tags) != 4 || listed.Tags[0].Name != "api" || len(listed.Tags[0].Projects) != 0 ||
		listed.Tags[1].Name != "Go" || listed.Tags[1].Color != "pink" || !slices.Equal(listed.Tags[1].Projects, []string{"main"}) {
		t.Fatalf("unexpected list: %+v", listed.Tags)
	}

	// Clear tags on main.
	rec = sendLocal(r, http.MethodPost, "/projects/main/tags/set", "application/json", `{"clear":true}`)
	if rec.Code != http.StatusOK || len(tagsOf(t, projects, "main")) != 0 {
		t.Fatalf("clear answered %d %s", rec.Code, rec.Body.String())
	}

	// Local socket CANNOT bypass tag guards via POST /settings/projects/tags.
	rec = sendLocal(r, http.MethodPost, settingsTagsPath, "application/x-www-form-urlencoded", "new-name=sneaky")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("local POST /settings/projects/tags answered %d %s", rec.Code, rec.Body.String())
	}
}

func TestAssistantTagRoutesRefuseBadJSONAndOversizedBodies(t *testing.T) {
	_, r, _, _, _ := localTagsServer(t)
	huge := `{"name":"` + strings.Repeat("a", maxTagJSONBody+100) + `"}`
	for _, tc := range []struct {
		path string
		body string
	}{
		{settingsTagsNewPath, ""},
		{settingsTagsNewPath, "{bad"},
		{settingsTagsNewPath, `{"name":"a"}{"name":"b"}`},
		{settingsTagsNewPath, huge},
		{settingsTagsEditPath, `{"tag":"go"}`},
		{settingsTagsEditPath, `{"tag":"missing","name":"x"}`},
		{"/projects/main/tags/set", `{}`},
		{"/projects/main/tags/set", `{"clear":true,"tags":["a"]}`},
		{"/projects/main/tags/set", `{"tags":["a"],"add":["b"]}`},
		{"/projects/missing/tags/set", `{"tags":["a"]}`},
	} {
		rec := sendLocal(r, http.MethodPost, tc.path, "application/json", tc.body)
		if rec.Code < 400 || rec.Code >= 500 {
			t.Errorf("POST %s %q answered %d %s, want 4xx", tc.path, tc.body[:min(len(tc.body), 40)], rec.Code, rec.Body.String())
		}
	}
}
