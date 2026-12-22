package opencode

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/markdown"
	"gopkg.in/yaml.v3"
)

const (
	// skillScanDepth is how far below a source opencode looks (2.6.4).
	skillScanDepth = 6
	// skillScanDirs bounds one source, links can lead in circles.
	skillScanDirs = 2048
)

var (
	configFiles      = []string{"opencode.json", "opencode.jsonc"}
	skillIgnoredDirs = []string{"node_modules", ".git", ".venv", "venv", "__pycache__"}
	configEnv        = regexp.MustCompile(`\{env:([^}]+)\}`)
	frontMatterLine  = regexp.MustCompile(`^([a-zA-Z_][a-zA-Z0-9_]*)\s*:\s*(.*)$`)
)

type assistantSkills struct {
	home      string
	configDir string
}

func (s assistantSkills) List() []coder.AssistantSkill {
	return s.ListIn("")
}

// ListIn lists the skills opencode finds on disk for a session in workdir. An
// empty workdir leaves out what depends on it. A later source overrides an
// earlier one, a skill is known by its folder and not by its front matter.
func (s assistantSkills) ListIn(workdir string) []coder.AssistantSkill {
	byName := make(map[string]coder.AssistantSkill)
	for _, source := range s.sources(workdir) {
		for _, path := range skillFiles(source) {
			if skill, ok := readSkill(source, path); ok {
				byName[skill.Name] = skill
			}
		}
	}
	out := make([]coder.AssistantSkill, 0, len(byName))
	for _, skill := range byName {
		out = append(out, skill)
	}
	slices.SortFunc(out, func(a, b coder.AssistantSkill) int {
		if order := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); order != 0 {
			return order
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// sources are the folders opencode loads skills from, in its order. A folder
// named twice keeps its first place.
func (s assistantSkills) sources(workdir string) []string {
	home := s.home
	if home == "" {
		home = homeDir()
	}
	cfgDir := s.configDir
	if cfgDir == "" {
		cfgDir = configDir()
	}
	parents := projectDirs(workdir)

	var out []string
	add := func(dir string) {
		if !slices.Contains(out, dir) {
			out = append(out, dir)
		}
	}
	compatible := []string{".claude", ".agents"}
	if envTruthy("OPENCODE_DISABLE_CLAUDE_CODE") || envTruthy("OPENCODE_DISABLE_CLAUDE_CODE_SKILLS") {
		compatible = compatible[1:]
	}
	for _, name := range compatible {
		for _, dir := range append([]string{home}, parents...) {
			add(filepath.Join(dir, name, "skills"))
		}
	}

	configDirs := []string{cfgDir}
	for _, dir := range parents {
		configDirs = append(configDirs, filepath.Join(dir, ".opencode"))
	}
	for _, dir := range configDirs {
		add(filepath.Join(dir, "skill"))
		add(filepath.Join(dir, "skills"))
	}

	var configs []string
	addConfigs := func(dir string) {
		for _, name := range configFiles {
			configs = append(configs, filepath.Join(dir, name))
		}
	}
	addConfigs(cfgDir)
	if explicit := os.Getenv("OPENCODE_CONFIG"); explicit != "" {
		configs = append(configs, explicit)
	}
	for _, dir := range parents {
		addConfigs(dir)
	}
	for _, dir := range configDirs[1:] {
		addConfigs(dir)
	}
	for _, config := range configs {
		for _, entry := range configuredSkills(config) {
			if dir, ok := skillFolder(entry, home, workdir); ok {
				add(dir)
			}
		}
	}
	return out
}

// projectDirs are workdir and every directory above it, the outermost first.
func projectDirs(workdir string) []string {
	if workdir == "" || envTruthy("OPENCODE_DISABLE_PROJECT_CONFIG") {
		return nil
	}
	var out []string
	for dir := filepath.Clean(workdir); ; dir = filepath.Dir(dir) {
		out = append(out, dir)
		if dir == filepath.Dir(dir) {
			break
		}
	}
	slices.Reverse(out)
	return out
}

// configuredSkills reads the skills of one config file, the list or the
// object with paths of version 1, which opencode 2 still reads.
func configuredSkills(path string) []string {
	data, ok := coder.ReadBoundedConfigFile(path)
	if !ok {
		return nil
	}
	data = configEnv.ReplaceAllFunc(data, func(match []byte) []byte {
		value, _ := json.Marshal(os.Getenv(string(configEnv.FindSubmatch(match)[1])))
		return value[1 : len(value)-1]
	})
	var cfg struct {
		Skills any `json:"skills"`
	}
	if coder.UnmarshalJSONC(data, &cfg) != nil {
		return nil
	}
	if object, ok := cfg.Skills.(map[string]any); ok {
		cfg.Skills = object["paths"]
	}
	list, _ := cfg.Skills.([]any)
	var out []string
	for _, item := range list {
		if entry, ok := item.(string); ok {
			out = append(out, entry)
		}
	}
	return out
}

// skillFolder resolves one entry of a config. opencode reads a relative one
// from the session's directory, whichever file names it.
func skillFolder(entry, home, workdir string) (string, bool) {
	if address, err := url.Parse(entry); err == nil && (address.Scheme == "http" || address.Scheme == "https") {
		return "", false
	}
	if rest, ok := strings.CutPrefix(entry, "~/"); ok {
		return filepath.Join(home, rest), true
	}
	if filepath.IsAbs(entry) {
		return filepath.Clean(entry), true
	}
	if workdir == "" {
		return "", false
	}
	return filepath.Join(workdir, entry), true
}

// skillFiles finds the skills of one source: a SKILL.md, which ends the search
// below its folder, and the Markdown files right in the source.
func skillFiles(source string) []string {
	type folder struct {
		path  string
		depth int
	}
	var out []string
	queue := []folder{{path: source}}
	for i := 0; i < len(queue) && i < skillScanDirs; i++ {
		dir := queue[i]
		entries, err := os.ReadDir(dir.path)
		if err != nil {
			continue
		}
		var files, below []string
		found := false
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") || slices.Contains(skillIgnoredDirs, name) {
				continue
			}
			path := filepath.Join(dir.path, name)
			info, err := os.Stat(path)
			switch {
			case err != nil:
			case info.IsDir():
				below = append(below, path)
			case info.Mode().IsRegular() && name == "SKILL.md":
				found = true
			case info.Mode().IsRegular() && strings.HasSuffix(name, ".md"):
				files = append(files, path)
			}
		}
		if found {
			out = append(out, filepath.Join(dir.path, "SKILL.md"))
			continue
		}
		if dir.depth == 0 {
			out = append(out, files...)
		}
		if dir.depth < skillScanDepth {
			for _, path := range below {
				queue = append(queue, folder{path: path, depth: dir.depth + 1})
			}
		}
	}
	slices.Sort(out)
	return out
}

func readSkill(source, path string) (coder.AssistantSkill, bool) {
	data, ok := coder.ReadBoundedSkillFile(path)
	if !ok || len(data) == 0 {
		return coder.AssistantSkill{}, false
	}
	name := filepath.Base(filepath.Dir(path))
	if filepath.Dir(path) == source && filepath.Base(path) != "SKILL.md" {
		name = strings.TrimSuffix(filepath.Base(path), ".md")
	}
	meta, _ := markdown.SplitFrontMatter(data)
	var front map[string]any
	if yaml.Unmarshal(meta, &front) != nil && yaml.Unmarshal(quoteColons(meta), &front) != nil {
		return coder.AssistantSkill{}, false
	}
	for _, key := range []string{"name", "description"} {
		if value, set := front[key]; set {
			if _, text := value.(string); !text {
				return coder.AssistantSkill{}, false
			}
		}
	}
	description, _ := front["description"].(string)
	return coder.NewAssistantSkill(name, description)
}

// quoteColons repairs front matter the way opencode does before it gives up:
// a plain value with a colon in it, like "Use when: ...", is no valid YAML.
func quoteColons(meta []byte) []byte {
	lines := strings.Split(string(meta), "\n")
	for i, line := range lines {
		match := frontMatterLine.FindStringSubmatch(strings.TrimSuffix(line, "\r"))
		if match == nil || !strings.Contains(match[2], ":") || strings.ContainsAny(match[2][:1], `"'[{`) {
			continue
		}
		var alone map[string]any
		if yaml.Unmarshal([]byte(line), &alone) != nil {
			lines[i] = match[1] + ": |-\n  " + strings.TrimSpace(match[2])
		}
	}
	return []byte(strings.Join(lines, "\n"))
}

func envTruthy(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true":
		return true
	default:
		return false
	}
}
