package claude

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

func writeClaudeSkill(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeAssistantSkillsDiscovery(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")

	writeClaudeSkill(t, filepath.Join(home, ".claude", "skills", "dev-cockpit-git"), "---\nname: dev-cockpit-git\ndescription: Git proxy\n---\nbody\n")
	writeClaudeSkill(t, filepath.Join(home, ".claude", "skills", "hidden"), "---\nname: hidden\ndescription: Hidden\nuser-invocable: false\n---\nbody\n")
	writeClaudeSkill(t, filepath.Join(home, ".claude", "skills", ".trash", "deleted"), "---\nname: deleted\ndescription: Trashed\n---\nbody\n")
	writeClaudeSkill(t, filepath.Join(home, ".claude", "skills", "synced", "bucket1", "pdf"), "---\nname: pdf\ndescription: Synced\n---\nbody\n")
	writeClaudeSkill(t, filepath.Join(home, ".claude", "skills", "group", "nested"), "---\nname: nested\ndescription: Nested\n---\nbody\n")
	writeClaudeSkill(t, filepath.Join(home, ".agents", "skills", "agents-only"), "---\nname: agents-only\ndescription: Agents dir\n---\nbody\n")

	c := New("", "", nil, nil)
	got := c.AssistantSkills().List()
	want := []coder.AssistantSkill{{Name: "dev-cockpit-git", Description: "Git proxy"}}
	if !slices.Equal(got, want) {
		t.Fatalf("got = %+v, want %+v", got, want)
	}

	custom := filepath.Join(home, "custom-claude")
	writeClaudeSkill(t, filepath.Join(custom, "skills", "from-env"), "---\nname: from-env\ndescription: Env dir\n---\nbody\n")
	t.Setenv("CLAUDE_CONFIG_DIR", custom)
	gotEnv := c.AssistantSkills().List()
	wantEnv := []coder.AssistantSkill{{Name: "from-env", Description: "Env dir"}}
	if !slices.Equal(gotEnv, wantEnv) {
		t.Fatalf("with CLAUDE_CONFIG_DIR got = %+v, want %+v", gotEnv, wantEnv)
	}
}

func TestClaudeCommandPreservesLeadingSlashSkill(t *testing.T) {
	r := &runner{sessions: stubSessions{}}
	cmd, err := r.Command(assistant.TurnRequest{
		SessionID: sessionID,
		Workdir:   t.TempDir(),
		Prompt:    "/dev-cockpit-git push origin main",
	})
	if err != nil {
		t.Fatal(err)
	}
	n := len(cmd.Args)
	if n < 2 || cmd.Args[n-2] != endOfOptions || cmd.Args[n-1] != "/dev-cockpit-git push origin main" {
		t.Fatalf("args tail = %q", cmd.Args)
	}
}
