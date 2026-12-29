package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/marein/dev-cockpit/internal/coder"
	coderantigravity "github.com/marein/dev-cockpit/internal/coder/antigravity"
	codercodex "github.com/marein/dev-cockpit/internal/coder/codex"
	codercopilot "github.com/marein/dev-cockpit/internal/coder/copilot"
	coderopencode "github.com/marein/dev-cockpit/internal/coder/opencode"
	"github.com/marein/dev-cockpit/internal/tmux"
)

// A coder is served when its CLI is installed and left out when it is not,
// so no picker offers one that could not start.
func TestACoderWithoutItsCLIIsNotServed(t *testing.T) {
	bin := t.TempDir()
	install := func(tool string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tool := range tmux.RequiredTools {
		install(tool)
	}
	install("copilot")
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir())
	registry := coder.NewRegistry(codercopilot.New(nil), codercodex.New(nil), coderantigravity.New("", nil))
	ids := func() []string {
		t.Helper()
		selected, _, err := selectProviders(registry)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range selected {
			out = append(out, c.ID())
		}
		return out
	}

	if got := ids(); len(got) != 1 || got[0] != "copilot" {
		t.Fatalf("served = %v, want copilot alone while codex and agy are not installed", got)
	}
	install("codex")
	if got := ids(); len(got) != 2 || got[1] != "codex" {
		t.Fatalf("served = %v, want codex beside copilot once it is installed", got)
	}
	install("agy")
	if got := ids(); len(got) != 3 || got[2] != "antigravity" {
		t.Fatalf("served = %v, want antigravity once agy is installed", got)
	}
}

// An installed CLI the cockpit cannot run is left out with its reason, and the
// reason is what a host with no other coder reads at the start.
func TestATooOldOpencodeIsNotServedAndSaysWhy(t *testing.T) {
	bin := t.TempDir()
	install := func(tool, script string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tool := range tmux.RequiredTools {
		install(tool, "")
	}
	install("opencode", "echo 1.19.0\n")
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir())
	registry := coder.NewRegistry(codercopilot.New(nil), coderopencode.New("", nil))
	want := "OpenCode 1.19.0 is too old. The cockpit needs 2.6.4 or newer. Update OpenCode and restart the cockpit."
	if _, _, err := selectProviders(registry); err == nil || err.Error() != want {
		t.Fatalf("want the reason alone, got %v", err)
	}
	install("copilot", "")
	selected, unusable, err := selectProviders(registry)
	if err != nil || len(selected) != 1 || selected[0].ID() != "copilot" || unusable["opencode"] != want {
		t.Fatalf("served %v, unusable %v, %v", selected, unusable, err)
	}
	install("opencode", "echo opencode v2.6.4\n")
	if selected, unusable, _ := selectProviders(registry); len(selected) != 2 || len(unusable) != 0 {
		t.Fatalf("served %v, unusable %v", selected, unusable)
	}
}

// coder-new's help names the coders --agent works for, read from what the new
// coder form reads, so a turn does not try an agent on a coder that refuses it.
func TestCoderNewHelpNamesTheCodersThatTakeAnAgent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir())
	usage := newCoderCommand(&inspectOptions{}).Flags().Lookup("agent").Usage
	if usage != "agent the session starts with, for antigravity, claude, copilot and opencode" {
		t.Fatalf("the --agent line reads %q", usage)
	}
}

func TestAHostWithoutACoderReadsWhatToInstall(t *testing.T) {
	bin := t.TempDir()
	for _, tool := range tmux.RequiredTools {
		if err := os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir())
	_, _, err := selectProviders(coder.NewRegistry(knownCoders(t.TempDir(), nil, nil)...))
	want := "no coder CLI found, install one of these and log in to it: agy, claude, codex, copilot, opencode"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}
