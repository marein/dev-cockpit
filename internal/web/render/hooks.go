package render

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/coder"
)

type HooksListData struct {
	Page
	SettingsNav SettingsNav
	Base        string
	HookSources
	ManagedNote string
	ReadError   string
}

type HookSources struct {
	Own     []HookRow
	Plugins []PluginHooks
	Cockpit []HookRow
}

type HookRow struct {
	coder.Hook
	Title string
}

type PluginHooks struct {
	Name        string
	Marketplace string
	Events      []string
	Hooks       []HookRow
}

func (p PluginHooks) Count() string { return plural(len(p.Hooks), "hook") }

func GroupHooksBySource(hooks []coder.Hook) HookSources {
	var out HookSources
	for _, h := range hooks {
		row := HookRow{Hook: h, Title: hookTitle(h)}
		switch {
		case h.Managed:
			out.Cockpit = append(out.Cockpit, row)
		case h.Plugin != "":
			out.Plugins = addPluginHook(out.Plugins, row)
		default:
			out.Own = append(out.Own, row)
		}
	}
	return out
}

func addPluginHook(plugins []PluginHooks, row HookRow) []PluginHooks {
	i := slices.IndexFunc(plugins, func(p PluginHooks) bool { return p.Hooks[0].Plugin == row.Plugin })
	if i < 0 {
		name, marketplace, _ := strings.Cut(row.Plugin, "@")
		plugins = append(plugins, PluginHooks{Name: name, Marketplace: marketplace})
		i = len(plugins) - 1
	}
	p := &plugins[i]
	p.Hooks = append(p.Hooks, row)
	if !slices.Contains(p.Events, row.Event) {
		p.Events = append(p.Events, row.Event)
	}
	return plugins
}

func hookTitle(h coder.Hook) string {
	switch {
	case h.StatusMessage != "":
		return h.StatusMessage
	case h.Script != "":
		return readableName(h.Script)
	case h.Command != "":
		return h.Command
	}
	return capitalized(h.Type + " hook")
}

func readableName(file string) string {
	name := strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ").Replace(strings.TrimSuffix(file, filepath.Ext(file))))
	if name == "" {
		return file
	}
	return capitalized(name)
}

func capitalized(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[size:]
}

func (r HookRow) TimeoutText() string {
	switch t := r.Timeout; {
	case t == 0:
		return ""
	case t%3600 == 0:
		return fmt.Sprintf("%d h", t/3600)
	case t%60 == 0:
		return fmt.Sprintf("%d min", t/60)
	default:
		return fmt.Sprintf("%ds", t)
	}
}

type HookFormData struct {
	Page
	SettingsNav SettingsNav
	Base        string
	Hook        coder.Hook
	Input       coder.HookInput
	Events      []string
	Errors      map[string]string
	Scripts     []coder.HookScript
	Note        string
	FormAction  string
	SubmitLabel string
	Heading     string
}
