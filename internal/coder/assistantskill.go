package coder

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/markdown"
	"github.com/tailscale/hujson"
	"gopkg.in/yaml.v3"
)

const (
	maxSkillFileBytes          = 64 << 10
	maxSkillConfigBytes        = 256 << 10
	maxAssistantSkillNameRunes = assistant.MaxSlashSkillNameRunes
	maxAssistantSkillDescRunes = 512
	maxSkillScanDepth          = 8
	maxSkillScanDirs           = 2048
	maxAssistantSkills         = 1024
)

type AssistantSkill struct {
	Name        string
	Description string
}

type AssistantSkills interface {
	List() []AssistantSkill
}

// WorkspaceSkills is an AssistantSkills whose list depends on the directory
// the assistant's turns run in.
type WorkspaceSkills interface {
	ListIn(workdir string) []AssistantSkill
}

type AssistantSkillsFunc func() []AssistantSkill

func (f AssistantSkillsFunc) List() []AssistantSkill {
	if f == nil {
		return nil
	}
	return f()
}

func ParseSlashSkill(prompt string) (name, rest string, ok bool) {
	return assistant.ParseSlashSkill(prompt)
}

func FindAssistantSkill(skills AssistantSkills, name string) (AssistantSkill, bool) {
	if skills == nil || name == "" {
		return AssistantSkill{}, false
	}
	for _, skill := range skills.List() {
		if skill.Name == name {
			return skill, true
		}
	}
	return AssistantSkill{}, false
}

type SkillScanOptions struct {
	Roots                     []string
	Recursive                 bool
	AllowDirectRoot           bool
	ExcludeUserInvocableFalse bool
	ExcludeDisableSlash       bool
	IgnoreDirs                []string
	DisabledNames             map[string]bool
}

type assistantSkillFrontMatter struct {
	Name                string `yaml:"name"`
	Description         string `yaml:"description"`
	UserInvocable       *bool  `yaml:"user-invocable"`
	DisableSlashCommand bool   `yaml:"disable-slash-command"`
}

func ScanAssistantSkills(opts SkillScanOptions) []AssistantSkill {
	ignored := buildIgnoredDirs(opts.IgnoreDirs)
	disabled := make(map[string]bool, len(opts.DisabledNames))
	for name, off := range opts.DisabledNames {
		if off {
			if key := strings.ToLower(strings.TrimSpace(name)); key != "" {
				disabled[key] = true
			}
		}
	}

	visited := make(map[string]bool)
	seen := make(map[string]bool)
	dirCount := 0
	var out []AssistantSkill

	var scanDir func(dir string, depth int, isRoot bool)
	scanDir = func(dir string, depth int, isRoot bool) {
		if len(out) >= maxAssistantSkills || dirCount >= maxSkillScanDirs || depth > maxSkillScanDepth {
			return
		}
		real, ok := canonicalSkillDir(dir)
		if !ok || isIgnoredSkillDir(dir, real, ignored) || visited[real] {
			return
		}
		visited[real] = true
		dirCount++

		if !isRoot || opts.AllowDirectRoot {
			skill, exists, keep := readAssistantSkill(filepath.Join(dir, standardSkillFileName), filepath.Base(dir), opts)
			if exists {
				if skill.Name != "" {
					key := strings.ToLower(skill.Name)
					if !seen[key] {
						seen[key] = true
						if keep && !disabled[key] {
							out = append(out, skill)
						}
					}
				}
				return
			}
		}

		if !isRoot && !opts.Recursive {
			return
		}

		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if len(out) >= maxAssistantSkills || dirCount >= maxSkillScanDirs {
				return
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
				continue
			}
			scanDir(filepath.Join(dir, name), depth+1, false)
		}
	}

	for _, root := range opts.Roots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		scanDir(root, 0, true)
	}

	SortAssistantSkills(out)
	return out
}

func SortAssistantSkills(skills []AssistantSkill) {
	slices.SortFunc(skills, func(a, b AssistantSkill) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Name, b.Name))
	})
}

