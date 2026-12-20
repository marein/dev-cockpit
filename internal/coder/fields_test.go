package coder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var claudeAgentKeys = FieldKeys{Tools: "tools", Model: true}

// A hand written agent: CRLF lines, a comment, a quoted description, a nested
// key the cockpit does not know, the tools as claude's comma string.
const handAgent = "---\r\n# mine\r\nname: helper\r\ndescription: 'Helps: always.'\r\ntools: Read, Grep\r\nmodel: sonnet # fast\r\n\r\nhooks:\r\n  PreToolUse:\r\n    - matcher: Bash\r\ncolor: blue\r\n---\r\nDo it.\r\n"

func seedAgent(t *testing.T, content string) (AgentRepository, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "helper.md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return NewStandardAgentRepository(dir, ".md", claudeAgentKeys), path
}

func tools(names ...string) []Tool {
	out := make([]Tool, len(names))
	for i, name := range names {
		out[i] = Tool{Name: name, On: true}
	}
	return out
}

// The editor loads what the file holds, and a save writes only what was
// edited: every other byte, line endings and comments included, stays.
func TestASaveChangesOnlyTheEditedKey(t *testing.T) {
	loaded := Fields{Tools: tools("Read", "Grep"), Model: "sonnet"}
	for _, tc := range []struct {
		name   string
		desc   string
		instr  string
		fields Fields
		want   string
	}{
		{"nothing", "Helps: always.", "Do it.", loaded, handAgent},
		{"model", "Helps: always.", "Do it.", Fields{Tools: loaded.Tools, Model: "claude-opus-5-5"},
			strings.Replace(handAgent, "model: sonnet # fast\r\n", "model: claude-opus-5-5\n", 1)},
		{"model emptied", "Helps: always.", "Do it.", Fields{Tools: loaded.Tools},
			strings.Replace(handAgent, "model: sonnet # fast\r\n", "", 1)},
		{"tools", "Helps: always.", "Do it.", Fields{Tools: tools("Read", "Bash(git log:*)"), Model: loaded.Model},
			strings.Replace(handAgent, "tools: Read, Grep\r\n", "tools:\n    - Read\n    - Bash(git log:*)\n", 1)},
		{"tools emptied", "Helps: always.", "Do it.", Fields{Model: loaded.Model},
			strings.Replace(handAgent, "tools: Read, Grep\r\n", "", 1)},
		{"description", "Helps.", "Do it.", loaded,
			strings.Replace(handAgent, "description: 'Helps: always.'\r\n", "description: Helps.\n", 1)},
		{"instructions", "Helps: always.", "Do it\r\nwell.", loaded,
			strings.Replace(handAgent, "---\r\nDo it.\r\n", "---\r\n\nDo it\nwell.\n", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, path := seedAgent(t, handAgent)
			agent, err := repo.Find("helper")
			if err != nil || agent.Model != loaded.Model || len(agent.Tools) != 2 || agent.Tools[1] != (Tool{Name: "Grep", On: true}) {
				t.Fatalf("loaded %+v, %v", agent, err)
			}
			if _, err := repo.Save("helper", "helper", tc.desc, tc.instr, tc.fields); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(path); string(got) != tc.want {
				t.Fatalf("file =\n%q\nwant\n%q", got, tc.want)
			}
		})
	}
}

// A YAML list, block or flow, comes back as the list, a new key lands at the
// end of the front matter, and a new agent gets name, description and its
// keys in that order.
func TestAListComesInAndGoesOutAsTheCLIReadsIt(t *testing.T) {
	repo, path := seedAgent(t, "---\nname: helper\ndescription: D.\ntools: [Read, Grep]\n---\nB.\n")
	agent, _ := repo.Find("helper")
	if len(agent.Tools) != 2 || agent.Tools[0].Name != "Read" {
		t.Fatalf("tools = %+v", agent.Tools)
	}
	if _, err := repo.Save("helper", "helper", "D.", "B.", Fields{Tools: append(agent.Tools, Tool{Name: " Glob "}, Tool{Name: ""}), Model: "haiku"}); err != nil {
		t.Fatal(err)
	}
	want := "---\nname: helper\ndescription: D.\ntools:\n    - Read\n    - Grep\n    - Glob\nmodel: haiku\n---\nB.\n"
	if got, _ := os.ReadFile(path); string(got) != want {
		t.Fatalf("file =\n%s\nwant\n%s", got, want)
	}
	if again, _ := repo.Find("helper"); len(again.Tools) != 3 || again.Tools[2].Name != "Glob" {
		t.Fatalf("read back %+v", again.Tools)
	}
	res, err := repo.Save("", "fresh", "true", "Go.", Fields{Tools: tools("Read"), Model: "opus"})
	if err != nil {
		t.Fatal(err)
	}
	want = "---\nname: fresh\ndescription: \"true\"\ntools:\n    - Read\nmodel: opus\n---\n\nGo.\n"
	if got, _ := os.ReadFile(res.Saved.Path); string(got) != want {
		t.Fatalf("new file =\n%s\nwant\n%s", got, want)
	}
}

