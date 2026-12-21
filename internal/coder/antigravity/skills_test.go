package antigravity

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

func writeAgySkill(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAntigravityAssistantSkillsDiscoveryAndDedup(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	globalSkills := filepath.Join(home, ".gemini", "config", "skills")
	builtinSkills := filepath.Join(home, ".gemini", "antigravity-cli", "builtin", "skills")

	writeAgySkill(t, filepath.Join(globalSkills, "dev-cockpit-git"), "---\nname: dev-cockpit-git\ndescription: Global git\n---\nbody\n")
	writeAgySkill(t, filepath.Join(globalSkills, "automation"), "---\nname: automation\ndescription: Custom automation override\n---\nbody\n")
	writeAgySkill(t, filepath.Join(globalSkills, "clear"), "---\nname: Clear\ndescription: Reserved global\n---\nbody\n")

	writeAgySkill(t, filepath.Join(builtinSkills, "automation"), "---\nname: automation\ndescription: Builtin automation\n---\nbody\n")
	writeAgySkill(t, filepath.Join(builtinSkills, "antigravity_guide"), "---\nname: antigravity-guide\ndescription: Guide\n---\nbody\n")
	writeAgySkill(t, filepath.Join(builtinSkills, "native_swarm"), "---\nname: swarm\ndescription: Swarm 1\n---\nbody\n")
	writeAgySkill(t, filepath.Join(builtinSkills, "native_swarm_coordination"), "---\nname: swarm\ndescription: Swarm 2\n---\nbody\n")
	writeAgySkill(t, filepath.Join(builtinSkills, "native_swarm_sizing"), "---\nname: swarm\ndescription: Swarm 3\n---\nbody\n")
	writeAgySkill(t, filepath.Join(builtinSkills, "memory"), "---\nname: memory\ndescription: Builtin memory\n---\nbody\n")
	writeAgySkill(t, filepath.Join(builtinSkills, "plugin"), "---\nname: PLUGIN\ndescription: Builtin plugin\n---\nbody\n")
	writeAgySkill(t, filepath.Join(builtinSkills, "theme"), "---\nname: Theme\ndescription: Builtin theme\n---\nbody\n")
	writeAgySkill(t, filepath.Join(builtinSkills, "swarm_monitor"), "---\nname: swarm_monitor\ndescription: Monitor\ndisable-slash-command: true\n---\nbody\n")
	writeAgySkill(t, filepath.Join(builtinSkills, "conversations"), "---\nname: conversations\ndescription: Conv\ndisable-slash-command: true\n---\nbody\n")

	c := New("", nil)
	got := c.AssistantSkills().List()
	want := []coder.AssistantSkill{
		{Name: "antigravity-guide", Description: "Guide"},
		{Name: "automation", Description: "Custom automation override"},
		{Name: "dev-cockpit-git", Description: "Global git"},
		{Name: "swarm", Description: "Swarm 1"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got = %+v, want %+v", got, want)
	}
}

func TestAntigravityExcludedOverrideShadowsBuiltinAndGuard(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	globalSkills := filepath.Join(home, ".gemini", "config", "skills")
	builtinSkills := filepath.Join(home, ".gemini", "antigravity-cli", "builtin", "skills")

	writeAgySkill(t, filepath.Join(globalSkills, "automation"), "---\nname: automation\ndescription: Disabled override\ndisable-slash-command: true\n---\nbody\n")
	writeAgySkill(t, filepath.Join(globalSkills, "dev-cockpit-git"), "---\nname: dev-cockpit-git\ndescription: Global git\n---\nbody\n")
	writeAgySkill(t, filepath.Join(builtinSkills, "automation"), "---\nname: automation\ndescription: Builtin automation\n---\nbody\n")

	c := New("", nil)
	got := c.AssistantSkills().List()
	want := []coder.AssistantSkill{
		{Name: "dev-cockpit-git", Description: "Global git"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got = %+v, want %+v", got, want)
	}

	r, _ := testRunner(t)
	r.skills = c.AssistantSkills()

	cmd, err := r.Command(assistant.TurnRequest{SessionID: cockpitID, Workdir: "/ws", Prompt: "/automation every monday"})
	if err != nil {
		t.Fatalf("prompt /automation: %v", err)
	}
	if !slices.Contains(cmd.Args, "--disable-slash-commands") {
		t.Fatalf("shadowed /automation must keep --disable-slash-commands, got %q", cmd.Args)
	}

	cmd, err = r.Command(assistant.TurnRequest{SessionID: cockpitID, Workdir: "/ws", Prompt: "/dev-cockpit-git push"})
	if err != nil {
		t.Fatalf("prompt /dev-cockpit-git: %v", err)
	}
	if slices.Contains(cmd.Args, "--disable-slash-commands") {
		t.Fatalf("invocable /dev-cockpit-git should omit --disable-slash-commands, got %q", cmd.Args)
	}
}

func TestAntigravityCommandSlashExpansionGuard(t *testing.T) {
	r, _ := testRunner(t)
	r.skills = coder.AssistantSkillsFunc(func() []coder.AssistantSkill {
		return []coder.AssistantSkill{
			{Name: "dev-cockpit-git", Description: "Git"},
			{Name: "automation", Description: "Automation"},
			// Reserved CLI commands stay guarded even when a skill shares the name.
			{Name: "clear", Description: "Shadowed by CLI"},
			{Name: "compact", Description: "Shadowed by CLI"},
			{Name: "theme", Description: "Shadowed by CLI"},
			{Name: "plugin", Description: "Shadowed by CLI"},
			{Name: "memory", Description: "Shadowed by CLI"},
		}
	})

	allow := []string{
		"/dev-cockpit-git push origin main",
		"/dev-cockpit-git",
		"/automation every monday",
		"/dev-cockpit-git\n\nSince your last answer",
	}
	for _, prompt := range allow {
		cmd, err := r.Command(assistant.TurnRequest{SessionID: cockpitID, Workdir: "/ws", Prompt: prompt})
		if err != nil {
			t.Fatalf("prompt %q: %v", prompt, err)
		}
		if slices.Contains(cmd.Args, "--disable-slash-commands") {
			t.Errorf("prompt %q should omit --disable-slash-commands, got %q", prompt, cmd.Args)
		}
		if cmd.Args[len(cmd.Args)-1] != "--print="+prompt {
			t.Errorf("prompt %q tail = %q", prompt, cmd.Args)
		}
	}

	keepDisabled := []string{
		"hello world",
		"-dash prompt",
		"/clear",
		"/CLEAR",
		"/compact",
		"/new",
		"/exit",
		"/quit",
		"/theme",
		"/plugin",
		"/memory",
		"/etc/hosts",
		"/unknown-skill arg",
		" /dev-cockpit-git",
		"\n/dev-cockpit-git",
	}
	for _, prompt := range keepDisabled {
		cmd, err := r.Command(assistant.TurnRequest{SessionID: cockpitID, Workdir: "/ws", Prompt: prompt})
		if err != nil {
			t.Fatalf("prompt %q: %v", prompt, err)
		}
		if !slices.Contains(cmd.Args, "--disable-slash-commands") {
			t.Errorf("prompt %q must keep --disable-slash-commands, got %q", prompt, cmd.Args)
		}
	}
}
