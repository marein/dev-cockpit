package antigravity

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/markdown"
	"gopkg.in/yaml.v3"
)

// agy's custom agents are Markdown files below config/agents, either
// <name>.md or <name>/agent.md, one level deep. Their front matter carries the
// name agy calls the agent by and its description, both required (verified
// on 1.5.30 with `agy agents`: a file without either is left out, the name
// and not the file's name is what --agent takes).
type agentRepository struct {
	dir string
}

const nestedAgentFile = "agent.md"

// agentToolsKey is the front matter key that names an agent's tools. An agent
// without it gets almost none (verified on 1.5.30: no run_command, also with
// --dangerously-skip-permissions), and a wildcard is no tool name agy knows,
// so the cockpit writes the tools agy's default agent has into an agent saved
// without the key. They are agy's own names: an unknown one, or an alias of
// one already listed, keeps the agent from loading at all (all verified on
// 1.5.30). A list the user wrote stays as it is.
const agentToolsKey = "tools"

var defaultAgentTools = []string{
	"run_command", "read_file", "write_file", "edit_file", "search_web",
	"ask_question", "manage_task", "update_steps", "define_subagent",
	"invoke_subagent", "manage_subagents", "send_message", "schedule",
	"run_workflow", "generate_image",
}

func (r agentRepository) root() string {
	if resolved, err := filepath.EvalSymlinks(r.dir); err == nil {
		return resolved
	}
	return filepath.Clean(r.dir)
}

// List answers the agents agy loads, by name. Of two files naming the same
// agent the first in path order counts.
func (r agentRepository) List() []coder.Agent {
	root := r.root()
	flat, _ := filepath.Glob(filepath.Join(root, "*.md"))
	nested, _ := filepath.Glob(filepath.Join(root, "*", nestedAgentFile))
	paths := append(flat, nested...)
	sort.Strings(paths)
	var out []coder.Agent
	seen := map[string]bool{}
	for _, path := range paths {
		if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
			continue
		}
		agent, _, err := readAgent(path)
		if err != nil || seen[agent.ID] {
			continue
		}
		seen[agent.ID] = true
		out = append(out, agent)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].ID) < strings.ToLower(out[j].ID) })
	return out
}

func (r agentRepository) Options() []coder.AgentOption {
	opts := []coder.AgentOption{{Value: "", Label: "Default"}}
	for _, agent := range r.List() {
		opts = append(opts, coder.AgentOption{Value: agent.ID, Label: agent.ID})
	}
	return opts
}

func (r agentRepository) Find(rawID string) (coder.Agent, error) {
	id := strings.TrimSpace(rawID)
	if id == "" {
		return coder.Agent{}, errors.New("Agent identifier is required.")
	}
	for _, agent := range r.List() {
		if agent.ID == id {
			return agent, nil
		}
	}
	return coder.Agent{}, fmt.Errorf(`No agent "%s" was found.`, id)
}

func (r agentRepository) ValidateSelected(rawID string) (string, error) {
	id := strings.TrimSpace(rawID)
	for _, opt := range r.Options() {
		if opt.Value == id {
			return id, nil
		}
	}
	return "", fmt.Errorf(`Selected agent is not available: "%s".`, id)
}

// Save writes an agent the way agy reads it. An edit keeps the file it found
// the agent in, the name the agent has when the identifier only spells it
// the cockpit's way, and every other front matter key the file holds. A new
// agent and a renamed one land in <name>.md.
func (r agentRepository) Save(originalRawID, rawID, rawDesc, rawInstr string) (coder.AgentSaveResult, error) {
	id, err := coder.SanitizeAgentID(rawID)
	if err != nil {
		return coder.AgentSaveResult{}, err
	}
	desc := strings.TrimSpace(rawDesc)
	if desc == "" {
		return coder.AgentSaveResult{}, errors.New("Agent description is required.")
	}
	instructions := strings.TrimSpace(strings.ReplaceAll(rawInstr, "\r\n", "\n"))
	if instructions == "" {
		return coder.AgentSaveResult{}, errors.New("Agent instructions are required.")
	}
	root := r.root()
	var original *coder.Agent
	var rest []*yaml.Node
	if originalID := strings.TrimSpace(originalRawID); originalID != "" {
		agent, err := r.Find(originalID)
		if err != nil {
			return coder.AgentSaveResult{}, err
		}
		original = &agent
		if sanitized, err := coder.SanitizeAgentID(agent.ID); err == nil && sanitized == id {
			id = agent.ID
		}
		if _, rest, err = readAgent(agent.Path); err != nil {
			return coder.AgentSaveResult{}, err
		}
	}
	target := filepath.Join(root, id+".md")
	if original != nil && original.ID == id {
		target = original.Path
	}
	if !filesystem.IsUnder(target, root) {
		return coder.AgentSaveResult{}, fmt.Errorf("Refusing to write an agent outside %s.", r.dir)
	}
	for _, agent := range r.List() {
		if agent.ID == id && (original == nil || agent.Path != original.Path) {
			return coder.AgentSaveResult{}, fmt.Errorf(`Agent "%s" already exists.`, id)
		}
	}
	if _, err := os.Lstat(target); err == nil && (original == nil || original.Path != target) {
		return coder.AgentSaveResult{}, fmt.Errorf(`Agent "%s" already exists.`, id)
	}
	content, err := writeAgent(id, desc, instructions, withTools(rest))
	if err != nil {
		return coder.AgentSaveResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return coder.AgentSaveResult{}, err
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, content, 0o644); err != nil {
		return coder.AgentSaveResult{}, err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return coder.AgentSaveResult{}, err
	}
	if original != nil && original.Path != target {
		removeAgentFile(original.Path, root)
	}
	saved, err := r.Find(id)
	if err != nil {
		return coder.AgentSaveResult{}, err
	}
	return coder.AgentSaveResult{Saved: saved, Created: original == nil}, nil
}

