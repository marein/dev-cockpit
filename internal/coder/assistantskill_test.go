package coder

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func writeTestSkill(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanAssistantSkillsPrecedenceFlagsAndSorting(t *testing.T) {
	root1 := t.TempDir()
	root2 := t.TempDir()
	dotRoot := filepath.Join(root1, ".system")

	writeTestSkill(t, filepath.Join(root1, "zeta"), "---\nname: Zeta\ndescription: First zeta\n---\nbody\n")
	writeTestSkill(t, filepath.Join(root1, "hidden-invoc"), "---\nname: hidden-invoc\ndescription: hidden\nuser-invocable: false\n---\nbody\n")
	writeTestSkill(t, filepath.Join(root1, "no-slash"), "---\nname: no-slash\ndescription: no slash\ndisable-slash-command: true\n---\nbody\n")
	writeTestSkill(t, filepath.Join(root1, "empty-desc"), "---\nname: empty-desc\ndescription: \"\"\n---\nbody\n")
	writeTestSkill(t, filepath.Join(root1, ".trash", "trashed"), "---\nname: trashed\ndescription: should skip\n---\nbody\n")
	writeTestSkill(t, filepath.Join(root1, "group", "nested"), "---\nname: nested\ndescription: nested skill\n---\nbody\n")
	writeTestSkill(t, filepath.Join(root2, "zeta"), "---\nname: zeta\ndescription: Second zeta loses\n---\nbody\n")
	writeTestSkill(t, filepath.Join(root2, "alpha"), "---\nname: alpha\ndescription: Alpha desc\n---\nbody\n")
	writeTestSkill(t, filepath.Join(dotRoot, "sys-one"), "---\nname: sys-one\ndescription: System skill\n---\nbody\n")

	flat := ScanAssistantSkills(SkillScanOptions{
		Roots:                     []string{root1, root2, dotRoot},
		ExcludeUserInvocableFalse: true,
		ExcludeDisableSlash:       true,
		RequireDescription:        true,
	})
	wantFlat := []AssistantSkill{
		{Name: "alpha", Description: "Alpha desc"},
		{Name: "sys-one", Description: "System skill"},
		{Name: "Zeta", Description: "First zeta"},
	}
	if len(flat) != len(wantFlat) {
		t.Fatalf("flat = %+v, want %+v", flat, wantFlat)
	}
	for i := range wantFlat {
		if flat[i] != wantFlat[i] {
			t.Fatalf("flat[%d] = %+v, want %+v", i, flat[i], wantFlat[i])
		}
	}

	recursive := ScanAssistantSkills(SkillScanOptions{
		Roots:     []string{root1},
		Recursive: true,
	})
	var names []string
	for _, s := range recursive {
		names = append(names, s.Name)
	}
	joined := strings.Join(names, ",")
	if !strings.Contains(joined, "nested") || strings.Contains(joined, "trashed") || strings.Contains(joined, "sys-one") {
		t.Fatalf("recursive names = %v, want nested included and dot dirs skipped", names)
	}
}

func TestScanAssistantSkillsSymlinksBoundsAndSanitization(t *testing.T) {
	root := t.TempDir()
	external := t.TempDir()

	writeTestSkill(t, filepath.Join(external, "target"), "---\ndescription: \"Line 1\\n\\tLine 2\\0\\e\\u200b   end\"\n---\nbody\n")
	if err := os.Symlink(filepath.Join(external, "target"), filepath.Join(root, "linked-skill")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(external, "missing"), filepath.Join(root, "broken-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, filepath.Join(root, "self-loop")); err != nil {
		t.Fatal(err)
	}

	longName := strings.Repeat("n", 150)
	longDesc := strings.Repeat("d", 600)
	hugeBody := strings.Repeat("x", 128<<10)
	writeTestSkill(t, filepath.Join(root, "huge"), "---\nname: "+longName+"\ndescription: "+longDesc+"\n---\n"+hugeBody+"\n")
	writeTestSkill(t, filepath.Join(root, "bad-yaml"), "---\nname: [unclosed\n---\nbody\n")

	if err := os.MkdirAll(filepath.Join(root, "dir-as-file", "SKILL.md"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := ScanAssistantSkills(SkillScanOptions{
		Roots:     []string{root},
		Recursive: true,
	})
	if len(got) != 2 {
		t.Fatalf("got %d skills (%+v), want 2", len(got), got)
	}

	var linked, huge *AssistantSkill
	for i := range got {
		if got[i].Name == "linked-skill" {
			linked = &got[i]
		} else {
			huge = &got[i]
		}
	}
	if linked == nil || linked.Description != "Line 1 Line 2 end" {
		t.Fatalf("linked = %+v", linked)
	}
	if huge == nil || utf8.RuneCountInString(huge.Name) != maxAssistantSkillNameRunes || utf8.RuneCountInString(huge.Description) != maxAssistantSkillDescRunes {
		t.Fatalf("huge lengths = (%d, %d)", utf8.RuneCountInString(huge.Name), utf8.RuneCountInString(huge.Description))
	}
}

func TestScanAssistantSkillsDirectRootIgnoreAndDisable(t *testing.T) {
	direct := t.TempDir()
	ignored := t.TempDir()
	writeTestSkill(t, direct, "---\nname: direct-one\ndescription: Direct root\n---\nbody\n")
	writeTestSkill(t, filepath.Join(direct, "examples", "nested-example"), "---\nname: nested-example\ndescription: Must not descend into skill dir\n---\nbody\n")
	writeTestSkill(t, filepath.Join(ignored, "skip-me"), "---\nname: skip-me\ndescription: Ignored root\n---\nbody\n")

	got := ScanAssistantSkills(SkillScanOptions{
		Roots:           []string{direct, ignored},
		Recursive:       true,
		AllowDirectRoot: true,
		IgnoreDirs:      []string{ignored},
	})
	if len(got) != 1 || got[0].Name != "direct-one" {
		t.Fatalf("got = %+v, want only direct-one", got)
	}

	disabled := ScanAssistantSkills(SkillScanOptions{
		Roots:           []string{direct},
		AllowDirectRoot: true,
		DisabledNames:   map[string]bool{"DIRECT-ONE": true},
	})
	if len(disabled) != 0 {
		t.Fatalf("disabled = %+v, want empty", disabled)
	}
}

func TestScanAssistantSkillsExcludedHigherPrecedenceShadowsLower(t *testing.T) {
	high := t.TempDir()
	low := t.TempDir()

	writeTestSkill(t, filepath.Join(high, "shadow-user"), "---\nname: Shadow-User\ndescription: Hidden high\nuser-invocable: false\n---\nbody\n")
	writeTestSkill(t, filepath.Join(high, "shadow-slash"), "---\nname: Shadow-Slash\ndescription: No slash high\ndisable-slash-command: true\n---\nbody\n")
	writeTestSkill(t, filepath.Join(high, "shadow-fallback"), "---\ndescription: Fallback name hidden\nuser-invocable: false\n---\nbody\n")

	writeTestSkill(t, filepath.Join(low, "shadow-user"), "---\nname: shadow-user\ndescription: Visible low\n---\nbody\n")
	writeTestSkill(t, filepath.Join(low, "shadow-slash"), "---\nname: shadow-slash\ndescription: Slash low\n---\nbody\n")
	writeTestSkill(t, filepath.Join(low, "shadow-fallback"), "---\nname: SHADOW-FALLBACK\ndescription: Visible fallback low\n---\nbody\n")
	writeTestSkill(t, filepath.Join(low, "kept"), "---\nname: kept\ndescription: Still visible\n---\nbody\n")

	got := ScanAssistantSkills(SkillScanOptions{
		Roots:                     []string{high, low},
		ExcludeUserInvocableFalse: true,
		ExcludeDisableSlash:       true,
	})
	if len(got) != 1 || got[0] != (AssistantSkill{Name: "kept", Description: "Still visible"}) {
		t.Fatalf("got = %+v, want only kept", got)
	}
}

func TestUnmarshalJSONC(t *testing.T) {
	type sample struct {
		URL   string   `json:"url"`
		Paths []string `json:"paths"`
	}

	raw := "\xef\xbb\xbf{\n  // line comment\n  \"url\": \"https://example.com/a/*not comment*/\\\"quoted\\\"\",\n  /* block\n     comment */\n  \"paths\": [\"a\", \"b\",],\n}\n"
	buf := []byte(raw)
	var got sample
	if err := UnmarshalJSONC(buf, &got); err != nil {
		t.Fatalf("UnmarshalJSONC valid input failed: %v", err)
	}
	if got.URL != `https://example.com/a/*not comment*/"quoted"` {
		t.Fatalf("URL = %q", got.URL)
	}
	if !slices.Equal(got.Paths, []string{"a", "b"}) {
		t.Fatalf("Paths = %q", got.Paths)
	}
	if string(buf) != raw {
		t.Fatalf("UnmarshalJSONC mutated input buffer: got %q", string(buf))
	}

	invalidCases := []struct {
		name  string
		input string
	}{
		{name: "empty", input: ""},
		{name: "comments only", input: "// nothing else\n/* still nothing */"},
		{name: "unclosed block comment", input: "{\"url\":\"a\" /* unclosed"},
		{name: "unclosed string", input: "{\"url\":\"unclosed}"},
		{name: "malformed syntax", input: "{invalid}"},
		{name: "double trailing comma", input: "{\"paths\":[\"a\",,]}"},
		{name: "trailing tokens", input: "{\"url\":\"a\"} extra"},
		{name: "type mismatch", input: "[\"not\", \"an\", \"object\"]"},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			var dst sample
			if err := UnmarshalJSONC([]byte(tc.input), &dst); err == nil {
				t.Fatalf("UnmarshalJSONC(%q) = nil, want error", tc.input)
			}
		})
	}
}

func TestFindAssistantSkill(t *testing.T) {
	skills := AssistantSkillsFunc(func() []AssistantSkill {
		return []AssistantSkill{{Name: "dev-cockpit-git", Description: "git proxy"}}
	})
	if s, ok := FindAssistantSkill(skills, "dev-cockpit-git"); !ok || s.Description != "git proxy" {
		t.Fatalf("FindAssistantSkill hit = (%+v, %v)", s, ok)
	}
	if _, ok := FindAssistantSkill(skills, "missing"); ok {
		t.Fatal("FindAssistantSkill should miss unknown skill")
	}
	if _, ok := FindAssistantSkill(nil, "dev-cockpit-git"); ok {
		t.Fatal("FindAssistantSkill(nil) should return false")
	}
}
