package coder

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// FieldKeys names the keys beside name and description that a coder's CLI
// reads in its agent or skill files, so the editor shows no key a CLI ignores.
type FieldKeys struct {
	Tools        string   // "tools" or "allowed-tools", empty when the CLI reads no tool list
	Switch       bool     // the tools are a map of name to on or off, as opencode reads them
	DefaultTools []string // the rows the editor starts with where the file names no tools
	ToolsHint    string   // a few words under the tools field
	Model        bool
	ModelHint    string // a few words under the model field
}

// Fields holds Tools nil where the file names no tools and empty where it
// names an empty list.
type Fields struct {
	Tools []Tool
	Model string
}

type Tool struct {
	Name string
	On   bool
}

type Entry struct {
	Name, Description, Instructions string
	Fields
}

var fieldValue = regexp.MustCompile(`^[[:print:]]{1,200}$`)

const maxTools = 100

var errFrontMatter = errors.New("The file's front matter is no valid YAML, fix it in the file first.")

// Read takes a comma separated string as a list too, claude reads it so.
func (k FieldKeys) Read(meta []byte) (f Fields) {
	var keys map[string]yaml.Node
	_ = yaml.Unmarshal(meta, &keys)
	if model := keys["model"]; k.Model && model.Kind == yaml.ScalarNode {
		f.Model = model.Value
	}
	tools, named := keys[k.Tools]
	if named {
		f.Tools = []Tool{}
	}
	if tools.Kind == yaml.ScalarNode {
		for _, name := range strings.Split(tools.Value, ",") {
			if name = strings.TrimSpace(name); name != "" {
				f.Tools = append(f.Tools, Tool{Name: name, On: true})
			}
		}
	}
	for i := 0; i < len(tools.Content); i++ {
		if tools.Kind == yaml.MappingNode && i+1 < len(tools.Content) {
			f.Tools = append(f.Tools, Tool{Name: tools.Content[i].Value, On: tools.Content[i+1].Value == "true"})
			i++
		} else if tools.Kind == yaml.SequenceNode {
			f.Tools = append(f.Tools, Tool{Name: tools.Content[i].Value, On: true})
		}
	}
	return f
}

// Opened answers the fields the editor opens with, the default tools where
// the file names none.
func (k FieldKeys) Opened(f Fields) Fields {
	if f.Tools == nil {
		for _, name := range k.DefaultTools {
			f.Tools = append(f.Tools, Tool{Name: name, On: true})
		}
	}
	return f
}

func (k FieldKeys) Check(f Fields) (Fields, error) {
	if len(f.Tools) > maxTools {
		return Fields{}, fmt.Errorf("An agent or skill takes at most %d tools.", maxTools)
	}
	out := Fields{Model: strings.TrimSpace(f.Model)}
	if out.Model != "" && !fieldValue.MatchString(out.Model) {
		return Fields{}, errors.New("A model is at most 200 printable ASCII characters.")
	}
	for _, tool := range f.Tools {
		tool.Name = strings.TrimSpace(tool.Name)
		switch {
		case tool.Name == "":
			continue
		case !fieldValue.MatchString(tool.Name):
			return Fields{}, errors.New("A tool is at most 200 printable ASCII characters.")
		case slices.ContainsFunc(out.Tools, func(t Tool) bool { return t.Name == tool.Name }):
			return Fields{}, fmt.Errorf("The tool %s is listed twice.", tool.Name)
		}
		out.Tools = append(out.Tools, Tool{Name: tool.Name, On: tool.On || !k.Switch})
	}
	return out, nil
}

// EditMarkdown writes only what differs between was and now, so every other
// byte of the file stays as the user or the CLI left it.
func EditMarkdown(data []byte, k FieldKeys, was, now Entry) ([]byte, error) {
	lines := strings.SplitAfter(string(data), "\n")
	if _, end, err := frontMatter(lines); err != nil {
		return nil, err
	} else if end < 0 {
		lines = append([]string{"---\n", "---\n"}, lines...)
	}
	var err error
	set := func(changed bool, key string, value any) {
		if changed && err == nil {
			lines, err = setKey(lines, key, value)
		}
	}
	set(now.Name != was.Name, "name", now.Name)
	set(now.Description != was.Description, "description", now.Description)
	set(k.Tools != "" && (!slices.Equal(now.Tools, was.Tools) || now.Tools != nil && was.Tools == nil), k.Tools, k.toolsValue(now.Tools))
	var model any
	if now.Model != "" {
		model = now.Model
	}
	set(k.Model && now.Model != was.Model, "model", model)
	if err != nil {
		return nil, err
	}
	if body := strings.ReplaceAll(now.Instructions, "\r\n", "\n"); body != strings.ReplaceAll(was.Instructions, "\r\n", "\n") {
		_, end, _ := frontMatter(lines)
		lines = append(lines[:end], strings.TrimSuffix(lines[end], "\n")+"\n", "\n", body+"\n")
	}
	if _, _, err := frontMatter(lines); err != nil {
		return nil, err
	}
	return []byte(strings.Join(lines, "")), nil
}

func (k FieldKeys) toolsValue(tools []Tool) any {
	if tools == nil {
		return nil
	}
	if k.Switch {
		value := &yaml.Node{Kind: yaml.MappingNode}
		for _, t := range tools {
			value.Content = append(value.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: t.Name},
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: fmt.Sprint(t.On)})
		}
		return value
	}
	names := make([]string, len(tools))
	for i, t := range tools {
		names[i] = t.Name
	}
	return names
}

// frontMatter finds the closing line the way markdown.SplitFrontMatter does,
// so a save edits the lines the list read.
func frontMatter(lines []string) (*yaml.Node, int, error) {
	if strings.TrimSpace(strings.TrimPrefix(lines[0], "\ufeff")) != "---" {
		return nil, -1, nil
	}
	end := slices.IndexFunc(lines[1:], func(line string) bool { return strings.HasPrefix(line, "---") }) + 1
	if end == 0 {
		return nil, -1, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(strings.Join(lines[1:end], "")), &doc); err != nil {
		return nil, end, errFrontMatter
	}
	if len(doc.Content) == 0 {
		return &yaml.Node{Kind: yaml.MappingNode}, end, nil
	}
	var keys map[string]any
	if doc.Content[0].Kind != yaml.MappingNode || doc.Content[0].Decode(&keys) != nil {
		return nil, end, errFrontMatter
	}
	return doc.Content[0], end, nil
}

// setKey leaves comment and blank lines after a value in place, they belong
// to what follows.
func setKey(lines []string, key string, value any) ([]string, error) {
	mapping, end, err := frontMatter(lines)
	if err != nil {
		return nil, err
	}
	from, to := end, end
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value != key {
			continue
		}
		from = mapping.Content[i].Line
		if i+2 < len(mapping.Content) {
			to = mapping.Content[i+2].Line
		}
		for to > from+1 && (strings.TrimSpace(lines[to-1]) == "" || strings.HasPrefix(lines[to-1], "#")) {
			to--
		}
	}
	var entry []string
	if value != nil {
		out, err := yaml.Marshal(map[string]any{key: value})
		if err != nil {
			return nil, err
		}
		entry = strings.SplitAfter(strings.TrimSuffix(string(out), "\n"), "\n")
		entry[len(entry)-1] += "\n"
	}
	return slices.Concat(lines[:from], entry, lines[to:]), nil
}