// opencode reads its tools as a map of name to on or off, each row keeps its
// switch, and an empty list takes the key away, since a bare key breaks it.
func TestOpencodeToolsAreAMapOfOnAndOff(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "review.md")
	if err := os.WriteFile(path, []byte("---\ndescription: D.\ntools:\n  write: false\n  bash: true\n---\nB.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := NewStandardAgentRepository(dir, ".md", FieldKeys{Tools: "tools", Switch: true, Model: true})
	agent, _ := repo.Find("review")
	if len(agent.Tools) != 2 || agent.Tools[0] != (Tool{Name: "write"}) || agent.Tools[1] != (Tool{Name: "bash", On: true}) {
		t.Fatalf("tools = %+v", agent.Tools)
	}
	if _, err := repo.Save("review", "review", "D.", "B.", Fields{Tools: []Tool{{Name: "write", On: true}, {Name: "edit"}}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); !strings.Contains(string(got), "tools:\n    write: true\n    edit: false\n---") {
		t.Fatalf("file =\n%s", got)
	}
	if _, err := repo.Save("review", "review", "D.", "B.", Fields{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); strings.Contains(string(got), "tools") {
		t.Fatalf("an empty list left the key:\n%s", got)
	}
}

// A save the CLI could not read is refused and the file stays as it was.
func TestARefusedSaveLeavesTheFileAsItWas(t *testing.T) {
	many := make([]Tool, maxTools+1)
	for i := range many {
		many[i] = Tool{Name: "t" + strings.Repeat("x", i)}
	}
	for _, tc := range []struct {
		name, file string
		fields     Fields
		want       string
	}{
		{"broken front matter", "---\nname: helper\ndescription: [D.\n---\nB.\n", Fields{Model: "x"}, "no valid YAML"},
		{"key twice", "---\nname: helper\ndescription: D.\nmodel: a\nmodel: b\n---\nB.\n", Fields{Model: "c"}, "no valid YAML"},
		{"control character", handAgent, Fields{Tools: tools("Read\nmodel: x")}, "printable"},
		{"invisible character", handAgent, Fields{Model: "son\u200bnet"}, "printable"},
		{"too long", handAgent, Fields{Model: strings.Repeat("m", 201)}, "200"},
		{"twice", handAgent, Fields{Tools: tools("Read", "Read")}, "twice"},
		{"too many", handAgent, Fields{Tools: many}, "at most"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, path := seedAgent(t, tc.file)
			_, err := repo.Save("helper", "helper", "D.", "Other.", tc.fields)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if got, _ := os.ReadFile(path); string(got) != tc.file {
				t.Fatalf("the file changed:\n%s", got)
			}
		})
	}
}

// A skill keeps its own keys too, a rename included, and a key its CLI does
// not read is neither shown nor written.
func TestASkillKeepsItsKeysAndWritesOnlyItsCLIsKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "git", standardSkillFileName)
	file := "---\nname: git\ndescription: D.\nlicense: MIT\nmodel: haiku\nallowed-tools: Bash(git:*)\n---\nB.\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := NewStandardSkillRepository(dir, FieldKeys{Tools: "allowed-tools"})
	skill, _ := repo.Find("git")
	if skill.Model != "" || len(skill.Tools) != 1 || skill.Tools[0].Name != "Bash(git:*)" {
		t.Fatalf("skill = %+v", skill.Fields)
	}
	res, err := repo.Save("git", "git-tools", "D.", "B.", Fields{Tools: tools("Bash(git:*)", "Read"), Model: "opus"})
	if err != nil {
		t.Fatal(err)
	}
	want := "---\nname: git-tools\ndescription: D.\nlicense: MIT\nmodel: haiku\nallowed-tools:\n    - Bash(git:*)\n    - Read\n---\nB.\n"
	if got, _ := os.ReadFile(res.Saved.Path); string(got) != want {
		t.Fatalf("file =\n%s\nwant\n%s", got, want)
	}
}

// A rename refused for its file moves nothing: the skill keeps its folder.
func TestARefusedRenameLeavesTheSkillWhereItWas(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "git", standardSkillFileName)
	file := "---\nname: git\ndescription: D.\nlicense: [MIT\n---\nB.\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := NewStandardSkillRepository(dir, FieldKeys{})
	if _, err := repo.Save("git", "git-tools", "D.", "B.", Fields{}); err == nil || !strings.Contains(err.Error(), "no valid YAML") {
		t.Fatalf("err = %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != file {
		t.Fatalf("the skill moved or changed: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "git-tools")); !os.IsNotExist(err) {
		t.Fatalf("a folder of the new name exists: %v", err)
	}
}
