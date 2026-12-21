package antigravity

import (
	"path/filepath"

	"github.com/marein/dev-cockpit/internal/coder"
)

type assistantSkills struct {
	root string
}

func (s assistantSkills) List() []coder.AssistantSkill {
	root := s.root
	if root == "" {
		root = geminiRoot()
	}
	return coder.ScanAssistantSkills(coder.SkillScanOptions{
		Roots: []string{
			filepath.Join(root, configDir, "skills"),
			filepath.Join(root, appDir, "builtin", "skills"),
		},
		ExcludeDisableSlash: true,
		DisabledNames:       reservedSlashCommands,
	})
}

// reservedSlashCommands are agy's built in CLI commands (verified on 1.6.1).
// Print mode runs them as local reports or rejects them, so they stay hidden
// and keep --disable-slash-commands even if a skill shares the name.
var reservedSlashCommands = map[string]bool{
	"add-dir":        true,
	"agents":         true,
	"artifact":       true,
	"btw":            true,
	"bug":            true,
	"changelog":      true,
	"clear":          true,
	"codesearch":     true,
	"compact":        true,
	"config":         true,
	"context":        true,
	"copy":           true,
	"cost":           true,
	"credits":        true,
	"detach":         true,
	"diff":           true,
	"doctor":         true,
	"effort":         true,
	"exit":           true,
	"fast":           true,
	"feedback":       true,
	"fork":           true,
	"help":           true,
	"hooks":          true,
	"init":           true,
	"keybindings":    true,
	"login":          true,
	"logout":         true,
	"mcp":            true,
	"memory":         true,
	"model":          true,
	"name":           true,
	"new":            true,
	"open":           true,
	"permissions":    true,
	"plugin":         true,
	"plugins":        true,
	"projects":       true,
	"quit":           true,
	"quota":          true,
	"record":         true,
	"remote-control": true,
	"rename":         true,
	"reset":          true,
	"resume":         true,
	"rewind":         true,
	"sandbox":        true,
	"search":         true,
	"settings":       true,
	"skills":         true,
	"status":         true,
	"tasks":          true,
	"theme":          true,
	"thinking":       true,
	"title":          true,
	"update":         true,
	"upgrade":        true,
	"usage":          true,
	"voice":          true,
}
