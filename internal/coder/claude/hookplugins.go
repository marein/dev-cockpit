package claude

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/clirun"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/filesystem"
)

type pluginHooks struct {
	name  string
	root  string
	hooks *object
}

func enabledPlugins(doc *object, pluginsDir string) []pluginHooks {
	enabled := doc.obj("enabledPlugins")
	if enabled.len() == 0 {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(pluginsDir, "installed_plugins.json"))
	if err != nil {
		return nil
	}
	var installed struct {
		Plugins map[string][]struct {
			Scope       string `json:"scope"`
			InstallPath string `json:"installPath"`
		} `json:"plugins"`
	}
	if json.Unmarshal(data, &installed) != nil {
		return nil
	}
	var out []pluginHooks
	for _, name := range enabled.names() {
		if enabled.get(name) != true {
			continue
		}
		for _, install := range installed.Plugins[name] {
			if install.Scope != "user" || install.InstallPath == "" {
				continue
			}
			data, err := os.ReadFile(filepath.Join(install.InstallPath, "hooks", "hooks.json"))
			if err != nil {
				break
			}
			hooks, err := decodeObject(data)
			if err == nil {
				out = append(out, pluginHooks{name: name, root: install.InstallPath, hooks: hooks})
			}
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

const (
	maxScriptBytes = 256 << 10
	maxScripts     = 4
)

// A command may name any file, a private key among them, so only files under
// the hook's own root are read: ~/.claude, or the plugin's folder.
func readScripts(command, root, pluginRoot string) []coder.HookScript {
	words, err := clirun.SplitCommand(command)
	if err != nil {
		return nil
	}
	home, _ := filesystem.HomeDir()
	var out []coder.HookScript
	seen := map[string]bool{}
	for _, word := range words {
		path := expandScriptPath(word, home, pluginRoot)
		if !filepath.IsAbs(path) || seen[path] || len(out) == maxScripts {
			continue
		}
		seen[path] = true
		resolved, ok := underRoot(path, root)
		if !ok {
			continue
		}
		if script, ok := readScript(resolved); ok {
			script.Path = path
			out = append(out, script)
		}
	}
	return out
}

// The root is resolved first, a ~/.claude that links into a dotfiles
// checkout still holds its own files.
func underRoot(path, root string) (string, bool) {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}
	resolved, err := filesystem.ResolveUnder(real, filepath.ToSlash(rel))
	return resolved, err == nil
}

// A wrapper like sg-python.sh comes first and the script it runs last, the
// last file names the hook best.
func scriptName(command, pluginRoot string) string {
	words, err := clirun.SplitCommand(command)
	if err != nil {
		return ""
	}
	home, _ := filesystem.HomeDir()
	name := ""
	for _, word := range words {
		path := expandScriptPath(word, home, pluginRoot)
		if info, err := os.Stat(path); err == nil && filepath.IsAbs(path) && info.Mode().IsRegular() {
			name = filepath.Base(path)
		}
	}
	return name
}

func expandScriptPath(word, home, pluginRoot string) string {
	vars := map[string]string{"HOME": home}
	if pluginRoot != "" {
		vars["CLAUDE_PLUGIN_ROOT"] = pluginRoot
	}
	path := os.Expand(word, func(name string) string {
		if v, ok := vars[name]; ok {
			return v
		}
		return "${" + name + "}"
	})
	if rest, ok := strings.CutPrefix(path, "~/"); ok && home != "" {
		path = filepath.Join(home, rest)
	}
	return filepath.Clean(path)
}

func readScript(path string) (coder.HookScript, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return coder.HookScript{}, false
	}
	if info.Size() > maxScriptBytes {
		return coder.HookScript{Path: path, Note: fmt.Sprintf("Larger than %d KiB, not shown.", maxScriptBytes>>10)}, true
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return coder.HookScript{Path: path, Note: "Cannot be read."}, true
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return coder.HookScript{}, false
	}
	return coder.HookScript{Path: path, Text: string(data)}, true
}
