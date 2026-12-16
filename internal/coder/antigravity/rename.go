package antigravity

import "github.com/marein/dev-cockpit/internal/terminal"

// RenameInput implements coder.SessionRenamer: agy's /rename takes the new
// title as its argument.
func (p *Coder) RenameInput(name string) []terminal.Input {
	return []terminal.Input{{Prompt: "/rename " + name}}
}
