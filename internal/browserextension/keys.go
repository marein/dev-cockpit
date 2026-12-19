package browserextension

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A key as the extension presses it: the name a browser gives it in
// KeyboardEvent.key, a single character or a named key, and its modifiers.
type Key struct {
	Key   string `json:"key"`
	Shift bool   `json:"shift,omitempty"`
	Ctrl  bool   `json:"ctrl,omitempty"`
	Alt   bool   `json:"alt,omitempty"`
	Meta  bool   `json:"meta,omitempty"`
}

const MaxKeys = 20

var namedKeys = map[string]string{
	"enter": "Enter", "return": "Enter", "tab": "Tab", "escape": "Escape", "esc": "Escape",
	"backspace": "Backspace", "delete": "Delete", "del": "Delete", "space": " ",
	"arrowup": "ArrowUp", "up": "ArrowUp", "arrowdown": "ArrowDown", "down": "ArrowDown",
	"arrowleft": "ArrowLeft", "left": "ArrowLeft", "arrowright": "ArrowRight", "right": "ArrowRight",
	"home": "Home", "end": "End", "pageup": "PageUp", "pagedown": "PageDown",
}

var ErrKeys = fmt.Errorf("Name from 1 to %d keys, each Enter, Tab, Escape, Backspace, Delete, Space, ArrowUp, ArrowDown, ArrowLeft, ArrowRight, Home, End, PageUp, PageDown or one character, with Shift+, Control+, Alt+ or Meta+ before it.", MaxKeys)

func ParseKeys(names []string) ([]Key, error) {
	if len(names) == 0 || len(names) > MaxKeys {
		return nil, ErrKeys
	}
	keys := make([]Key, 0, len(names))
	for _, name := range names {
		key, ok := parseKey(strings.TrimSpace(name))
		if !ok {
			return nil, ErrKeys
		}
		keys = append(keys, key)
	}
	return keys, nil
}

func parseKey(name string) (Key, bool) {
	var key Key
	rest := name
	for {
		i := strings.IndexByte(rest, '+')
		if i <= 0 || i == len(rest)-1 {
			break
		}
		switch strings.ToLower(rest[:i]) {
		case "shift":
			key.Shift = true
		case "control", "ctrl":
			key.Ctrl = true
		case "alt", "option":
			key.Alt = true
		case "meta", "cmd", "command":
			key.Meta = true
		default:
			return Key{}, false
		}
		rest = rest[i+1:]
	}
	if named, ok := namedKeys[strings.ToLower(rest)]; ok {
		key.Key = named
		return key, true
	}
	r, size := utf8.DecodeRuneInString(rest)
	if size == 0 || size != len(rest) || r == utf8.RuneError || !unicode.IsGraphic(r) || unicode.IsSpace(r) {
		return Key{}, false
	}
	key.Key = rest
	return key, true
}

func (k Key) String() string {
	var b strings.Builder
	for _, mod := range []struct {
		on   bool
		name string
	}{{k.Ctrl, "Control+"}, {k.Alt, "Alt+"}, {k.Shift, "Shift+"}, {k.Meta, "Meta+"}} {
		if mod.on {
			b.WriteString(mod.name)
		}
	}
	if k.Key == " " {
		b.WriteString("Space")
	} else {
		b.WriteString(k.Key)
	}
	return b.String()
}
