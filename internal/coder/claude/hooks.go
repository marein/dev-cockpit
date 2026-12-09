package claude

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"sync"

	"github.com/marein/dev-cockpit/internal/coder"
)

// In the order a turn meets them, which is the order the page shows.
var hookEvents = []string{
	"SessionStart", "UserPromptSubmit", "PreToolUse", "PermissionRequest", "PostToolUse",
	"PostToolUseFailure", "PostToolBatch", "MessageDisplay", "Notification", "SubagentStart",
	"SubagentStop", "PreCompact", "PostCompact", "Stop", "StopFailure", "SessionEnd",
}

type hookRepository struct {
	settings string
	plugins  string
	inbox    string
	mu       sync.Mutex
}

type listed struct {
	hook       coder.Hook
	pluginRoot string
}

// Each session's hook command names its own terminal, the page shows one
// command for all of them.
const managedHookTerminal = "TERMINAL_ID"

const settingsSource = "settings"

func (r *hookRepository) Events() []string { return hookEvents }

func (r *hookRepository) List() ([]coder.Hook, error) {
	all, err := r.all()
	hooks := make([]coder.Hook, 0, len(all))
	for _, l := range all {
		hooks = append(hooks, l.hook)
	}
	return hooks, err
}

func (r *hookRepository) Find(id string) (coder.Hook, error) {
	l, err := r.find(id)
	return l.hook, err
}

func (r *hookRepository) Scripts(id string) []coder.HookScript {
	l, err := r.find(id)
	if err != nil {
		return nil
	}
	if l.hook.Managed {
		return nil
	}
	root := filepath.Dir(r.settings)
	if l.pluginRoot != "" {
		root = l.pluginRoot
	}
	return readScripts(l.hook.Command, root, l.pluginRoot)
}

func (r *hookRepository) find(id string) (listed, error) {
	all, _ := r.all()
	for _, l := range all {
		if l.hook.ID == id {
			return l, nil
		}
	}
	return listed{}, coder.ErrHookNotFound
}

func (r *hookRepository) all() ([]listed, error) {
	var all []listed
	if r.inbox != "" {
		for _, event := range turnHooks {
			all = append(all, listed{hook: managedHook(event, hookCommand(r.inbox, managedHookTerminal))})
		}
	}
	doc, err := readSettings(r.settings)
	for _, h := range hooksOf(doc, settingsSource) {
		h.Script = scriptName(h.Command, "")
		all = append(all, listed{hook: h})
	}
	for _, p := range enabledPlugins(doc, r.plugins) {
		for _, h := range hooksOf(p.hooks, "plugin:"+p.name) {
			h.Plugin = p.name
			h.Script = scriptName(h.Command, p.root)
			all = append(all, listed{hook: h, pluginRoot: p.root})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return eventRank(all[i].hook.Event) < eventRank(all[j].hook.Event) })
	return all, err
}

func managedHook(event, command string) coder.Hook {
	return coder.Hook{
		ID:      hookID("cockpit", event, "", newObject(), 0),
		Event:   event,
		Type:    coder.HookCommandType,
		Command: command,
		Managed: true,
	}
}

func eventRank(event string) string {
	if i := slices.Index(hookEvents, event); i >= 0 {
		return fmt.Sprintf("%03d", i)
	}
	return "~" + event
}

func hooksOf(doc *object, source string) []coder.Hook {
	byEvent := doc.obj("hooks")
	var out []coder.Hook
	for _, event := range byEvent.names() {
		eachHook(byEvent.list(event), func(_, _ int, matcher string, entry *object, occurrence int) bool {
			out = append(out, hookOf(source, event, matcher, entry, occurrence))
			return true
		})
	}
	return out
}

func eachHook(groups []any, visit func(group, index int, matcher string, entry *object, occurrence int) bool) {
	seen := map[string]int{}
	for gi, raw := range groups {
		group, _ := raw.(*object)
		matcher := group.str("matcher")
		for hi, e := range group.list("hooks") {
			entry, ok := e.(*object)
			if !ok {
				continue
			}
			key := matcher + "\x00" + canonical(entry)
			n := seen[key]
			seen[key]++
			if !visit(gi, hi, matcher, entry, n) {
				return
			}
		}
	}
}

func hookOf(source, event, matcher string, entry *object, occurrence int) coder.Hook {
	h := coder.Hook{
		ID:            hookID(source, event, matcher, entry, occurrence),
		Event:         event,
		Matcher:       matcher,
		Type:          entry.str("type"),
		Command:       entry.str("command"),
		StatusMessage: entry.str("statusMessage"),
	}
	if n, ok := entry.get("timeout").(json.Number); ok {
		if v, err := n.Int64(); err == nil {
			h.Timeout = int(v)
		}
	}
	h.Editable = source == settingsSource && h.Type == coder.HookCommandType && slices.Contains(hookEvents, event)
	return h
}

// The content is part of the id, so a form of a hook that changed since
// finds nothing. The occurrence tells two equal hooks apart.
func hookID(source, event, matcher string, entry *object, occurrence int) string {
	sum := sha256.Sum256([]byte(source + "\x00" + event + "\x00" + matcher + "\x00" + canonical(entry) + "\x00" + strconv.Itoa(occurrence)))
	return hex.EncodeToString(sum[:6])
}

func canonical(entry *object) string {
	data, _ := entry.MarshalJSON()
	return string(data)
}
