package codex

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

func writeCodexSkill(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCodexAssistantSkillsDiscoveryAndPrecedence(t *testing.T) {
	home := t.TempDir()
	codexDir := filepath.Join(home, "custom-codex")
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", codexDir)

	writeCodexSkill(t, filepath.Join(codexDir, "skills", "dev-cockpit-git"), "---\nname: dev-cockpit-git\ndescription: From codex home\n---\nbody\n")
	writeCodexSkill(t, filepath.Join(codexDir, "skills", "group", "nested"), "---\nname: nested\ndescription: Nested skill\n---\nbody\n")
	writeCodexSkill(t, filepath.Join(home, ".agents", "skills", "dev-cockpit-git"), "---\nname: dev-cockpit-git\ndescription: Shadowed by codex home\n---\nbody\n")
	writeCodexSkill(t, filepath.Join(home, ".agents", "skills", "agents-skill"), "---\nname: agents-skill\ndescription: From agents\n---\nbody\n")
	writeCodexSkill(t, filepath.Join(codexDir, "skills", ".system", "openai-docs"), "---\nname: openai-docs\ndescription: System docs\n---\nbody\n")
	writeCodexSkill(t, filepath.Join(codexDir, "skills", ".system", "agents-skill"), "---\nname: agents-skill\ndescription: Shadowed by agents\n---\nbody\n")
	writeCodexSkill(t, filepath.Join(codexDir, "skills", ".hidden", "skip"), "---\nname: skip\ndescription: Hidden dir\n---\nbody\n")

	c := New(nil)
	got := c.AssistantSkills().List()
	want := []coder.AssistantSkill{
		{Name: "agents-skill", Description: "From agents"},
		{Name: "dev-cockpit-git", Description: "From codex home"},
		{Name: "nested", Description: "Nested skill"},
		{Name: "openai-docs", Description: "System docs"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got = %+v, want %+v", got, want)
	}
}

func TestCodexCommandTranslatesLeadingKnownSlashSkill(t *testing.T) {
	r, _, project := assistantRunner(t)
	r.create = func(string, string, string) (string, error) { return firstID, nil }
	r.skills = coder.AssistantSkillsFunc(func() []coder.AssistantSkill {
		return []coder.AssistantSkill{
			{Name: "openai-docs", Description: "Docs"},
			{Name: "dev-cockpit-git", Description: "Git"},
		}
	})

	cases := []struct {
		prompt string
		want   string
	}{
		{"/openai-docs check responses API", "$openai-docs check responses API"},
		{"/dev-cockpit-git", "$dev-cockpit-git"},
		{"/dev-cockpit-git\n\nSince your last answer", "$dev-cockpit-git\n\nSince your last answer"},
		{"/etc/hosts", "/etc/hosts"},
		{"/unknown-skill arg", "/unknown-skill arg"},
		{" /openai-docs", " /openai-docs"},
		{"use /openai-docs please", "use /openai-docs please"},
		{"\n/openai-docs", "\n/openai-docs"},
	}
	for _, tc := range cases {
		cmd, err := r.Command(assistant.TurnRequest{
			SessionID: cockpitID,
			Workdir:   project,
			Prompt:    tc.prompt,
		})
		if err != nil {
			t.Fatalf("prompt %q: %v", tc.prompt, err)
		}
		got := cmd.Args[len(cmd.Args)-1]
		if got != tc.want {
			t.Errorf("prompt %q => %q, want %q", tc.prompt, got, tc.want)
		}
	}
}
