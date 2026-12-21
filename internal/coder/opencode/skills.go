package opencode

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/marein/dev-cockpit/internal/coder"
)

type assistantSkills struct {
	home      string
	configDir string
}

type opencodeSkillConfig struct {
	Skills struct {
		Paths *[]string `json:"paths"`
	} `json:"skills"`
}

func (s assistantSkills) List() []coder.AssistantSkill {
	home := s.home
	if home == "" {
		home = homeDir()
	}
	cfgDir := s.configDir
	if cfgDir == "" {
		cfgDir = configDir()
	}

	// OpenCode loads external, config and configured roots in order and lets
	// later roots override earlier ones, while keeping the first position of a
	// repeated path. Deduplicate in load order, then reverse for first win scan.
	var forward []string
	seen := make(map[string]bool)
	add := func(dir string) {
		if dir == "" {
			return
		}
		dir = filepath.Clean(dir)
		if dir == "." || seen[dir] {
			return
		}
		seen[dir] = true
		forward = append(forward, dir)
	}
	if !envTruthy("OPENCODE_DISABLE_EXTERNAL_SKILLS") {
		if !envTruthy("OPENCODE_DISABLE_CLAUDE_CODE_SKILLS") {
			add(filepath.Join(home, ".claude", "skills"))
		}
		add(filepath.Join(home, ".agents", "skills"))
	}
	add(filepath.Join(cfgDir, "skill"))
	add(filepath.Join(cfgDir, "skills"))
	for _, extra := range configuredSkillPaths(cfgDir, home) {
		add(extra)
	}
	slices.Reverse(forward)

	return coder.ScanAssistantSkills(coder.SkillScanOptions{
		Roots:              forward,
		Recursive:          true,
		AllowDirectRoot:    true,
		RequireDescription: true,
	})
}

func configuredSkillPaths(cfgDir, home string) []string {
	var rawPaths []string
	for _, name := range []string{"opencode.jsonc", "opencode.json"} {
		data, ok := coder.ReadBoundedConfigFile(filepath.Join(cfgDir, name))
		if !ok {
			continue
		}
		var cfg opencodeSkillConfig
		if err := coder.UnmarshalJSONC(data, &cfg); err != nil {
			continue
		}
		if cfg.Skills.Paths != nil {
			rawPaths = *cfg.Skills.Paths
			break
		}
	}
	if len(rawPaths) == 0 {
		return nil
	}
	out := make([]string, 0, len(rawPaths))
	for _, raw := range rawPaths {
		dir := coder.ExpandSkillHome(raw, home)
		if dir == "" {
			continue
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(cfgDir, dir)
		}
		out = append(out, filepath.Clean(dir))
	}
	return out
}

func envTruthy(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true":
		return true
	default:
		return false
	}
}
