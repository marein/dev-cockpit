package antigravity

import (
	"strings"

	"github.com/marein/dev-cockpit/internal/terminal"
)

// controlMapper turns the jumps to the conversation's start and end into a
// burst of PageUp or PageDown. agy lists Ctrl+Home and Ctrl+End for them but
// ignores both through tmux, as it ignores Home and End, while each PageUp or
// PageDown pages its full screen view (verified on 1.5.30).
type controlMapper struct {
	base terminal.ControlMapper
}

// jumpPages is how many pages a jump takes, enough for a conversation of tens
// of thousands of lines. agy settles a burst this size within a quarter second
// and stays responsive (verified on 1.5.30).
const jumpPages = 1000

var jumpKeys = map[string]string{
	"page-top":         "PageUp",
	"ctrl-page-top":    "PageUp",
	"page-bottom":      "PageDown",
	"ctrl-page-bottom": "PageDown",
}

func (c controlMapper) Map(raw string) (string, bool) {
	if key, ok := jumpKeys[controlName(raw)]; ok {
		return key, true
	}
	return c.base.Map(raw)
}

// Times implements terminal.ControlRepeater.
func (c controlMapper) Times(raw string) int {
	if _, ok := jumpKeys[controlName(raw)]; ok {
		return jumpPages
	}
	return 1
}

func controlName(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}
