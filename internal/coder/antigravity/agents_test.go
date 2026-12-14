package antigravity

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeAgentFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The list is what `agy agents` lists (verified on 1.5.30): <name>.md and
// <name>/agent.md, by the name in the front matter, and nothing without a
// name or a description, nothing deeper.
func TestTheAgentsAreTheOnesAgyLoads(t *testing.T) {
	dir := t.TempDir()
	writeAgentFile(t, filepath.Join(dir, "flat-agent.md"), "---\nname: flat-agent\ndescription: Flat one.\n---\nBody.\n")
	writeAgentFile(t, filepath.Join(dir, "dir-agent", "agent.md"), "---\nname: dir-agent\ndescription: Dir one.\n---\nBody.\n")
	writeAgentFile(t, filepath.Join(dir, "file-name.md"), "---\nname: renamed-inside\ndescription: Name differs.\n---\nBody.\n")
	writeAgentFile(t, filepath.Join(dir, "no-desc.md"), "---\nname: no-desc\n---\nBody.\n")
	writeAgentFile(t, filepath.Join(dir, "nameless.md"), "---\ndescription: No name.\n---\nBody.\n")
	writeAgentFile(t, filepath.Join(dir, "plain.md"), "No front matter.\n")
	writeAgentFile(t, filepath.Join(dir, "deep", "deeper", "agent.md"), "---\nname: deep\ndescription: Too deep.\n---\nBody.\n")
	r := agentRepository{dir: dir}
	var ids []string
	for _, agent := range r.List() {
		ids = append(ids, agent.ID)
	}
	if strings.Join(ids, ",") != "dir-agent,flat-agent,renamed-inside" {
		t.Fatalf("agents = %v", ids)
	}
	if _, err := r.ValidateSelected("renamed-inside"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ValidateSelected("file-name"); err == nil {
		t.Fatal("an agent agy does not know by that name was taken")
	}
}

// An edit keeps the file it found and every other front matter key; a new
// agent lands in <name>.md.
func TestAnEditKeepsTheFileAndItsSettings(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "reviewer", "agent.md")
	writeAgentFile(t, nested, "---\nname: reviewer\ndescription: Old.\nmodel: gemini-4-neon-high\ntools: [read_file]\n---\nOld body.\n")
	r := agentRepository{dir: dir}
	saved, err := r.Save("reviewer", "reviewer", "New.", "New body.\r\nLine two.")
	if err != nil {
		t.Fatal(err)
	}
	if saved.Created || saved.Saved.Path != nested {
		t.Fatalf("saved = %+v", saved)
	}
	data, _ := os.ReadFile(nested)
	want := "---\nname: reviewer\ndescription: New.\nmodel: gemini-4-neon-high\ntools: [read_file]\n---\n\nNew body.\nLine two.\n"
	if string(data) != want {
		t.Fatalf("file =\n%s\nwant\n%s", data, want)
	}
	created, err := r.Save("", "Fresh One", "true", "Do it.")
	if err != nil {
		t.Fatal(err)
	}
	if !created.Created || created.Saved.Path != filepath.Join(dir, "fresh-one.md") || created.Saved.Description != "true" {
		t.Fatalf("created = %+v", created)
	}
	if data, _ := os.ReadFile(created.Saved.Path); !strings.Contains(string(data), "description: \"true\"") {
		t.Fatalf("a description that reads as a boolean was not kept a string:\n%s", data)
	}
	if _, err := r.Save("", "reviewer", "Twin.", "Body."); err == nil {
		t.Fatal("a second agent of the same name was saved")
	}
}

// An agent saved without tools gets the ones agy's default agent has, since
// agy gives an agent without the key almost none (verified on 1.5.30); a
// list the user wrote stays.
func TestAnAgentWithoutToolsGetsTheDefaultAgentsTools(t *testing.T) {
	dir := t.TempDir()
	r := agentRepository{dir: dir}
	saved, err := r.Save("", "builder", "Builds.", "Build it.")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(saved.Saved.Path)
	want := "---\nname: builder\ndescription: Builds.\ntools:\n    - " + strings.Join(defaultAgentTools, "\n    - ") + "\n---\n\nBuild it.\n"
	if string(data) != want {
		t.Fatalf("file =\n%s\nwant\n%s", data, want)
	}
	if len(defaultAgentTools) != 15 {
		t.Fatalf("%d tools", len(defaultAgentTools))
	}
	writeAgentFile(t, filepath.Join(dir, "old.md"), "---\nname: old\ndescription: D.\nmodel: gemini-4-neon-high\n---\nB.\n")
	if _, err := r.Save("old", "old", "D.", "B."); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(filepath.Join(dir, "old.md"))
	if !strings.HasPrefix(string(data), "---\nname: old\ndescription: D.\nmodel: gemini-4-neon-high\ntools:\n    - run_command\n") {
		t.Fatalf("an edit without tools reads\n%s", data)
	}
	if _, err := r.Save("old", "old", "D.", "B2."); err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadFile(filepath.Join(dir, "old.md"))
	if strings.Count(string(again), "tools:") != 1 {
		t.Fatalf("a second save wrote the tools twice:\n%s", again)
	}
}

// A rename moves the agent into <name>.md and takes an <name>/agent.md
// folder away once it is empty; a delete does the same.
func TestARenameAndADeleteLeaveNoFolderBehind(t *testing.T) {
	dir := t.TempDir()
	writeAgentFile(t, filepath.Join(dir, "old", "agent.md"), "---\nname: old\ndescription: D.\n---\nB.\n")
	writeAgentFile(t, filepath.Join(dir, "kept", "agent.md"), "---\nname: kept\ndescription: D.\n---\nB.\n")
	writeAgentFile(t, filepath.Join(dir, "kept", "notes.txt"), "mine")
	r := agentRepository{dir: dir}
	saved, err := r.Save("old", "new", "D.", "B.")
	if err != nil {
		t.Fatal(err)
	}
	if saved.Saved.Path != filepath.Join(dir, "new.md") {
		t.Fatalf("saved = %+v", saved)
	}
	if _, err := os.Stat(filepath.Join(dir, "old")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the old folder stayed: %v", err)
	}
	if _, err := r.Delete("kept"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "kept", "notes.txt")); err != nil {
		t.Fatalf("a file beside the agent went: %v", err)
	}
	if _, err := r.Delete("new"); err != nil {
		t.Fatal(err)
	}
	if len(r.List()) != 0 {
		t.Fatalf("agents left: %+v", r.List())
	}
}
