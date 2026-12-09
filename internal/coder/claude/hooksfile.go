package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/marein/dev-cockpit/internal/coder"
)

var errSettingsUnreadable = errors.New("~/.claude/settings.json cannot be read as JSON, nothing was changed. Fix the file first.")

var errEventNotAList = errors.New("The hooks of this event in ~/.claude/settings.json are not a list, nothing was changed. Fix the file first.")

func (r *hookRepository) Create(in coder.HookInput) (coder.Hook, error) {
	timeout, err := coder.ValidateHook(in, hookEvents)
	if err != nil {
		return coder.Hook{}, err
	}
	entry := newObject()
	entry.set("type", coder.HookCommandType)
	setHookFields(entry, in, timeout)
	return r.change(func(byEvent *object) (coder.Hook, error) {
		return insertHook(byEvent, in.Event, in.Matcher, entry)
	})
}

// The entry is changed in place, so fields this page does not know survive
// an edit.
func (r *hookRepository) Update(id string, in coder.HookInput) (coder.Hook, error) {
	timeout, err := coder.ValidateHook(in, hookEvents)
	if err != nil {
		return coder.Hook{}, err
	}
	return r.change(func(byEvent *object) (coder.Hook, error) {
		at, err := r.locateEditable(byEvent, id)
		if err != nil {
			return coder.Hook{}, err
		}
		setHookFields(at.entry, in, timeout)
		if at.hook.Event == in.Event && at.hook.Matcher == in.Matcher {
			return r.relocated(byEvent, in.Event, in.Matcher, at.entry), nil
		}
		removeHook(byEvent, at)
		return insertHook(byEvent, in.Event, in.Matcher, at.entry)
	})
}

func (r *hookRepository) Delete(id string) (coder.Hook, error) {
	return r.change(func(byEvent *object) (coder.Hook, error) {
		at, err := r.locateEditable(byEvent, id)
		if err != nil {
			return coder.Hook{}, err
		}
		removeHook(byEvent, at)
		return at.hook, nil
	})
}

// A file that cannot be read is never written, what it holds would be lost.
func (r *hookRepository) change(edit func(byEvent *object) (coder.Hook, error)) (coder.Hook, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	doc, err := readSettings(r.settings)
	if err != nil {
		return coder.Hook{}, errSettingsUnreadable
	}
	byEvent := doc.obj("hooks")
	if byEvent == nil {
		if doc.get("hooks") != nil {
			return coder.Hook{}, errSettingsUnreadable
		}
		byEvent = newObject()
	}
	h, err := edit(byEvent)
	if err != nil {
		return coder.Hook{}, err
	}
	if byEvent.len() == 0 {
		doc.del("hooks")
	} else {
		doc.set("hooks", byEvent)
	}
	if err := writeSettings(r.settings, doc); err != nil {
		return coder.Hook{}, fmt.Errorf("Could not write ~/.claude/settings.json: %w", err)
	}
	return h, nil
}

func (r *hookRepository) locateEditable(byEvent *object, id string) (position, error) {
	at, ok := locate(byEvent, id)
	if !ok {
		if _, err := r.find(id); err == nil {
			return position{}, coder.ErrHookReadOnly
		}
		return position{}, coder.ErrHookNotFound
	}
	if !at.hook.Editable {
		return position{}, coder.ErrHookReadOnly
	}
	return at, nil
}

func (r *hookRepository) relocated(byEvent *object, event, matcher string, entry *object) coder.Hook {
	var h coder.Hook
	eachHook(byEvent.list(event), func(_, _ int, own string, e *object, n int) bool {
		if e != entry {
			return true
		}
		h = hookOf(settingsSource, event, own, e, n)
		return false
	})
	return h
}

func setHookFields(entry *object, in coder.HookInput, timeout int) {
	entry.set("command", in.Command)
	if timeout > 0 {
		entry.set("timeout", json.Number(strconv.Itoa(timeout)))
	} else {
		entry.del("timeout")
	}
	if in.StatusMessage != "" {
		entry.set("statusMessage", in.StatusMessage)
	} else {
		entry.del("statusMessage")
	}
}

type position struct {
	hook  coder.Hook
	entry *object
	event string
	group int
	index int
}

func locate(byEvent *object, id string) (position, bool) {
	var at position
	found := false
	for _, event := range byEvent.names() {
		eachHook(byEvent.list(event), func(gi, hi int, matcher string, entry *object, n int) bool {
			h := hookOf(settingsSource, event, matcher, entry, n)
			if h.ID != id {
				return true
			}
			at, found = position{hook: h, entry: entry, event: event, group: gi, index: hi}, true
			return false
		})
		if found {
			break
		}
	}
	return at, found
}

func insertHook(byEvent *object, event, matcher string, entry *object) (coder.Hook, error) {
	if v := byEvent.get(event); v != nil {
		if _, isList := v.([]any); !isList {
			return coder.Hook{}, errEventNotAList
		}
	}
	groups := byEvent.list(event)
	joined := false
	for _, raw := range groups {
		group, ok := raw.(*object)
		if !ok || group.str("matcher") != matcher {
			continue
		}
		if entries, isList := group.get("hooks").([]any); isList {
			group.set("hooks", append(entries, entry))
			joined = true
			break
		}
	}
	if !joined {
		group := newObject()
		if matcher != "" {
			group.set("matcher", matcher)
		}
		group.set("hooks", []any{entry})
		byEvent.set(event, append(groups, group))
	}
	var h coder.Hook
	eachHook(byEvent.list(event), func(_, _ int, own string, e *object, n int) bool {
		if e == entry {
			h = hookOf(settingsSource, event, own, e, n)
		}
		return true
	})
	return h, nil
}

func removeHook(byEvent *object, at position) {
	groups := byEvent.list(at.event)
	group := groups[at.group].(*object)
	entries := group.list("hooks")
	entries = append(entries[:at.index:at.index], entries[at.index+1:]...)
	if len(entries) > 0 {
		group.set("hooks", entries)
		return
	}
	groups = append(groups[:at.group:at.group], groups[at.group+1:]...)
	if len(groups) > 0 {
		byEvent.set(at.event, groups)
		return
	}
	byEvent.del(at.event)
}

func readSettings(path string) (*object, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return newObject(), nil
	}
	if err != nil {
		return nil, err
	}
	return decodeObject(data)
}

// claude reads the file at any moment, so it is replaced in one rename. The
// rename goes to the symlink's target, onto the link it would replace a
// dotfiles link with a plain file.
func writeSettings(path string, doc *object) error {
	data, err := indentJSON(doc)
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings.json.*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
