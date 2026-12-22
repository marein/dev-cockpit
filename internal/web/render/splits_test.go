package render

import (
	"regexp"
	"strings"
	"testing"
)

// A coder's pane types into a launch, so it names the session too, which tells a
// refusal whether the coder can be resumed. A shell has no session.
func TestTheSplitsCoderPanesNameTheirSession(t *testing.T) {
	tmpl := HTMLTemplate(func(p string) string { return p }, "test", "test", nil, nil)
	data := SplitAttachData{Focus: "co-1", Members: []SplitMember{
		{ID: "co-1", Name: "coder", Kind: "coder", Coder: "claude", StreamURL: "/coders/pane-17/stream", InputURL: "/coders/pane-17/input"},
		{ID: "sh-1", Name: "shell", Kind: "shell", StreamURL: "/shells/sh-1/stream", InputURL: "/shells/sh-1/input"},
	}}
	var out strings.Builder
	if err := tmpl.ExecuteTemplate(&out, "split_attach.gohtml", data); err != nil {
		t.Fatalf("render the split: %v", err)
	}
	for _, tag := range []string{"terminal-attach", "terminal-input"} {
		if !regexp.MustCompile(`<` + tag + `[^>]* terminal-id="co-1" session-id="co-1"`).MatchString(out.String()) {
			t.Errorf("the coder's %s names no session", tag)
		}
		if regexp.MustCompile(`<` + tag + `[^>]* terminal-id="sh-1" session-id`).MatchString(out.String()) {
			t.Errorf("the shell's %s names a session", tag)
		}
	}
}
