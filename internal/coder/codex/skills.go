package codex

import (
	"path/filepath"

	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/filesystem"
)

type assistantSkills struct {
	home      string
	codexHome string
}

func (s assistantSkills) List() []coder.AssistantSkill {
	codexRoot := s.codexHome
	if codexRoot == "" {
		codexRoot = codexHome()
	}
	home := s.home
	if home == "" {
		home = userHomeDir()
	}
	return coder.ScanAssistantSkills(coder.SkillScanOptions{
		Roots: []string{
			filepath.Join(codexRoot, "skills"),
			filepath.Join(home, ".agents", "skills"),
			filepath.Join(codexRoot, "skills", ".system"),
		},
		Recursive: true,
	})
}

func userHomeDir() string {
	home, err := filesystem.HomeDir()
	if err != nil {
		return "/root"
	}
	return home
}
