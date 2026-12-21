package copilot

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

func writeCopilotSkill(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCopilotAssistantSkillsDiscovery(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COPILOT_HOME", "")

	writeCopilotSkill(t, filepath.Join(home, ".copilot", "skills", "dev-cockpit-git"), "---\nname: dev-cockpit-git\ndescription: Primary git\n---\nbody\n")
	writeCopilotSkill(t, filepath.Join(home, ".copilot", "skills", "group", "nested"), "---\nname: nested\ndescription: Nested skill\n---\nbody\n")
	writeCopilotSkill(t, filepath.Join(home, ".copilot", "skills", "hidden"), "---\nname: hidden\ndescription: Hidden\nuser-invocable: false\n---\nbody\n")
	writeCopilotSkill(t, filepath.Join(home, ".copilot", "skills", "disabled-one"), "---\nname: disabled-one\ndescription: Turned off\n---\nbody\n")
	writeCopilotSkill(t, filepath.Join(home, ".agents", "skills", "dev-cockpit-git"), "---\nname: dev-cockpit-git\ndescription: Shadowed\n---\nbody\n")
	writeCopilotSkill(t, filepath.Join(home, ".agents", "skills", "from-agents"), "---\nname: from-agents\ndescription: Agents skill\n---\nbody\n")

	envDir := filepath.Join(home, "env-skills")
	directDir := filepath.Join(home, "direct-skill")
	cfgDir := filepath.Join(home, "cfg-skills")
	ignoredDir := filepath.Join(home, "ignored-skills")
	writeCopilotSkill(t, filepath.Join(envDir, "from-env"), "---\nname: from-env\ndescription: Env skill\n---\nbody\n")
	writeCopilotSkill(t, directDir, "---\nname: direct-one\ndescription: Direct dir skill\n---\nbody\n")
	writeCopilotSkill(t, filepath.Join(cfgDir, "from-cfg"), "---\nname: from-cfg\ndescription: Config skill\n---\nbody\n")
	writeCopilotSkill(t, filepath.Join(ignoredDir, "should-ignore"), "---\nname: should-ignore\ndescription: Ignored\n---\nbody\n")

	t.Setenv("COPILOT_SKILLS_DIRS", "~/env-skills,~/direct-skill,~/ignored-skills")
	settingsJSON := `{"skillDirectories":["~/cfg-skills"],"ignoredSkillsLocations":["~/ignored-skills"],"disabledSkills":["DISABLED-ONE"]}`
	if err := os.WriteFile(filepath.Join(home, ".copilot", "settings.json"), []byte(settingsJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	c := New(nil)
	got := c.AssistantSkills().List()
	want := []coder.AssistantSkill{
		{Name: "dev-cockpit-git", Description: "Primary git"},
		{Name: "direct-one", Description: "Direct dir skill"},
		{Name: "from-agents", Description: "Agents skill"},
		{Name: "from-cfg", Description: "Config skill"},
		{Name: "from-env", Description: "Env skill"},
		{Name: "nested", Description: "Nested skill"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got = %+v, want %+v", got, want)
	}

	if err := os.WriteFile(filepath.Join(home, ".copilot", "settings.json"), []byte(`{"beep":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".copilot", "config.json"), []byte("// comment\n{\"skillDirectories\":[\"~/cfg-skills\"]}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COPILOT_SKILLS_DIRS", "")
	gotFallback := c.AssistantSkills().List()
	if !slices.ContainsFunc(gotFallback, func(s coder.AssistantSkill) bool { return s.Name == "from-cfg" }) {
		t.Fatalf("expected config.json fallback skill, got %+v", gotFallback)
	}

	if err := os.WriteFile(filepath.Join(home, ".copilot", "settings.json"), []byte("{invalid /* unclosed"), 0o644); err != nil {
		t.Fatal(err)
	}
	gotMalformedFallback := c.AssistantSkills().List()
	if !slices.ContainsFunc(gotMalformedFallback, func(s coder.AssistantSkill) bool { return s.Name == "from-cfg" }) {
		t.Fatalf("expected config.json fallback when settings.json is malformed, got %+v", gotMalformedFallback)
	}

	customHome := filepath.Join(home, "custom-copilot")
	writeCopilotSkill(t, filepath.Join(customHome, "skills", "custom-only"), "---\nname: custom-only\ndescription: Custom home\n---\nbody\n")
	t.Setenv("COPILOT_HOME", customHome)
	gotCustom := c.AssistantSkills().List()
	wantCustom := []coder.AssistantSkill{{Name: "custom-only", Description: "Custom home"}}
	if !slices.Equal(gotCustom, wantCustom) {
		t.Fatalf("with COPILOT_HOME got = %+v, want %+v", gotCustom, wantCustom)
	}
}

func TestCopilotExcludedOverrideShadowsAgentsSkill(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COPILOT_HOME", "")
	t.Setenv("COPILOT_SKILLS_DIRS", "")

	writeCopilotSkill(t, filepath.Join(home, ".copilot", "skills", "shadow-me"), "---\nname: shadow-me\ndescription: Hidden override\nuser-invocable: false\n---\nbody\n")
	writeCopilotSkill(t, filepath.Join(home, ".agents", "skills", "shadow-me"), "---\nname: shadow-me\ndescription: Lower visible\n---\nbody\n")
	writeCopilotSkill(t, filepath.Join(home, ".agents", "skills", "keep-me"), "---\nname: keep-me\ndescription: Agents skill\n---\nbody\n")

	c := New(nil)
	got := c.AssistantSkills().List()
	want := []coder.AssistantSkill{{Name: "keep-me", Description: "Agents skill"}}
	if !slices.Equal(got, want) {
		t.Fatalf("got = %+v, want %+v", got, want)
	}
}

func TestCopilotCommandPreservesLeadingSlashSkill(t *testing.T) {
	r := testRunner(t)
	cmd, err := r.Command(assistant.TurnRequest{
		SessionID: sessionID,
		Workdir:   t.TempDir(),
		Prompt:    "/dev-cockpit-git push",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(cmd.Args) < 2 || cmd.Args[0] != "-p" || cmd.Args[1] != "/dev-cockpit-git push" {
		t.Fatalf("args = %q", cmd.Args)
	}
}
