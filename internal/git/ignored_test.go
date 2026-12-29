package git

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func ignoredRepo(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	for path, content := range map[string]string{
		home + "/.gitconfig":            "[core]\n\texcludesFile = " + home + "/global\n",
		home + "/global":                "global.key\n",
		".gitignore":                    "node_modules/\nvendor/\n*.log\nbuild/\n.worktrees/\n.env\n.env.*\n/top/\n.claude/\nsecret*\n*.tmp\n#x\nodd/\n",
		"config/.gitignore":             "local.json\n",
		"tracked.log":                   "",
		"build/tracked.txt":             "",
		"build/out.o":                   "",
		".env":                          "",
		".env.local":                    "",
		"plain.txt":                     "",
		"global.key":                    "",
		"private.key":                   "",
		"config/local.json":             "",
		"config/other.json":             "",
		"app/.env":                      "",
		"app/deep/.env":                 "",
		"logs/a.log":                    "",
		"logs/b.log":                    "",
		"notes/n.log":                   "",
		"notes/n.txt":                   "",
		"node_modules/x/.env":           "",
		"node_modules/x/x.js":           "",
		"node_modules/a/b/c/s":          "",
		"node_modules/a/b/c/big":        "",
		"vendor/config.json":            "",
		"vendor/p/config.json":          "",
		"vendor/p/.env":                 "",
		"vendor/p/top/a":                "",
		"pkg/.claude/skills/a.md":       "",
		"pkg/.claude/skills/a.sh":       "",
		".claude/skills/b.md":           "",
		".claude/x/.claude/skills/c.md": "",
		"top/a":                         "",
		"sub/top/a":                     "",
		"secret1.tmp":                   "",
		"secret2.tmp":                   "",
		"secretx.tmp":                   "",
		"secret b.tmp":                  "",
		"secret b.tmp ":                 "",
		"secret\nn.tmp":                 "",
		"-secret.tmp":                   "",
		"#secret.tmp":                   "",
		"!secret.tmp":                   "",
		"ümlaut.tmp":                    "",
		"odd/a\nb*[/k/v":                "",
		"odd/aXb*[/k/v":                 "",
	} {
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"init", "-q", "."},
		{"add", "-f", "tracked.log", "build/tracked.txt", ".gitignore", "config/.gitignore"},
		{"init", "-q", ".worktrees/other"},
		{"init", "-q", "vendor/nested"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	for path, content := range map[string]string{
		".git/info/exclude":         "private.key\n",
		".worktrees/other/.env":     "",
		"vendor/nested/config.json": "",
	} {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Each line is a file and what it names of the repository above. A trailing
// slash is a folder with everything in it.
func TestIgnoredMatchingReadsThePatternsLikeGit(t *testing.T) {
	dir := ignoredRepo(t)
	for _, tc := range []struct{ name, patterns, want string }{
		{"empty", "", ""},
		{"comments and blank lines", "# .env\n\n   \n", ""},
		{"only taking out", "!.env\n", ""},
		{"nothing matches", "nope\n", ""},

		{"a plain name, not in ignored folders", ".env\n", ".env app/.env app/deep/.env"},
		{"no line break at the end", ".env", ".env app/.env app/deep/.env"},
		{"a mark at the start and CRLF", "\xef\xbb\xbf.env\r\n.env.local\r\n", ".env .env.local app/.env app/deep/.env"},
		{"trailing blanks", ".env   \n", ".env app/.env app/deep/.env"},
		{"a leading slash", "/.env\n", ".env"},
		{"a slash inside", "app/.env\n", "app/.env"},
		{"tracked and unignored files stay out", "*.log\nplain.txt\nbuild\n", "build/out.o logs/a.log logs/b.log notes/n.log"},
		{"every source of ignores", "*.key\nlocal.json\nother.json\n", "config/local.json global.key private.key"},

		{"star", "*.log\n", "logs/a.log logs/b.log notes/n.log"},
		{"star stops at a slash", "app/*/.env\napp*env\n", "app/deep/.env"},
		{"question mark", "secret?.tmp\n", "secret1.tmp secret2.tmp secretx.tmp"},
		{"range", "secret[0-9].tmp\n", "secret1.tmp secret2.tmp"},
		{"negated range", "secret[!0-9].tmp\n", "secretx.tmp"},
		{"double star in front", "**/deep/.env\n", "app/deep/.env"},
		{"double star in front of a name", "**/.env\n", ".env app/.env app/deep/.env"},
		{"double star in the middle", "app/**/.env\n", "app/.env app/deep/.env"},
		{"double star at the end", "app/**\n", "app/.env app/deep/.env"},
		{"escapes", "\\#secret.tmp\n\\!secret.tmp\nsecret\\ b.tmp\n", "!secret.tmp #secret.tmp secret b.tmp"},
		{"an escaped trailing blank", "secret b.tmp\\ \n", "secret b.tmp "},
		{"odd names", "*secret?n.tmp\n-secret.tmp\nümlaut.tmp\n", "-secret.tmp secret\nn.tmp ümlaut.tmp"},

		{"taking out", ".env*\n!.env.local\n", ".env app/.env app/deep/.env"},
		{"a repeated line counts where it stands last", ".env\n!.env\n.env\n!/.env\n", "app/.env app/deep/.env"},
		{"the last line wins", "!.env\n.env\n", ".env app/.env app/deep/.env"},
		{"taking out below a folder", ".env\n!app/deep/\n", ".env app/.env app/deep/.env"},
		{"a folder of a file name", ".env/\n", ""},

		{"an ignored folder", "node_modules/\n", "node_modules/"},
		{"an ignored folder without a slash", "node_modules\n", "node_modules/"},
		{"a folder that is not ignored", "notes/\nlogs\n", "logs/a.log logs/b.log notes/n.log"},
		{"an anchored folder", "/top\n", "top/"},
		{"everything", "*\n!node_modules/\n!vendor/\n!odd\n!.worktrees\n!secret*\n!*.tmp\n!*.log\n!.claude\n", ".env .env.local app/.env app/deep/.env build/out.o config/local.json global.key logs/a.log logs/b.log notes/n.log pkg/.claude/ private.key top/"},
		{"a file cannot leave a matched folder", "node_modules/\n!node_modules/a/b/c/big\n", "node_modules/"},
		{"a folder without one file", "node_modules/**\n!node_modules/**/\n!node_modules/a/b/c/big\n", "node_modules/a/b/c/s node_modules/x/.env node_modules/x/x.js"},
		{"the content of a folder without one", "vendor/*\n!vendor/config.json\n!vendor/nested\n", "vendor/p/"},

		{"a double star does not reach an ignored folder", "**/config.json\n", ""},
		{"naming the folder does", "vendor/**/config.json\n", "vendor/config.json vendor/p/config.json"},
		{"naming the folder beside a plain name", ".env\nvendor/**/config.json\n", ".env app/.env app/deep/.env vendor/config.json vendor/p/config.json"},
		{"a double star with a name of the path does", "**/.claude/skills/*.md\n", ".claude/skills/b.md .claude/x/.claude/skills/c.md pkg/.claude/skills/a.md"},
		{"nor does a star in front", "*/config.json\n*/*/.env\n", "app/deep/.env"},
		{"a name with a star does", "ven*/config.json\n", "vendor/config.json"},
		{"after a double star too", "**/ven*/config.json\n**/*dor/p/config.json\n", "vendor/config.json"},
		{"an escaped name does", "\\vendor/config.json\n**/\\vendor/p/config.json\n", "vendor/config.json vendor/p/config.json"},
		{"a slash in front of the double star", "/**/.claude/skills/*.md\n", ".claude/skills/b.md .claude/x/.claude/skills/c.md pkg/.claude/skills/a.md"},
		{"and all below", "**/.claude/**\n", ".claude/skills/ .claude/x/ pkg/.claude/skills/"},
		{"but only in that folder", "**/top/a\n", "top/a"},
		{"taking out below a reached folder", "**/.claude/skills/*\n!*.sh\n", ".claude/skills/b.md .claude/x/.claude/skills/c.md pkg/.claude/skills/a.md"},
		{"a folder with an odd name", "**/odd/**/v\n", "odd/a\nb*[/k/v odd/aXb*[/k/v"},

		{"another repository is named alone", ".worktrees/\n", ".worktrees/"},
		{"and never looked into", ".worktrees/**/.env\nvendor/**/config.json\n", "vendor/config.json vendor/p/config.json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := New(dir).IgnoredMatching(context.Background(), []byte(tc.patterns))
			if err != nil {
				t.Fatal(err)
			}
			slices.Sort(got)
			if list := strings.Join(got, " "); list != tc.want {
				t.Fatalf("%q names\n%q, want\n%q", tc.patterns, list, tc.want)
			}
		})
	}
}

// Another folder than the pattern names is never reached, whatever its name
// means in a pattern.
func TestAReachedFolderIsMatchedByItsOwnName(t *testing.T) {
	lines := patternLines([]byte("**/k/v\n"))
	got, err := reachingPatterns(context.Background(), lines, []string{"a*[\\?\nb/k/", "other/"})
	want := "/a\\*\\[\\\\\\??b/k/v\n/a\\*\\[\\\\\\??b/k/**/k/v\n"
	if err != nil || string(got) != want {
		t.Fatalf("got %q %v, want %q", got, err, want)
	}
}

func TestReachingPatternsStayBounded(t *testing.T) {
	deep := []string{strings.Repeat("a/", 300)}
	repeated, err := reachingPatterns(context.Background(), patternLines([]byte(strings.Repeat("**/a/y\n", 150_000))), deep)
	if err != nil || len(repeated) > 1<<20 {
		t.Fatalf("a repeated line gave %d bytes, %v", len(repeated), err)
	}
	var many strings.Builder
	for i := range 80_000 {
		fmt.Fprintf(&many, "**/a/%d\n", i)
	}
	lines := patternLines([]byte(many.String()))
	if got, err := reachingPatterns(context.Background(), lines, deep); err != errReachesTooFar {
		t.Fatalf("patterns beyond the limit gave %d bytes, %v", len(got), err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := reachingPatterns(ctx, lines, []string{"other/"}); err != context.Canceled {
		t.Fatalf("an ended context gave %v", err)
	}
}