func buildIgnoredDirs(dirs []string) []string {
	if len(dirs) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(dirs)*2)
	var out []string
	add := func(p string) {
		p = filepath.Clean(strings.TrimSpace(p))
		if p == "" || p == "." || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	for _, raw := range dirs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		add(raw)
		if real, err := filepath.EvalSymlinks(raw); err == nil {
			add(real)
		}
	}
	return out
}

func isIgnoredSkillDir(path, real string, ignored []string) bool {
	if len(ignored) == 0 {
		return false
	}
	clean := filepath.Clean(path)
	for _, ign := range ignored {
		if filesystem.IsUnder(clean, ign) || filesystem.IsUnder(real, ign) {
			return true
		}
	}
	return false
}

func canonicalSkillDir(path string) (string, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", false
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return filepath.Clean(path), true
	}
	return real, true
}

func readAssistantSkill(path, fallbackName string, opts SkillScanOptions) (skill AssistantSkill, exists, keep bool) {
	data, ok := readBoundedFile(path, maxSkillFileBytes)
	if !ok {
		return AssistantSkill{}, false, false
	}
	meta, _ := markdown.SplitFrontMatter(data)
	var fm assistantSkillFrontMatter
	if len(meta) > 0 {
		if err := yaml.Unmarshal(meta, &fm); err != nil {
			return AssistantSkill{}, true, false
		}
	}
	name := sanitizeSkillName(fm.Name)
	if !assistant.ValidSlashSkillName(name) {
		name = sanitizeSkillName(fallbackName)
	}
	if !assistant.ValidSlashSkillName(name) {
		return AssistantSkill{}, true, false
	}
	if opts.ExcludeUserInvocableFalse && fm.UserInvocable != nil && !*fm.UserInvocable {
		return AssistantSkill{Name: name}, true, false
	}
	if opts.ExcludeDisableSlash && fm.DisableSlashCommand {
		return AssistantSkill{Name: name}, true, false
	}
	return AssistantSkill{Name: name, Description: sanitizeSkillDescription(fm.Description)}, true, true
}

// NewAssistantSkill is a skill a coder read by its own rules. A name no message
// can start with is none.
func NewAssistantSkill(name, description string) (AssistantSkill, bool) {
	if !assistant.ValidSlashSkillName(name) {
		return AssistantSkill{}, false
	}
	return AssistantSkill{Name: name, Description: sanitizeSkillDescription(description)}, true
}

func ReadBoundedSkillFile(path string) ([]byte, bool) {
	return readBoundedFile(path, maxSkillFileBytes)
}

func ReadBoundedConfigFile(path string) ([]byte, bool) {
	return readBoundedFile(path, maxSkillConfigBytes)
}

func readBoundedFile(path string, limit int64) ([]byte, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return nil, false
	}
	return data, true
}

func sanitizeSkillName(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			continue
		}
		b.WriteRune(r)
	}
	return truncateRunes(strings.TrimSpace(b.String()), maxAssistantSkillNameRunes)
}

func sanitizeSkillDescription(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r == '\r' || r == '\n' || r == '\t' || r == '\v' || r == '\f':
			b.WriteByte(' ')
		case unicode.IsControl(r) || unicode.In(r, unicode.Cf) || !unicode.IsPrint(r):
			continue
		default:
			b.WriteRune(r)
		}
	}
	clean := strings.Join(strings.Fields(b.String()), " ")
	return truncateRunes(clean, maxAssistantSkillDescRunes)
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	count := 0
	for i := range s {
		if count == max {
			return s[:i]
		}
		count++
	}
	return s
}

func ExpandSkillHome(path, home string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if path == "~" {
		return home
	}
	if strings.HasPrefix(path, "~/") {
		return filepath.Join(home, path[2:])
	}
	return path
}

func UnmarshalJSONC(data []byte, dst any) error {
	// Standardize mutates its input buffer in place.
	trimmed := bytes.Clone(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	clean, err := hujson.Standardize(trimmed)
	if err != nil {
		return err
	}
	return json.Unmarshal(clean, dst)
}
