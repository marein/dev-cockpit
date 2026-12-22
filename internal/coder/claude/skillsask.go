package claude

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/clirun"
	"github.com/marein/dev-cockpit/internal/coder"
)

const (
	skillsAskTimeout = 15 * time.Second
	maxSkillsAnswer  = 4 << 20
	skillsRequestID  = "skills"
)

// skillsAskArgs starts a session that ends with its input. It runs no hooks
// and starts no MCP servers, whatever the user's settings and plugins bring,
// and leaves no transcript.
var skillsAskArgs = []string{
	"-p",
	"--input-format", "stream-json",
	"--output-format", "stream-json",
	"--verbose",
	"--no-session-persistence",
	"--settings", `{"disableAllHooks":true}`,
	"--strict-mcp-config",
}

// skillsRequest is the handshake of claude's stream input. claude answers it
// with what it would take as a / command and starts no model turn (2.1.356).
const skillsRequest = `{"type":"control_request","request_id":"` + skillsRequestID + `","request":{"subtype":"initialize"}}` + "\n"

type claudeCommand struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// DescriptionEnding is the " (user)" claude appends to say where a command
	// comes from.
	DescriptionEnding string `json:"descriptionEnding"`
	Builtin           bool   `json:"builtin"`
}

func askSkills(ctx context.Context, workdir string) ([]coder.AssistantSkill, error) {
	cmd := exec.CommandContext(ctx, "claude", skillsAskArgs...)
	cmd.Dir = workdir
	cmd.Stdin = strings.NewReader(skillsRequest)
	clirun.KillsWholeGroup(cmd)
	out, err := coder.RunBounded(ctx, maxSkillsAnswer, cmd)
	if err != nil {
		return nil, err
	}
	return readSkillsAnswer(out)
}

func readSkillsAnswer(out string) ([]coder.AssistantSkill, error) {
	for line := range strings.Lines(out) {
		var record struct {
			Type     string `json:"type"`
			Response struct {
				Subtype   string `json:"subtype"`
				RequestID string `json:"request_id"`
				Response  struct {
					Commands []claudeCommand `json:"commands"`
				} `json:"response"`
			} `json:"response"`
		}
		if json.Unmarshal([]byte(line), &record) != nil || record.Type != "control_response" || record.Response.RequestID != skillsRequestID {
			continue
		}
		if record.Response.Subtype != "success" {
			return nil, errors.New("claude refused to list its commands")
		}
		return skillsOf(record.Response.Response.Commands)
	}
	return nil, errors.New("claude answered no list of its commands")
}

// skillsOf keeps what is not built into claude. A claude that marks no command
// as built in would pass /clear and the rest as skills, its list is refused.
// The prompts of an MCP server carry a space in their name and drop out there.
func skillsOf(commands []claudeCommand) ([]coder.AssistantSkill, error) {
	marked := false
	seen := make(map[string]bool)
	var skills []coder.AssistantSkill
	for _, command := range commands {
		if command.Builtin {
			marked = true
			continue
		}
		skill, ok := coder.NewAssistantSkill(command.Name, command.text())
		if !ok || seen[skill.Name] {
			continue
		}
		seen[skill.Name] = true
		skills = append(skills, skill)
	}
	if !marked {
		return nil, errors.New("the installed claude does not say which commands are built in")
	}
	coder.SortAssistantSkills(skills)
	return skills, nil
}

var claudeAngles = strings.NewReplacer("&lt;", "<", "&gt;", ">")

// text is the description as the skill has it: claude puts the plugin's name
// before it, where it comes from behind it, and escapes angle brackets.
func (c claudeCommand) text() string {
	text := strings.TrimSuffix(c.Description, c.DescriptionEnding)
	if plugin, _, ok := strings.Cut(c.Name, ":"); ok {
		text = strings.TrimPrefix(text, "("+plugin+") ")
	}
	return claudeAngles.Replace(text)
}
