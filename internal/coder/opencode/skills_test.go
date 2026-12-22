package opencode

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

type skillRig struct {
	t                     *testing.T
	home, config, workdir string
}

func newSkillRig(t *testing.T) skillRig {
	t.Helper()
	root := t.TempDir()
	r := skillRig{t: t, home: filepath.Join(root, "home"), workdir: filepath.Join(root, "up", "work")}
	r.config = filepath.Join(r.home, "xdg", "opencode")
	t.Setenv("HOME", r.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(r.home, "xdg"))
	for _, key := range []string{
		"OPENCODE_CONFIG",
		"OPENCODE_DISABLE_CLAUDE_CODE",
		"OPENCODE_DISABLE_CLAUDE_CODE_SKILLS",
		"OPENCODE_DISABLE_PROJECT_CONFIG",
	} {
		t.Setenv(key, "")
	}
	return r
}

func (r skillRig) write(path, content string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r skillRig) skill(dir, description string) {
	r.t.Helper()
	r.write(filepath.Join(dir, "SKILL.md"), "---\nname: "+filepath.Base(dir)+"\ndescription: "+description+"\n---\nbody\n")
}

func (r skillRig) want(want map[string]string) {
	r.t.Helper()
	got := make(map[string]string)
	for _, skill := range New("", nil).assistantSkills.(coder.WorkspaceSkills).ListIn(r.workdir) {
		got[skill.Name] = skill.Description
	}
	for name, description := range want {
		if have, ok := got[name]; !ok || have != description {
			r.t.Errorf("%s = %q, listed %v, want %q", name, have, ok, description)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			r.t.Errorf("%s is listed", name)
		}
	}
}

func TestSkillsOfTheConfigList(t *testing.T) {
	r := newSkillRig(t)
	absolute := filepath.Join(r.home, "absolute")
	r.skill(filepath.Join(r.home, "tilde", "from-tilde"), "Tilde")
	r.skill(filepath.Join(absolute, "from-absolute"), "Absolute")
	r.skill(filepath.Join(r.home, "env", "from-env"), "Env")
	r.skill(filepath.Join(r.workdir, "team", "from-workdir"), "Workdir")
	r.skill(filepath.Join(r.config, "team", "from-config-dir"), "Not read by opencode")
	r.skill(filepath.Join(r.home, "direct"), "The source is a skill")

	r.write(filepath.Join(r.config, "opencode.jsonc"), `{
  // comment
  "skills": ["~/tilde", "`+absolute+`", "{env:HOME}/env", "./team", "`+filepath.Join(r.home, "direct")+`", "https://example.com/skills/", 5,],
}`)
	want := map[string]string{
		"from-tilde":    "Tilde",
		"from-absolute": "Absolute",
		"from-env":      "Env",
		"from-workdir":  "Workdir",
		"direct":        "The source is a skill",
	}
	r.want(want)

	r.write(filepath.Join(r.config, "opencode.jsonc"), `{"skills": {"paths": ["~/tilde", "./team"], "urls": ["https://example.com/skills/"]}}`)
	r.want(map[string]string{"from-tilde": "Tilde", "from-workdir": "Workdir"})

	r.write(filepath.Join(r.config, "opencode.json"), `{"skills": ["`+absolute+`"]}`)
	r.want(map[string]string{"from-tilde": "Tilde", "from-workdir": "Workdir", "from-absolute": "Absolute"})

	r.write(filepath.Join(r.config, "opencode.jsonc"), "{invalid /* unclosed")
	r.want(map[string]string{"from-absolute": "Absolute"})
}

