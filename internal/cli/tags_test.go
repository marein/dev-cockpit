package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestProjectNewPassesRepeatableTags(t *testing.T) {
	var gotPath string
	var gotForm url.Values
	dir := cockpit(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotPath = r.URL.Path
		gotForm, _ = url.ParseQuery(string(body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"demo","path":"/projects/demo","tags":[{"id":"t1","name":"api","color":"blue"},{"id":"t2","name":"web","color":"orange"}]}`))
	})

	var out strings.Builder
	cmd := newProjectCommand(&inspectOptions{stateDir: dir})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"demo", "--tag", "api", "--tag", "web"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("project-new --tag: %v", err)
	}
	if gotPath != "/projects" || gotForm.Get("project_name") != "demo" || !slices.Equal(gotForm["tag"], []string{"api", "web"}) {
		t.Fatalf("unexpected request %q %v", gotPath, gotForm)
	}
	want := "project demo created at /projects/demo, tagged api (blue), web (orange)\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

func TestProjectTagSetModesAndConflicts(t *testing.T) {
	var paths []string
	var payloads []map[string]any
	dir := cockpit(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		paths = append(paths, r.URL.Path)
		payloads = append(payloads, body)
		w.Header().Set("Content-Type", "application/json")
		if clear, _ := body["clear"].(bool); clear {
			_, _ = w.Write([]byte(`{"project":"demo","tags":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{"project":"demo","tags":[{"id":"t1","name":"api","color":"blue"}]}`))
	})

	run := func(args ...string) (string, error) {
		var out strings.Builder
		cmd := newProjectTagSetCommand(&inspectOptions{stateDir: dir})
		cmd.SetOut(&out)
		cmd.SetErr(io.Discard)
		cmd.SilenceUsage = true
		cmd.SetArgs(args)
		err := cmd.Execute()
		return out.String(), err
	}

	// Replace mode.
	out, err := run("demo", "api")
	if err != nil || out != "tags of demo: api (blue)\n" {
		t.Fatalf("replace = %q, %v", out, err)
	}
	// Patch mode.
	out, err = run("demo", "--add", "api", "--remove", "old")
	if err != nil || out != "tags of demo: api (blue)\n" {
		t.Fatalf("patch = %q, %v", out, err)
	}
	// Clear mode.
	out, err = run("demo", "--clear")
	if err != nil || out != "demo has no tags\n" {
		t.Fatalf("clear = %q, %v", out, err)
	}
	if len(paths) != 3 || paths[0] != "/projects/demo/tags/set" {
		t.Fatalf("paths = %v", paths)
	}
	if _, ok := payloads[0]["tags"]; !ok {
		t.Fatalf("replace payload = %v", payloads[0])
	}
	if _, ok := payloads[1]["add"]; !ok {
		t.Fatalf("patch payload = %v", payloads[1])
	}
	if clear, _ := payloads[2]["clear"].(bool); !clear {
		t.Fatalf("clear payload = %v", payloads[2])
	}

	// Invalid flag combinations refused before dialing.
	for _, bad := range [][]string{
		{"demo"},
		{"demo", "api", "--clear"},
		{"demo", "--add", "api", "--clear"},
		{"demo", "api", "--add", "web"},
	} {
		if _, err := run(bad...); err == nil {
			t.Fatalf("expected error for %v", bad)
		}
	}
}

func TestProjectTagListFormatsEmptyAndPopulated(t *testing.T) {
	answer := `{"tags":[]}`
	var gotPath string
	dir := cockpit(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.Method + " " + r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(answer))
	})

	var out strings.Builder
	if err := runProjectTagList(&out, inspectOptions{stateDir: dir}); err != nil {
		t.Fatalf("empty project-tag-list: %v", err)
	}
	if gotPath != "GET /settings/projects/tags" || out.String() != "Tags (0)\n  none\n" {
		t.Fatalf("empty = %q %q", gotPath, out.String())
	}

	answer = `{"tags":[{"id":"t1","name":"api","color":"blue","projects":["alpha","beta"]},{"id":"t2","name":"orphan","color":"orange","projects":[]}]}`
	out.Reset()
	if err := runProjectTagList(&out, inspectOptions{stateDir: dir}); err != nil {
		t.Fatalf("populated project-tag-list: %v", err)
	}
	want := "Tags (2)\n  api (blue)  alpha, beta\n  orphan (orange)  none\n"
	if out.String() != want {
		t.Fatalf("populated = %q, want %q", out.String(), want)
	}
}

func TestProjectTagNewAndEditCommands(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	reply := `{"tag":{"id":"t1","name":"api","color":"teal"}}`
	dir := cockpit(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.Method + " " + r.URL.Path
		gotBody = nil
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(reply))
	})

	var out strings.Builder
	cmd := newProjectTagNewCommand(&inspectOptions{stateDir: dir})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"api", "--color", "teal"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("project-tag-new: %v", err)
	}
	if gotPath != "POST /settings/projects/tags/new" || gotBody["name"] != "api" || gotBody["color"] != "teal" {
		t.Fatalf("project-tag-new request = %q %v", gotPath, gotBody)
	}
	if out.String() != "tag api created (teal)\n" {
		t.Fatalf("project-tag-new output = %q", out.String())
	}

	// Empty --color flag refused before dialing.
	cmd = newProjectTagNewCommand(&inspectOptions{stateDir: dir})
	cmd.SetErr(io.Discard)
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"api", "--color", ""})
	if err := cmd.Execute(); err == nil {
		t.Fatal("empty --color accepted")
	}

	// project-tag-edit rename + recolor.
	reply = `{"before":{"id":"t1","name":"go","color":"blue"},"tag":{"id":"t1","name":"Go","color":"pink"},"changed":true}`
	out.Reset()
	cmd = newProjectTagEditCommand(&inspectOptions{stateDir: dir})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"go", "--name", "Go", "--color", "pink"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("project-tag-edit: %v", err)
	}
	if gotPath != "POST /settings/projects/tags/edit" || gotBody["tag"] != "go" || gotBody["name"] != "Go" || gotBody["color"] != "pink" {
		t.Fatalf("project-tag-edit request = %q %v", gotPath, gotBody)
	}
	if out.String() != "tag go renamed to Go and recolored to pink\n" {
		t.Fatalf("project-tag-edit output = %q", out.String())
	}

	// project-tag-edit unchanged.
	reply = `{"before":{"id":"t1","name":"Go","color":"pink"},"tag":{"id":"t1","name":"Go","color":"pink"},"changed":false}`
	out.Reset()
	cmd = newProjectTagEditCommand(&inspectOptions{stateDir: dir})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"Go", "--color", "pink"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("project-tag-edit unchanged: %v", err)
	}
	if out.String() != "tag Go (pink) unchanged\n" {
		t.Fatalf("project-tag-edit unchanged output = %q", out.String())
	}

	// project-tag-edit without flags refused before dialing.
	cmd = newProjectTagEditCommand(&inspectOptions{stateDir: dir})
	cmd.SetErr(io.Discard)
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"Go"})
	if err := cmd.Execute(); err == nil {
		t.Fatal("project-tag-edit without flags accepted")
	}
}

func TestProjectTagDeleteCommand(t *testing.T) {
	var gotPath string
	var gotForm url.Values
	reply := `{"pending":true,"what":"Delete 2 tags"}`
	dir := cockpit(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotPath = r.Method + " " + r.URL.Path
		gotForm, _ = url.ParseQuery(string(body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(reply))
	})

	var out strings.Builder
	cmd := newProjectTagDeleteCommand(&inspectOptions{stateDir: dir})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"api", "orphan"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("project-tag-delete pending: %v", err)
	}
	if gotPath != "POST /settings/projects/tags/delete" || !slices.Equal(gotForm["tag"], []string{"api", "orphan"}) {
		t.Fatalf("project-tag-delete request = %q %v", gotPath, gotForm)
	}
	if !strings.Contains(out.String(), "Delete 2 tags waits for the user's approval.") {
		t.Fatalf("project-tag-delete pending output = %q", out.String())
	}

	// Approval switch off prints each deleted tag outcome.
	reply = `{"results":[{"name":"tag api","deleted":"Tag api (blue) is deleted and removed from demo."}]}`
	out.Reset()
	cmd = newProjectTagDeleteCommand(&inspectOptions{stateDir: dir})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"api"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("project-tag-delete immediate: %v", err)
	}
	if out.String() != "Tag api (blue) is deleted and removed from demo.\n" {
		t.Fatalf("project-tag-delete immediate output = %q", out.String())
	}
}

func TestProjectTagMergeCommand(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	reply := `{"pending":true,"what":"Merge tag old into new"}`
	dir := cockpit(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.Method + " " + r.URL.Path
		gotBody = nil
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(reply))
	})

	run := func(args ...string) (string, error) {
		var out strings.Builder
		cmd := newProjectTagMergeCommand(&inspectOptions{stateDir: dir})
		cmd.SetOut(&out)
		cmd.SetErr(io.Discard)
		cmd.SilenceUsage = true
		cmd.SetArgs(args)
		err := cmd.Execute()
		return out.String(), err
	}

	// Two positional args form: project-tag-merge <from> <into>.
	out, err := run("old", "new")
	if err != nil || !strings.Contains(out, "Merge tag old into new waits for the user's approval.") {
		t.Fatalf("positional merge = %q, %v", out, err)
	}
	if gotPath != "POST /settings/projects/tags/merge" || gotBody["into"] != "new" {
		t.Fatalf("positional request = %q %v", gotPath, gotBody)
	}

	// Multi-source --into form with immediate execution (approval off).
	reply = `{"merged":"Tags a, b are merged into target (teal) on demo."}`
	out, err = run("a", "b", "--into", "target")
	if err != nil || out != "Tags a, b are merged into target (teal) on demo.\n" {
		t.Fatalf("multi merge = %q, %v", out, err)
	}
	rawFrom, _ := gotBody["from"].([]any)
	if len(rawFrom) != 2 || rawFrom[0] != "a" || rawFrom[1] != "b" || gotBody["into"] != "target" {
		t.Fatalf("multi request body = %v", gotBody)
	}

	// Invalid arg combinations refused before dialing.
	for _, bad := range [][]string{
		{"only-one"},
		{"a", "b", "c"},
		{"a", "--into", ""},
	} {
		if _, err := run(bad...); err == nil {
			t.Fatalf("expected error for %v", bad)
		}
	}
}
