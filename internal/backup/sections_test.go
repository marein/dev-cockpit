package backup

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The project tags with their colors and the bases picked for the
// projects' branches are keyed by project name, so they travel with the
// projects they name, each under a source of its own.
func TestTheProjectTagsAndPickedBasesTravelWithTheProjects(t *testing.T) {
	src, dirs := testService(t)
	seedSource(t, dirs)
	files := map[string]string{
		"project-tags.json":  `{"projects":{"demo":["backend"]},"colors":{"backend":"teal"}}`,
		"compare-bases.json": `{"projects":{"demo":{"feature":{"base":"develop","at":"2026-12-08T08:00:00Z"}}}}`,
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dirs.state, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var buf bytes.Buffer
	if err := src.Export(&buf, []string{"projects"}); err != nil {
		t.Fatalf("export: %v", err)
	}
	names := archiveNames(t, buf.Bytes())
	dst, dstDirs := testService(t)
	id, err := dst.SavePending(encrypted(t, buf.Bytes()), "test-pw")
	if err != nil {
		t.Fatalf("save pending: %v", err)
	}
	if _, err := dst.Apply(id, []string{"projects"}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	for name, want := range files {
		if !slices.Contains(names, "data/projects/"+name) {
			t.Fatalf("%s did not travel: %v", name, names)
		}
		if data, err := os.ReadFile(filepath.Join(dstDirs.state, name)); err != nil || string(data) != want {
			t.Fatalf("%s was not restored: %q, %v", name, data, err)
		}
	}
}

// The project comments stand in the line comments' file of their project,
// so they travel with the projects the way the line comments do.
func TestTheProjectCommentsTravelWithTheLineComments(t *testing.T) {
	src, dirs := testService(t)
	seedSource(t, dirs)
	const comments = `[{"id":"pc1","project":true,"path":"","line":0,"text":"rename","updatedAt":"2026-11-02T08:00:00Z"},{"id":"lc1","path":"a.txt","line":1,"text":"fix","updatedAt":"2026-11-02T08:00:00Z"}]`
	file := filepath.Join("line-comments", "demo.json")
	if err := os.MkdirAll(filepath.Join(dirs.state, "line-comments"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirs.state, file), []byte(comments), 0o644); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := src.Export(&buf, []string{"projects"}); err != nil {
		t.Fatalf("export: %v", err)
	}
	dst, dstDirs := testService(t)
	id, err := dst.SavePending(encrypted(t, buf.Bytes()), "test-pw")
	if err != nil {
		t.Fatalf("save pending: %v", err)
	}
	if _, err := dst.Apply(id, []string{"projects"}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(dstDirs.state, file)); err != nil || string(data) != comments {
		t.Fatalf("the comments were not restored: %q, %v", data, err)
	}
}

// The forge hosts the user added and the projects' bindings travel in a
// section of their own, never with the settings, and whoever listens hears
// the sections an import wrote into once all of it is on disk.
func TestTheForgeHostsTravelInTheForgesSection(t *testing.T) {
	src, dirs := testService(t)
	seedSource(t, dirs)
	const hosts = `{"hosts":[{"id":"a1","kind":"gitlab","webURL":"https://git.example.com","aliases":["gl"]}]}`
	const bindings = `{"projects":{"app":{"how":"hand","host":"a1","path":"team/app"},"lab":{"how":"off"}}}`
	if err := os.MkdirAll(filepath.Join(dirs.state, "forge"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirs.state, "forge", "hosts.json"), []byte(hosts), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirs.state, "forge", "bindings.json"), []byte(bindings), 0o600); err != nil {
		t.Fatal(err)
	}
	if sec := src.section("forges"); sec == nil || sec.Group != "Cockpit" {
		t.Fatalf("the section %+v", sec)
	}

	var settings bytes.Buffer
	if err := src.Export(&settings, []string{"settings"}); err != nil {
		t.Fatalf("export: %v", err)
	}
	if names := archiveNames(t, settings.Bytes()); slices.ContainsFunc(names, func(n string) bool { return strings.Contains(n, "forge") }) {
		t.Fatalf("the settings carry the forges: %v", names)
	}
	var buf bytes.Buffer
	if err := src.Export(&buf, []string{"forges", "settings", "projects"}); err != nil {
		t.Fatalf("export: %v", err)
	}
	if names := archiveNames(t, buf.Bytes()); !slices.Contains(names, "data/forges/hosts.json") || !slices.Contains(names, "data/forges/bindings.json") {
		t.Fatalf("the hosts and their bindings did not travel: %v", names)
	}

	dst, dstDirs := testService(t)
	var heard [][]string
	dst.SetRestored(func(sections []string) {
		if _, err := os.Stat(filepath.Join(dstDirs.projects, "demo", "readme.md")); err != nil {
			t.Errorf("heard before the projects were on disk: %v", err)
		}
		heard = append(heard, sections)
	})
	id, err := dst.SavePending(encrypted(t, buf.Bytes()), "test-pw")
	if err != nil {
		t.Fatalf("save pending: %v", err)
	}
	if _, err := dst.Apply(id, []string{"forges", "projects"}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(heard) != 1 || strings.Join(heard[0], " ") != "forges projects" {
		t.Fatalf("heard %v", heard)
	}
	if data, err := os.ReadFile(filepath.Join(dstDirs.state, "forge", "hosts.json")); err != nil || string(data) != hosts {
		t.Fatalf("the hosts were not restored: %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(dstDirs.state, "forge", "bindings.json")); err != nil || string(data) != bindings {
		t.Fatalf("the bindings were not restored: %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(dstDirs.state, "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("a section not picked was restored: %v", err)
	}
}

// The forge tokens travel in a section of their own in the Host group, never
// with the settings, and come back readable by the owner alone.
func TestTheForgeTokensTravelInASectionOfTheirOwn(t *testing.T) {
	src, dirs := testService(t)
	seedSource(t, dirs)
	const tokens = `{"tokens":{"github.com":"ghp_16C7e42F292c6912E7710c838347Ae178B4a"}}`
	if err := os.MkdirAll(filepath.Join(dirs.state, "forge"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirs.state, "forge", "tokens.json"), []byte(tokens), 0o600); err != nil {
		t.Fatal(err)
	}
	if sec := src.section("forge-tokens"); sec == nil || sec.Group != "Host" {
		t.Fatalf("the section %+v", sec)
	}

	var settings bytes.Buffer
	if err := src.Export(&settings, []string{"settings"}); err != nil {
		t.Fatalf("export: %v", err)
	}
	if names := archiveNames(t, settings.Bytes()); slices.ContainsFunc(names, func(n string) bool { return strings.Contains(n, "tokens") }) {
		t.Fatalf("the settings carry the tokens: %v", names)
	}
	var buf bytes.Buffer
	if err := src.Export(&buf, []string{"forge-tokens"}); err != nil {
		t.Fatalf("export: %v", err)
	}
	if names := archiveNames(t, buf.Bytes()); !slices.Contains(names, "data/forge-tokens/tokens.json") {
		t.Fatalf("the tokens did not travel: %v", names)
	}

	dst, dstDirs := testService(t)
	id, err := dst.SavePending(encrypted(t, buf.Bytes()), "test-pw")
	if err != nil {
		t.Fatalf("save pending: %v", err)
	}
	if _, err := dst.Apply(id, []string{"forge-tokens"}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	path := filepath.Join(dstDirs.state, "forge", "tokens.json")
	if data, err := os.ReadFile(path); err != nil || string(data) != tokens {
		t.Fatalf("the tokens were not restored: %q, %v", data, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the restored tokens are %v, %v", info, err)
	}
}

// The global triggers travel in a section of their own, in the user's order,
// with what each keeps and which were looked at last. Either section comes back
// without the other.
func TestTheGlobalTriggersTravelBesideTheAssistants(t *testing.T) {
	src, dirs := testService(t)
	seedAssistant(t, dirs)
	files := map[string]string{
		"assistant/triggers/triggers.json":                         `[{"id":"t0","createdAt":"2026-01-01T00:00:00Z"},{"id":"t1","createdAt":"2026-01-02T00:00:00Z","coder":"claude","model":"cli","condition":{"script":"#!/bin/sh\ntrue\n"},"conditionRun":{"at":"2026-01-02T03:04:05Z","outcome":"notMet"},"lastRun":"2026-01-02T03:04:05.6Z"}]`,
		"assistant/triggers/t1/history.json":                       `[{"id":"m1"}]`,
		"assistant/triggers/t1/workspace/assistant-files/seen.txt": "seen",
		"assistant/triggers/t1/workspace/trigger-files/list.txt":   "list",
		"recent-triggers.json":                                     `["t1"]`,
	}
	write := func(rel, data string) {
		target := filepath.Join(dirs.state, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for rel, data := range files {
		write(rel, data)
	}
	write("assistant/triggers/t1/workspace/cockpit", "generated")

	sec := src.section("triggers")
	if sec == nil || sec.Group != "Cockpit" || sec.Label != "Global triggers" || len(sec.Requires) > 0 {
		t.Fatalf("the section %+v", sec)
	}
	var buf bytes.Buffer
	if err := src.Export(&buf, []string{"assistant", "triggers"}); err != nil {
		t.Fatalf("export: %v", err)
	}
	for _, name := range archiveNames(t, buf.Bytes()) {
		if strings.HasPrefix(name, "data/assistant/") && strings.Contains(name, "triggers") || strings.HasSuffix(name, "t1/workspace/cockpit") {
			t.Errorf("%s travels", name)
		}
	}
	for _, picked := range []string{"assistant", "triggers"} {
		dst, dstDirs := testService(t)
		id, err := dst.SavePending(encrypted(t, buf.Bytes()), "test-pw")
		if err != nil {
			t.Fatalf("save pending: %v", err)
		}
		if res, err := dst.Apply(id, []string{picked}); err != nil || res.Skipped > 0 {
			t.Fatalf("apply %s: %+v, %v", picked, res, err)
		}
		if _, err := os.Stat(filepath.Join(dstDirs.state, "assistant", "assistant.json")); (err == nil) != (picked == "assistant") {
			t.Errorf("the import of %s left the assistants %v", picked, err)
		}
		for rel, want := range files {
			data, err := os.ReadFile(filepath.Join(dstDirs.state, filepath.FromSlash(rel)))
			if picked == "triggers" && string(data) != want || picked == "assistant" && err == nil {
				t.Errorf("the import of %s left %s as %q, %v", picked, rel, data, err)
			}
		}
	}
}

// The message templates are the user's own texts, so they travel with the
// assistant section, byte for byte, and so does when each was last picked,
// which orders a picker.
func TestTheMessageTemplatesTravelWithTheAssistants(t *testing.T) {
	src, dirs := testService(t)
	seedAssistant(t, dirs)
	const template = "---\ntitle: Release ritual\n---\nOwn worktree, until releasable.\n\n```sh\ngo test ./...\n```\n"
	const used = `{"0123456789abcdef": "2026-12-10T19:00:00Z"}`
	file := filepath.Join("assistant", "templates", "0123456789abcdef.md")
	marks := filepath.Join("assistant", "templates", "used.json")
	if err := os.MkdirAll(filepath.Join(dirs.state, filepath.Dir(file)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirs.state, file), []byte(template), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirs.state, marks), []byte(used), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := src.Export(&buf, []string{"assistant"}); err != nil {
		t.Fatalf("export: %v", err)
	}
	if names := archiveNames(t, buf.Bytes()); !slices.Contains(names, "data/assistant/templates/0123456789abcdef.md") {
		t.Fatalf("the templates did not travel: %v", names)
	}
	dst, dstDirs := testService(t)
	id, err := dst.SavePending(encrypted(t, buf.Bytes()), "test-pw")
	if err != nil {
		t.Fatalf("save pending: %v", err)
	}
	if _, err := dst.Apply(id, []string{"assistant"}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(dstDirs.state, file)); err != nil || string(data) != template {
		t.Fatalf("the template was not restored: %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(dstDirs.state, marks)); err != nil || string(data) != used {
		t.Fatalf("the picks were not restored: %q, %v", data, err)
	}
}

// agy's conversations travel as agy keeps them, every database with its -wal
// and -shm, and with them the map that says which one each assistant
// continues. Restored terminals and assistants resume them, so both sections
// need it the way they need claude's and copilot's sessions.
func TestTheAntigravitySessionsCarryTheConversationsAndTheAssistantsMap(t *testing.T) {
	sections := buildSections("/state", "/projects", "/home/user")
	i := slices.IndexFunc(sections, func(sec Section) bool { return sec.ID == "antigravity-sessions" })
	if i < 0 {
		t.Fatal("there is no antigravity-sessions section")
	}
	if sec := sections[i]; sec.Group != "Coders" || sec.Label != "Antigravity sessions" || sec.Description == "" {
		t.Fatalf("the section reads %q %q %q", sec.Group, sec.Label, sec.Description)
	}
	var got []string
	for _, src := range sections[i].Sources {
		got = append(got, src.Name+"="+src.Path)
	}
	app := "/home/user/.gemini/antigravity-cli/"
	want := []string{
		"conversations=" + app + "conversations",
		"brain=" + app + "brain",
		"conversation_summaries.db=" + app + "conversation_summaries.db",
		"conversation_summaries.db-wal=" + app + "conversation_summaries.db-wal",
		"conversation_summaries.db-shm=" + app + "conversation_summaries.db-shm",
		"assistant-sessions.json=/state/antigravity/assistant-sessions.json",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("the section carries %v, want %v", got, want)
	}
	for _, id := range []string{"terminals", "assistant"} {
		j := slices.IndexFunc(sections, func(sec Section) bool { return sec.ID == id })
		if j < 0 || !slices.Contains(sections[j].Requires, "antigravity-sessions") {
			t.Fatalf("the %s section does not need the Antigravity sessions", id)
		}
	}

	src, dirs := testService(t)
	files := map[string]string{
		"conversations/c1.db":                              "DB",
		"conversations/c1.db-wal":                          "WAL",
		"conversations/c1.db-shm":                          "SHM",
		"brain/c1/.system_generated/logs/transcript.jsonl": `{"type":"user"}`,
		"conversation_summaries.db":                        "SUMMARIES",
		"conversation_summaries.db-wal":                    "SUMMARIES-WAL",
		"conversation_summaries.db-shm":                    "SUMMARIES-SHM",
	}
	root := filepath.Join(dirs.home, ".gemini", "antigravity-cli")
	for name, data := range files {
		target := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const mapped = `{"a1":{"name":"assistant a1","native":"c1"}}`
	if err := os.MkdirAll(filepath.Join(dirs.state, "antigravity"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirs.state, "antigravity", "assistant-sessions.json"), []byte(mapped), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := src.Export(&buf, []string{"antigravity-sessions"}); err != nil {
		t.Fatalf("export: %v", err)
	}
	dst, dstDirs := testService(t)
	id, err := dst.SavePending(encrypted(t, buf.Bytes()), "test-pw")
	if err != nil {
		t.Fatalf("save pending: %v", err)
	}
	if _, err := dst.Apply(id, []string{"antigravity-sessions"}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	for name, want := range files {
		target := filepath.Join(dstDirs.home, ".gemini", "antigravity-cli", filepath.FromSlash(name))
		if data, err := os.ReadFile(target); err != nil || string(data) != want {
			t.Fatalf("%s was not restored: %q, %v", name, data, err)
		}
	}
	if data, err := os.ReadFile(filepath.Join(dstDirs.state, "antigravity", "assistant-sessions.json")); err != nil || string(data) != mapped {
		t.Fatalf("the assistants' map was not restored: %q, %v", data, err)
	}
}