func (r agentRepository) Delete(rawID string) (coder.Agent, error) {
	agent, err := r.Find(rawID)
	if err != nil {
		return coder.Agent{}, err
	}
	root := r.root()
	if !filesystem.IsUnder(agent.Path, root) {
		return coder.Agent{}, fmt.Errorf("Refusing to delete an agent outside %s.", r.dir)
	}
	if err := os.Remove(agent.Path); err != nil {
		return coder.Agent{}, err
	}
	removeEmptyAgentDir(agent.Path, root)
	return agent, nil
}

// removeAgentFile takes an agent's file away, and the folder of an
// <name>/agent.md agent with it once nothing else is left in it.
func removeAgentFile(path, root string) {
	if err := os.Remove(path); err == nil {
		removeEmptyAgentDir(path, root)
	}
}

func removeEmptyAgentDir(path, root string) {
	if dir := filepath.Dir(path); filepath.Base(path) == nestedAgentFile && filepath.Dir(dir) == root {
		_ = os.Remove(dir)
	}
}

// readAgent reads one agent file: the agent as the cockpit shows it and the
// front matter pairs beside name and description, in their order. A file
// whose name or description is missing, empty or no string is no agent.
func readAgent(path string) (coder.Agent, []*yaml.Node, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return coder.Agent{}, nil, err
	}
	meta, body := markdown.SplitFrontMatter(data)
	var doc yaml.Node
	if err := yaml.Unmarshal(meta, &doc); err != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return coder.Agent{}, nil, fmt.Errorf("agent file has no front matter: %s", path)
	}
	pairs := doc.Content[0].Content
	var name, description string
	var rest []*yaml.Node
	for i := 0; i+1 < len(pairs); i += 2 {
		key, value := pairs[i], pairs[i+1]
		switch key.Value {
		case "name":
			name = scalar(value)
		case "description":
			description = scalar(value)
		default:
			rest = append(rest, key, value)
		}
	}
	if name == "" || description == "" {
		return coder.Agent{}, nil, fmt.Errorf("agent file has no name or description: %s", path)
	}
	return coder.Agent{
		ID:           name,
		Description:  description,
		Instructions: strings.TrimSpace(string(body)),
		Path:         path,
	}, rest, nil
}

func scalar(node *yaml.Node) string {
	if node.Kind != yaml.ScalarNode || node.Tag == "!!null" {
		return ""
	}
	return strings.TrimSpace(node.Value)
}

// withTools adds the default tools to front matter pairs that name none.
func withTools(rest []*yaml.Node) []*yaml.Node {
	for i := 0; i+1 < len(rest); i += 2 {
		if rest[i].Value == agentToolsKey {
			return rest
		}
	}
	tools := &yaml.Node{Kind: yaml.SequenceNode}
	for _, name := range defaultAgentTools {
		tools.Content = append(tools.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name})
	}
	return append(append([]*yaml.Node{}, rest...), &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: agentToolsKey}, tools)
}

// writeAgent renders name and description first and the other front matter
// keys after them as they were read, so a setting agy knows and the cockpit
// does not edit survives an edit.
func writeAgent(name, description, instructions string, rest []*yaml.Node) ([]byte, error) {
	mapping := &yaml.Node{Kind: yaml.MappingNode}
	for _, pair := range [][2]string{{"name", name}, {"description", description}} {
		mapping.Content = append(mapping.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: pair[0]},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: pair[1]})
	}
	mapping.Content = append(mapping.Content, rest...)
	return markdown.WriteFrontMatter(mapping, instructions)
}
