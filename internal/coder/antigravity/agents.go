package antigravity

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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

// An agent without tools gets almost none (verified on 1.5.30: no
// run_command, also with --dangerously-skip-permissions), and a wildcard is no
// tool name agy knows, so the editor starts an agent whose file names no tools
// with the tools agy's default agent has. They are agy's own names: an unknown
// one, or an alias of one already listed, keeps the agent from loading at all
// (all verified on 1.5.30). An empty list is written as [], which agy loads,
// so the editor tells it from a file that names no tools (verified on 1.6.1).
// agy loads an agent whose model is empty or one of agentModels and silently
// leaves out one with a name `agy models` lists. It uses the model only when
// the agent runs as a subagent (verified on 1.6.1).
var agentKeys = coder.FieldKeys{
	Tools: "tools", DefaultTools: defaultAgentTools, ToolsHint: "An empty list leaves the agent almost no tools.",
	Model: true, ModelHint: "agy uses it only for subagents.",
}

var agentModels = []string{"inherit", "flash_lite", "flash", "pro"}

var defaultAgentTools = []string{
	"run_command", "read_file", "write_file", "edit_file", "search_web",
	"ask_question", "manage_task", "update_steps", "define_subagent",
	"invoke_subagent", "manage_subagents", "send_message", "schedule",
	"run_workflow", "generate_image",
}

func (r agentRepository) Keys() coder.FieldKeys { return agentKeys }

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
		agent, err := readAgent(path)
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
// the agent in and the name the agent has when the identifier only spells it
// the cockpit's way. A new agent and a renamed one land in <name>.md.
func (r agentRepository) Save(originalRawID, rawID, rawDesc, rawInstr string, rawFields coder.Fields) (coder.AgentSaveResult, error) {
	id, err := coder.SanitizeAgentID(rawID)
	if err != nil {
		return coder.AgentSaveResult{}, err
	}
	fields, err := agentKeys.Check(rawFields)
	if err != nil {
		return coder.AgentSaveResult{}, err
	}
	if fields.Model != "" && !slices.Contains(agentModels, fields.Model) {
		return coder.AgentSaveResult{}, errors.New("A model is inherit, flash_lite, flash or pro.")
	}
	if fields.Tools == nil {
		fields.Tools = []coder.Tool{}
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
	var data []byte
	var was coder.Entry
	if originalID := strings.TrimSpace(originalRawID); originalID != "" {
		agent, err := r.Find(originalID)
		if err != nil {
			return coder.AgentSaveResult{}, err
		}
		original = &agent
		if sanitized, err := coder.SanitizeAgentID(agent.ID); err == nil && sanitized == id {
			id = agent.ID
		}
		if data, err = os.ReadFile(agent.Path); err != nil {
			return coder.AgentSaveResult{}, err
		}
		was = coder.Entry{Name: agent.ID, Description: agent.Description, Instructions: agent.Instructions, Fields: agent.Fields}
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
	content, err := coder.EditMarkdown(data, agentKeys, was, coder.Entry{Name: id, Description: desc, Instructions: instructions, Fields: fields})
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

// readAgent reads one agent file: the agent as the cockpit shows it. A file
// whose name or description is missing, empty or no string is no agent.
func readAgent(path string) (coder.Agent, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return coder.Agent{}, err
	}
	meta, body := markdown.SplitFrontMatter(data)
	var doc yaml.Node
	if err := yaml.Unmarshal(meta, &doc); err != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return coder.Agent{}, fmt.Errorf("agent file has no front matter: %s", path)
	}
	pairs := doc.Content[0].Content
	var name, description string
	for i := 0; i+1 < len(pairs); i += 2 {
		key, value := pairs[i], pairs[i+1]
		switch key.Value {
		case "name":
			name = scalar(value)
		case "description":
			description = scalar(value)
		}
	}
	if name == "" || description == "" {
		return coder.Agent{}, fmt.Errorf("agent file has no name or description: %s", path)
	}
	return coder.Agent{
		ID:           name,
		Description:  description,
		Instructions: strings.TrimSpace(string(body)),
		Path:         path,
		Fields:       agentKeys.Read(meta),
	}, nil
}

func scalar(node *yaml.Node) string {
	if node.Kind != yaml.ScalarNode || node.Tag == "!!null" {
		return ""
	}
	return strings.TrimSpace(node.Value)
}
