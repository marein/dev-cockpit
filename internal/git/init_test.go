package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// hostileHome is a home whose Git config fails or changes every commit: no
// identity, a signer and a hook that refuse, a template with a hook, another
// default branch and a global ignore file.
func hostileHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	refuse := "#!/bin/sh\nexit 1\n"
	for _, hook := range []string{"hooks/pre-commit", "template/hooks/pre-commit"} {
		writeAt(t, home, hook, refuse)
		if err := os.Chmod(filepath.Join(home, hook), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeAt(t, home, ".config/git/ignore", "*.html\n")
	writeAt(t, home, ".gitconfig", "[user]\n\tuseConfigOnly = true\n[commit]\n\tgpgSign = true\n[gpg]\n\tprogram = /bin/false\n"+
		"[core]\n\thooksPath = "+home+"/hooks\n[init]\n\tdefaultBranch = trunk\n\ttemplateDir = "+home+"/template\n")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	return home
}

func TestInitCommittedIsTheSameOnEveryHost(t *testing.T) {
	for name, home := range map[string]func(*testing.T) string{
		"no config": func(t *testing.T) string {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
			return home
		},
		"a hostile config": hostileHome,
	} {
		t.Run(name, func(t *testing.T) {
			at := home(t)
			before, _ := os.ReadFile(filepath.Join(at, ".gitconfig"))
			dir := t.TempDir()
			writeAt(t, dir, "compose.yaml", "services: {}\n")
			writeAt(t, dir, "public/index.html", "<h1>Hi</h1>\n")
			if err := New(dir).InitCommitted(context.Background(), "First"); err != nil {
				t.Fatalf("InitCommitted: %v", err)
			}
			for want, args := range map[string][]string{
				"main": {"symbolic-ref", "--short", "HEAD"},
				"":     {"status", "--porcelain", "--ignored"},
				"First|Dev Cockpit|dev-cockpit@localhost|Dev Cockpit|N": {"log", "--format=%s|%an|%ae|%cn|%G?"},
				"compose.yaml\npublic/index.html":                       {"ls-files"},
			} {
				if got := strings.TrimSpace(gitOut(t, dir, args...)); got != want {
					t.Errorf("git %v = %q, want %q", args, got, want)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, ".git", "hooks", "pre-commit")); err == nil {
				t.Error("the template's hook came along")
			}
			local, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
			if err != nil || strings.Contains(string(local), "[user]") {
				t.Errorf("the repository sets an identity of its own: %v\n%s", err, local)
			}
			if after, _ := os.ReadFile(filepath.Join(at, ".gitconfig")); string(after) != string(before) {
				t.Errorf("the global config moved to %q", after)
			}
		})
	}
}

func TestWorksNeedsAGitThatRuns(t *testing.T) {
	runGit(t, t.TempDir(), "version")
	repo := New(t.TempDir())
	if !repo.Works(context.Background()) {
		t.Error("the host's git does not work")
	}
	fakeGit(t, "echo 'xcode-select: error: invalid active developer path' >&2\nexit 1\n")
	if repo.Works(context.Background()) {
		t.Error("a git that only refuses works")
	}
	t.Setenv("PATH", t.TempDir())
	if repo.Works(context.Background()) {
		t.Error("git works without git")
	}
}

func TestBeganWithKnowsTheCockpitsOwnFirstCommit(t *testing.T) {
	hostileHome(t)
	ctx := context.Background()
	own, other, plain := t.TempDir(), t.TempDir(), t.TempDir()
	for dir, message := range map[string]string{own: "Start here", other: "Something else"} {
		writeAt(t, dir, "a.txt", "a")
		if err := New(dir).InitCommitted(ctx, message); err != nil {
			t.Fatal(err)
		}
	}
	later := *New(own)
	later.env = ownIdentity
	writeAt(t, own, "b.txt", "b")
	for _, args := range [][]string{{"add", "--all"}, {"commit", "--quiet", "-m", "Go on"}} {
		if _, err := later.run(ctx, args, nil); err != nil {
			t.Fatal(err)
		}
	}
	for dir, want := range map[string]bool{own: true, other: false, plain: false} {
		if got := New(dir).BeganWith(ctx, "Start here"); got != want {
			t.Errorf("%s answered %v, want %v", dir, got, want)
		}
	}
}
