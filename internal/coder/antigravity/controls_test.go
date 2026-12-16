package antigravity

import (
	"testing"

	"github.com/marein/dev-cockpit/internal/terminal"
)

type keyTarget struct {
	key   string
	times int
}

func (k *keyTarget) SendRaw(name string, data []byte) error { return nil }
func (k *keyTarget) SendKey(name, key string) error         { k.key, k.times = key, 1; return nil }
func (k *keyTarget) SendKeyTimes(name, key string, times int) error {
	k.key, k.times = key, times
	return nil
}
func (k *keyTarget) SendLiteral(name, text string) error  { return nil }
func (k *keyTarget) PasteLiteral(name, text string) error { return nil }

// The jumps to the conversation's start and end page agy's view in one burst,
// every other control goes out once as it does for every coder.
func TestTheJumpsPageAgysViewInOneBurst(t *testing.T) {
	cases := []struct {
		control string
		key     string
		times   int
	}{
		{"page-top", "PageUp", jumpPages},
		{"ctrl-page-top", "PageUp", jumpPages},
		{" Page-Bottom ", "PageDown", jumpPages},
		{"ctrl-page-bottom", "PageDown", jumpPages},
		{"page-up", "PageUp", 1},
		{"page-down", "PageDown", 1},
		{"escape", "Escape", 1},
		{"shift-tab", "BTab", 1},
		{"ctrl-c", "C-c", 1},
	}
	mapper := New("", nil).ControlMapper()
	for _, c := range cases {
		target := &keyTarget{}
		if err := terminal.SendInput(target, mapper, "s", terminal.Input{Control: c.control}); err != nil {
			t.Fatalf("%s: %v", c.control, err)
		}
		if target.key != c.key || target.times != c.times {
			t.Fatalf("%s sent %s %d times, want %s %d times", c.control, target.key, target.times, c.key, c.times)
		}
	}
}
