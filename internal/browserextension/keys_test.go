package browserextension

import "testing"

func TestKeysReadTheirNamesAndModifiers(t *testing.T) {
	for _, c := range []struct {
		name string
		want Key
		said string
	}{
		{"Enter", Key{Key: "Enter"}, "Enter"},
		{"esc", Key{Key: "Escape"}, "Escape"},
		{"Shift+Tab", Key{Key: "Tab", Shift: true}, "Shift+Tab"},
		{"cmd+shift+z", Key{Key: "z", Shift: true, Meta: true}, "Shift+Meta+z"},
		{"Ctrl+Alt+Delete", Key{Key: "Delete", Ctrl: true, Alt: true}, "Control+Alt+Delete"},
		{"space", Key{Key: " "}, "Space"},
		{"+", Key{Key: "+"}, "+"},
		{"Shift++", Key{Key: "+", Shift: true}, "Shift++"},
		{"ü", Key{Key: "ü"}, "ü"},
		{"Up", Key{Key: "ArrowUp"}, "ArrowUp"},
	} {
		keys, err := ParseKeys([]string{c.name})
		if err != nil || len(keys) != 1 || keys[0] != c.want || keys[0].String() != c.said {
			t.Fatalf("%q read as %+v %v", c.name, keys, err)
		}
	}
	for _, bad := range []string{"", "Enterr", "Hyper+a", "Shift+", "ab", "\t", " ", "\u200b", "Shift+Shift"} {
		if _, err := ParseKeys([]string{bad}); err != ErrKeys {
			t.Fatalf("%q was taken", bad)
		}
	}
}