// The order is the one of opencode 2.6.4, read off /api/skill.
func TestLaterSkillSourcesWin(t *testing.T) {
	r := newSkillRig(t)
	up := filepath.Dir(r.workdir)
	json := filepath.Join(r.home, "json")
	jsonc := filepath.Join(r.home, "jsonc")
	explicit := filepath.Join(r.home, "explicit")
	project := filepath.Join(r.home, "project")
	dotProject := filepath.Join(r.home, "dot-project")
	order := []string{
		filepath.Join(r.home, ".claude", "skills"),
		filepath.Join(up, ".claude", "skills"),
		filepath.Join(r.home, ".agents", "skills"),
		filepath.Join(up, ".agents", "skills"),
		filepath.Join(r.workdir, ".agents", "skills"),
		filepath.Join(r.config, "skill"),
		filepath.Join(r.config, "skills"),
		filepath.Join(up, ".opencode", "skill"),
		filepath.Join(up, ".opencode", "skills"),
		filepath.Join(r.workdir, ".opencode", "skills"),
		json,
		jsonc,
		explicit,
		project,
		dotProject,
	}
	r.write(filepath.Join(r.config, "opencode.json"), `{"skills": ["`+json+`"]}`)
	r.write(filepath.Join(r.config, "opencode.jsonc"), `{"skills": ["`+jsonc+`", "`+json+`"]}`)
	r.write(filepath.Join(r.home, "explicit.json"), `{"skills": ["`+explicit+`"]}`)
	r.write(filepath.Join(up, "opencode.json"), `{"skills": ["`+project+`"]}`)
	r.write(filepath.Join(up, ".opencode", "opencode.json"), `{"skills": ["`+dotProject+`"]}`)
	t.Setenv("OPENCODE_CONFIG", filepath.Join(r.home, "explicit.json"))

	for _, dir := range order {
		r.skill(filepath.Join(dir, "shared"), dir)
		r.want(map[string]string{"shared": dir})
	}

	for _, dir := range []string{"a", "b"} {
		r.skill(filepath.Join(dotProject, dir, "twice"), dir)
	}
	r.want(map[string]string{"shared": dotProject, "twice": "b"})
}

func TestSkillFilesOpenCodeReads(t *testing.T) {
	r := newSkillRig(t)
	skills := filepath.Join(r.config, "skills")
	r.write(filepath.Join(skills, "folder", "SKILL.md"), "---\nname: other\ndescription: The folder names it\n---\nbody\n")
	r.write(filepath.Join(skills, "folder", "below", "SKILL.md"), "body\n")
	r.write(filepath.Join(skills, "bare", "SKILL.md"), "body\n")
	r.write(filepath.Join(skills, "empty", "SKILL.md"), "")
	r.write(filepath.Join(skills, "colon", "SKILL.md"), "---\nname: colon\ndescription: Use when: it breaks\n---\nbody\n")
	r.write(filepath.Join(skills, "broken", "SKILL.md"), "---\nname: [a\n---\nbody\n")
	r.write(filepath.Join(skills, "number", "SKILL.md"), "---\ndescription: 5\n---\nbody\n")
	r.write(filepath.Join(skills, "unset", "SKILL.md"), "---\ndescription:\n---\nbody\n")
	r.write(filepath.Join(skills, "with space", "SKILL.md"), "body\n")
	r.write(filepath.Join(skills, "flat.md"), "---\ndescription: Right in the source\n---\nbody\n")
	r.write(filepath.Join(skills, "group", "notes.md"), "body\n")
	r.skill(filepath.Join(skills, ".trash", "hidden"), "Hidden")
	r.skill(filepath.Join(skills, "node_modules", "package"), "Package")
	r.skill(filepath.Join(skills, "1", "2", "3", "4", "5", "deep"), "Depth 6")
	r.skill(filepath.Join(skills, "1", "2", "3", "4", "5", "6", "deeper"), "Depth 7")
	for link, target := range map[string]string{"alias": "folder", "loop": "."} {
		if err := os.Symlink(target, filepath.Join(skills, link)); err != nil {
			t.Fatal(err)
		}
	}
	r.want(map[string]string{
		"folder": "The folder names it",
		"alias":  "The folder names it",
		"bare":   "",
		"colon":  "Use when: it breaks",
		"flat":   "Right in the source",
		"deep":   "Depth 6",
	})
}

func TestSkillSwitchesOfOpenCode(t *testing.T) {
	r := newSkillRig(t)
	r.skill(filepath.Join(r.home, ".claude", "skills", "claude"), "Claude")
	r.skill(filepath.Join(r.home, ".agents", "skills", "agents"), "Agents")
	r.skill(filepath.Join(r.workdir, ".opencode", "skills", "project"), "Project")
	r.want(map[string]string{"claude": "Claude", "agents": "Agents", "project": "Project"})

	for _, key := range []string{"OPENCODE_DISABLE_CLAUDE_CODE", "OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"} {
		t.Setenv(key, "1")
		r.want(map[string]string{"agents": "Agents", "project": "Project"})
		t.Setenv(key, "")
	}

	t.Setenv("OPENCODE_DISABLE_PROJECT_CONFIG", "true")
	r.want(map[string]string{"claude": "Claude", "agents": "Agents"})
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
