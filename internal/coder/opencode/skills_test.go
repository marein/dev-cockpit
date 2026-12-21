package opencode

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

func writeOpenCodeSkill(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestOpenCodeAssistantSkillsDiscovery(t *testing.T) {
	home := t.TempDir()
	xdgConfig := filepath.Join(home, "xdg-cfg")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdgConfig)
	t.Setenv("OPENCODE_DISABLE_EXTERNAL_SKILLS", "")
	t.Setenv("OPENCODE_DISABLE_CLAUDE_CODE_SKILLS", "")

	cfgDir := filepath.Join(xdgConfig, "opencode")
	writeOpenCodeSkill(t, filepath.Join(cfgDir, "skills", "dev-cockpit-git"), "---\nname: dev-cockpit-git\ndescription: Primary git\n---\nbody\n")
	writeOpenCodeSkill(t, filepath.Join(cfgDir, "skills", "group", "nested"), "---\nname: nested\ndescription: Nested skill\n---\nbody\n")
	writeOpenCodeSkill(t, filepath.Join(cfgDir, "skills", "no-desc"), "---\nname: no-desc\ndescription: \"\"\n---\nbody\n")
	writeOpenCodeSkill(t, filepath.Join(cfgDir, "skill", "singular"), "---\nname: singular\ndescription: From singular dir\n---\nbody\n")
	writeOpenCodeSkill(t, filepath.Join(cfgDir, "rel-skills", "from-rel"), "---\nname: from-rel\ndescription: Relative path\n---\nbody\n")
	writeOpenCodeSkill(t, filepath.Join(home, "tilde-skills", "from-tilde"), "---\nname: from-tilde\ndescription: Tilde path\n---\nbody\n")
	writeOpenCodeSkill(t, filepath.Join(home, ".agents", "skills", "from-agents"), "---\nname: from-agents\ndescription: External agents\n---\nbody\n")
	writeOpenCodeSkill(t, filepath.Join(home, ".agents", "skills", "dev-cockpit-git"), "---\nname: dev-cockpit-git\ndescription: Shadowed\n---\nbody\n")
	writeOpenCodeSkill(t, filepath.Join(home, ".claude", "skills", "from-claude"), "---\nname: from-claude\ndescription: External claude\n---\nbody\n")
	writeOpenCodeSkill(t, filepath.Join(home, ".claude", "skills", ".trash", "trashed"), "---\nname: trashed\ndescription: Must skip\n---\nbody\n")

	jsonc := "{\n  // comment\n  \"skills\": { \"paths\": [\"rel-skills\", \"~/tilde-skills\",] },\n}\n"
	if err := os.WriteFile(filepath.Join(cfgDir, "opencode.jsonc"), []byte(jsonc), 0o644); err != nil {
		t.Fatal(err)
	}

	c := New("", nil)
	got := c.AssistantSkills().List()
	want := []coder.AssistantSkill{
		{Name: "dev-cockpit-git", Description: "Primary git"},
		{Name: "from-agents", Description: "External agents"},
		{Name: "from-claude", Description: "External claude"},
		{Name: "from-rel", Description: "Relative path"},
		{Name: "from-tilde", Description: "Tilde path"},
		{Name: "nested", Description: "Nested skill"},
		{Name: "singular", Description: "From singular dir"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got = %+v, want %+v", got, want)
	}

	t.Setenv("OPENCODE_DISABLE_CLAUDE_CODE_SKILLS", "1")
	gotNoClaude := c.AssistantSkills().List()
	if slices.ContainsFunc(gotNoClaude, func(s coder.AssistantSkill) bool { return s.Name == "from-claude" }) {
		t.Fatalf("expected claude skill disabled, got %+v", gotNoClaude)
	}
	if !slices.ContainsFunc(gotNoClaude, func(s coder.AssistantSkill) bool { return s.Name == "from-agents" }) {
		t.Fatalf("expected agents skill kept, got %+v", gotNoClaude)
	}

	t.Setenv("OPENCODE_DISABLE_EXTERNAL_SKILLS", "true")
	gotNoExt := c.AssistantSkills().List()
	for _, forbidden := range []string{"from-agents", "from-claude"} {
		if slices.ContainsFunc(gotNoExt, func(s coder.AssistantSkill) bool { return s.Name == forbidden }) {
			t.Fatalf("expected %s disabled, got %+v", forbidden, gotNoExt)
		}
	}
}

func TestOpenCodeAssistantSkillsDirectRootAndPrecedence(t *testing.T) {
	home := t.TempDir()
	xdgConfig := filepath.Join(home, "xdg-cfg")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdgConfig)
	t.Setenv("OPENCODE_DISABLE_EXTERNAL_SKILLS", "")
	t.Setenv("OPENCODE_DISABLE_CLAUDE_CODE_SKILLS", "")

	cfgDir := filepath.Join(xdgConfig, "opencode")
	p1 := filepath.Join(home, "p1")
	p2 := filepath.Join(home, "p2")
	direct := filepath.Join(home, "direct-skill")
	fromJSON := filepath.Join(home, "from-json")

	writeOpenCodeSkill(t, filepath.Join(cfgDir, "skills", "shared"), "---\nname: shared\ndescription: From cfg skills\n---\nbody\n")
	writeOpenCodeSkill(t, filepath.Join(cfgDir, "skill", "shared"), "---\nname: shared\ndescription: From cfg skill\n---\nbody\n")
	writeOpenCodeSkill(t, filepath.Join(p1, "shared"), "---\nname: shared\ndescription: From p1\n---\nbody\n")
	writeOpenCodeSkill(t, filepath.Join(p2, "shared"), "---\nname: shared\ndescription: From p2\n---\nbody\n")
	writeOpenCodeSkill(t, filepath.Join(p1, "only-p1"), "---\nname: only-p1\ndescription: Only p1\n---\nbody\n")
	writeOpenCodeSkill(t, filepath.Join(cfgDir, "skills", "direct-one"), "---\nname: direct-one\ndescription: Shadowed cfg\n---\nbody\n")
	writeOpenCodeSkill(t, direct, "---\nname: direct-one\ndescription: Direct root wins\n---\nbody\n")
	writeOpenCodeSkill(t, filepath.Join(fromJSON, "json-only"), "---\nname: json-only\ndescription: From json\n---\nbody\n")

	if err := os.WriteFile(filepath.Join(cfgDir, "opencode.json"), []byte(`{"skills":{"paths":["`+fromJSON+`"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	jsonc := `{"skills":{"paths":["` + p1 + `","` + p2 + `","` + p1 + `","` + direct + `"]}}`
	if err := os.WriteFile(filepath.Join(cfgDir, "opencode.jsonc"), []byte(jsonc), 0o644); err != nil {
		t.Fatal(err)
	}

	c := New("", nil)
	got := c.AssistantSkills().List()
	want := []coder.AssistantSkill{
		{Name: "direct-one", Description: "Direct root wins"},
		{Name: "only-p1", Description: "Only p1"},
		{Name: "shared", Description: "From p2"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got = %+v, want %+v", got, want)
	}

	if err := os.WriteFile(filepath.Join(cfgDir, "opencode.jsonc"), []byte(`{"autoupdate":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	gotFallback := c.AssistantSkills().List()
	if !slices.ContainsFunc(gotFallback, func(s coder.AssistantSkill) bool { return s.Name == "json-only" }) {
		t.Fatalf("expected opencode.json fallback when opencode.jsonc omits skills.paths, got %+v", gotFallback)
	}

	if err := os.WriteFile(filepath.Join(cfgDir, "opencode.jsonc"), []byte("{invalid /* unclosed"), 0o644); err != nil {
		t.Fatal(err)
	}
	gotMalformedFallback := c.AssistantSkills().List()
	if !slices.ContainsFunc(gotMalformedFallback, func(s coder.AssistantSkill) bool { return s.Name == "json-only" }) {
		t.Fatalf("expected opencode.json fallback when opencode.jsonc is malformed, got %+v", gotMalformedFallback)
	}

	if err := os.WriteFile(filepath.Join(cfgDir, "opencode.jsonc"), []byte(`{"skills":{"paths":[]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	gotCleared := c.AssistantSkills().List()
	if slices.ContainsFunc(gotCleared, func(s coder.AssistantSkill) bool { return s.Name == "json-only" }) {
		t.Fatalf("expected empty skills.paths in opencode.jsonc to clear opencode.json, got %+v", gotCleared)
	}
}

func TestOpenCodeCommandPreservesLeadingSlashSkill(t *testing.T) {
	cmd, err := testRunner(t).Command(assistant.TurnRequest{
		SessionID: cockpitID,
		Resume:    true,
		Workdir:   t.TempDir(),
		Prompt:    "/dev-cockpit-git push",
	})
	if err != nil {
		t.Fatal(err)
	}
	n := len(cmd.Args)
	if n < 2 || cmd.Args[n-2] != "--" || cmd.Args[n-1] != "/dev-cockpit-git push" {
		t.Fatalf("args = %q", cmd.Args)
	}
	if slices.Contains(cmd.Args, "--command") {
		t.Fatalf("skills must not be passed via --command: %q", cmd.Args)
	}
}
