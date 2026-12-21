package claude

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/marein/dev-cockpit/internal/coder"
)

type assistantSkills struct {
	home string
}

func (s assistantSkills) List() []coder.AssistantSkill {
	return coder.ScanAssistantSkills(coder.SkillScanOptions{
		Roots:                     []string{filepath.Join(claudeConfigDir(s.home), "skills")},
		ExcludeUserInvocableFalse: true,
	})
}

func claudeConfigDir(home string) string {
	if dir := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); dir != "" {
		return dir
	}
	return filepath.Join(home, ".claude")
}
