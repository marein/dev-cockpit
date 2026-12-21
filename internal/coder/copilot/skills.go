package copilot

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/marein/dev-cockpit/internal/coder"
)

type assistantSkills struct {
	home string
}

type copilotSkillConfig struct {
	SkillDirectories       []string `json:"skillDirectories"`
	IgnoredSkillsLocations []string `json:"ignoredSkillsLocations"`
	DisabledSkills         []string `json:"disabledSkills"`
}

func (s assistantSkills) List() []coder.AssistantSkill {
	envHome := strings.TrimSpace(os.Getenv("COPILOT_HOME"))
	copilotHome := envHome
	var roots []string
	if envHome != "" {
		roots = append(roots, filepath.Join(envHome, "skills"))
	} else {
		copilotHome = filepath.Join(s.home, ".copilot")
		roots = append(roots,
			filepath.Join(copilotHome, "skills"),
			filepath.Join(s.home, ".agents", "skills"),
		)
	}

	if raw := strings.TrimSpace(os.Getenv("COPILOT_SKILLS_DIRS")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if dir := coder.ExpandSkillHome(part, s.home); dir != "" {
				roots = append(roots, dir)
			}
		}
	}

	cfg := readCopilotSkillConfig(copilotHome)
	for _, raw := range cfg.SkillDirectories {
		if dir := coder.ExpandSkillHome(raw, s.home); dir != "" {
			roots = append(roots, dir)
		}
	}

	var ignored []string
	for _, raw := range cfg.IgnoredSkillsLocations {
		if dir := coder.ExpandSkillHome(raw, s.home); dir != "" {
			ignored = append(ignored, dir)
		}
	}

	var disabled map[string]bool
	if len(cfg.DisabledSkills) > 0 {
		disabled = make(map[string]bool, len(cfg.DisabledSkills))
		for _, name := range cfg.DisabledSkills {
			if key := strings.ToLower(strings.TrimSpace(name)); key != "" {
				disabled[key] = true
			}
		}
	}

	return coder.ScanAssistantSkills(coder.SkillScanOptions{
		Roots:                     roots,
		Recursive:                 true,
		AllowDirectRoot:           true,
		ExcludeUserInvocableFalse: true,
		IgnoreDirs:                ignored,
		DisabledNames:             disabled,
	})
}

func readCopilotSkillConfig(copilotHome string) copilotSkillConfig {
	primary := parseCopilotSkillConfig(filepath.Join(copilotHome, "settings.json"))
	fallback := parseCopilotSkillConfig(filepath.Join(copilotHome, "config.json"))
	if len(primary.SkillDirectories) == 0 {
		primary.SkillDirectories = fallback.SkillDirectories
	}
	if len(primary.IgnoredSkillsLocations) == 0 {
		primary.IgnoredSkillsLocations = fallback.IgnoredSkillsLocations
	}
	if len(primary.DisabledSkills) == 0 {
		primary.DisabledSkills = fallback.DisabledSkills
	}
	return primary
}

func parseCopilotSkillConfig(path string) copilotSkillConfig {
	data, ok := coder.ReadBoundedConfigFile(path)
	if !ok {
		return copilotSkillConfig{}
	}
	var cfg copilotSkillConfig
	if err := coder.UnmarshalJSONC(data, &cfg); err != nil {
		return copilotSkillConfig{}
	}
	return cfg
}
