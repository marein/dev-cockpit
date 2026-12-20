package antigravity

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/coder"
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
	writeAgentFile(t, nested, "---\nname: reviewer\ndescription: Old.\ncolor: red\ntools: [read_file]\n---\nOld body.\n")
	r := agentRepository{dir: dir}
	saved, err := r.Save("reviewer", "reviewer", "New.", "New body.\r\nLine two.", coder.Fields{Tools: []coder.Tool{{Name: "read_file", On: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Created || saved.Saved.Path != nested {
		t.Fatalf("saved = %+v", saved)
	}
	data, _ := os.ReadFile(nested)
	want := "---\nname: reviewer\ndescription: New.\ncolor: red\ntools: [read_file]\n---\n\nNew body.\nLine two.\n"
	if string(data) != want {
		t.Fatalf("file =\n%s\nwant\n%s", data, want)
	}
	created, err := r.Save("", "Fresh One", "true", "Do it.", coder.Fields{})
	if err != nil {
		t.Fatal(err)
	}
	if !created.Created || created.Saved.Path != filepath.Join(dir, "fresh-one.md") || created.Saved.Description != "true" {
		t.Fatalf("created = %+v", created)
	}
	if data, _ := os.ReadFile(created.Saved.Path); !strings.Contains(string(data), "description: \"true\"") {
		t.Fatalf("a description that reads as a boolean was not kept a string:\n%s", data)
	}
	if _, err := r.Save("", "reviewer", "Twin.", "Body.", coder.Fields{}); err == nil {
		t.Fatal("a second agent of the same name was saved")
	}
}

// An empty list is written as [], which agy loads (verified on 1.6.1), so the
// editor tells it from a file that names no tools.
func TestAnEmptyToolListIsWrittenAsGiven(t *testing.T) {
	dir := t.TempDir()
	r := agentRepository{dir: dir}
	saved, err := r.Save("", "builder", "Builds.", "Build it.", coder.Fields{})
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(saved.Saved.Path); string(data) != "---\nname: builder\ndescription: Builds.\ntools: []\n---\n\nBuild it.\n" {
		t.Fatalf("file =\n%s", data)
	}
	if saved.Saved.Tools == nil || len(saved.Saved.Tools) != 0 {
		t.Fatalf("an empty list read back as %#v", saved.Saved.Tools)
	}
	path := filepath.Join(dir, "old.md")
	writeAgentFile(t, path, "---\nname: old\ndescription: D.\ncolor: red\n---\nB.\n")
	for _, body := range []string{"B.", "B2."} {
		if _, err := r.Save("old", "old", "D.", body, coder.Fields{}); err != nil {
			t.Fatal(err)
		}
	}
	if data, _ := os.ReadFile(path); !strings.HasPrefix(string(data), "---\nname: old\ndescription: D.\ncolor: red\ntools: []\n---\n") {
		t.Fatalf("a file without tools reads after two saves\n%s", data)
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
	saved, err := r.Save("old", "new", "D.", "B.", coder.Fields{})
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

// agy reads its tools as a YAML list. A save writes the list the user wrote
// and every other key stays.
func TestTheToolsOfAnAgent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "reviewer.md")
	writeAgentFile(t, path, "---\nname: reviewer\ndescription: D.\n# keep\ntools: [read_file]\nmodel: flash\ncolor: red\n---\nB.\n")
	r := agentRepository{dir: dir}
	agent, _ := r.Find("reviewer")
	if len(agent.Tools) != 1 || agent.Tools[0] != (coder.Tool{Name: "read_file", On: true}) {
		t.Fatalf("fields = %+v", agent.Fields)
	}
	fields := coder.Fields{Tools: []coder.Tool{{Name: "read_file", On: true}, {Name: "run_command"}}, Model: "flash"}
	if _, err := r.Save("reviewer", "reviewer", "D.", "B.", fields); err != nil {
		t.Fatal(err)
	}
	want := "---\nname: reviewer\ndescription: D.\n# keep\ntools:\n    - read_file\n    - run_command\nmodel: flash\ncolor: red\n---\nB.\n"
	if got, _ := os.ReadFile(path); string(got) != want {
		t.Fatalf("file =\n%s\nwant\n%s", got, want)
	}
}

// agy loads an agent whose model is empty, inherit, flash_lite, flash or pro
// and leaves out one with a name `agy models` lists (verified on 1.6.1).
func TestTheModelOfAnAgent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "scout.md")
	file := "---\nname: scout\ndescription: D.\n# keep\ntools: [read_file]\ncolor: red\n---\nB.\n"
	writeAgentFile(t, path, file)
	r := agentRepository{dir: dir}
	tools := []coder.Tool{{Name: "read_file", On: true}}
	for _, model := range []string{"inherit", "flash_lite", "pro", "flash"} {
		saved, err := r.Save("scout", "scout", "D.", "B.", coder.Fields{Tools: tools, Model: model})
		if err != nil {
			t.Fatalf("%s: %v", model, err)
		}
		if saved.Saved.Model != model {
			t.Fatalf("%s read back as %q", model, saved.Saved.Model)
		}
	}
	want := "---\nname: scout\ndescription: D.\n# keep\ntools: [read_file]\ncolor: red\nmodel: flash\n---\nB.\n"
	if got, _ := os.ReadFile(path); string(got) != want {
		t.Fatalf("file =\n%s\nwant\n%s", got, want)
	}
	_, err := r.Save("scout", "scout", "D.", "B.", coder.Fields{Tools: tools, Model: "gemini-4-carbon-low"})
	if err == nil || err.Error() != "A model is inherit, flash_lite, flash or pro." {
		t.Fatalf("a model agy leaves the agent out for answered %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != want {
		t.Fatalf("a refused model was written:\n%s", got)
	}
	if _, err := r.Save("scout", "scout", "D.", "B.", coder.Fields{Tools: tools}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != file {
		t.Fatalf("an empty model left\n%s", got)
	}
}
