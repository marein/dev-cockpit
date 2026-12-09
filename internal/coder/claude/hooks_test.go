package claude

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/coder"
)

const hookSettings = `{
  "theme": "auto",
  "permissions": {"allow": ["Bash(ls)"]},
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {"type": "command", "command": "bash /x/guard.sh", "timeout": 40, "statusMessage": "Guarding", "async": true},
          {"type": "prompt", "prompt": "Is this safe?"}
        ]
      }
    ],
    "Stop": [{"hooks": [{"type": "command", "command": "bash /x/lint.sh"}]}]
  },
  "futureKey": {"nested": [1, 2.50, "x"]}
}`

func newHookFixture(t *testing.T, settings string) (*hookRepository, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if settings != "" {
		if err := os.WriteFile(path, []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return &hookRepository{settings: path, plugins: filepath.Join(dir, "plugins"), inbox: filepath.Join(dir, "inbox")}, path
}

func hookBy(t *testing.T, r *hookRepository, match func(coder.Hook) bool) coder.Hook {
	t.Helper()
	hooks, err := r.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hooks {
		if match(h) {
			return h
		}
	}
	t.Fatalf("no such hook in %+v", hooks)
	return coder.Hook{}
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestAnEditKeepsEveryOtherKeyAndEveryHookThePageDoesNotKnow(t *testing.T) {
	r, path := newHookFixture(t, hookSettings)
	guard := hookBy(t, r, func(h coder.Hook) bool { return h.Command == "bash /x/guard.sh" })
	if !guard.Editable || guard.Timeout != 40 || guard.StatusMessage != "Guarding" || guard.Matcher != "Bash" {
		t.Fatalf("guard read as %+v", guard)
	}
	if _, err := r.Update(guard.ID, coder.HookInput{Event: "PreToolUse", Matcher: "Bash", Command: "bash /x/guard2.sh && echo <ok>"}); err != nil {
		t.Fatal(err)
	}

	doc := readJSON(t, path)
	if doc["theme"] != "auto" || doc["futureKey"] == nil || doc["permissions"] == nil {
		t.Fatalf("other keys lost: %v", doc)
	}
	entries := doc["hooks"].(map[string]any)["PreToolUse"].([]any)[0].(map[string]any)["hooks"].([]any)
	edited := entries[0].(map[string]any)
	if edited["command"] != "bash /x/guard2.sh && echo <ok>" || edited["async"] != true {
		t.Fatalf("edited hook is %v", edited)
	}
	if _, ok := edited["timeout"]; ok {
		t.Fatalf("a cleared timeout stays: %v", edited)
	}
	if prompt := entries[1].(map[string]any); prompt["type"] != "prompt" || prompt["prompt"] != "Is this safe?" {
		t.Fatalf("the prompt hook changed: %v", prompt)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "&& echo <ok>") || !strings.Contains(string(raw), "2.50") {
		t.Fatalf("the file escaped a command or rewrote a number:\n%s", raw)
	}
}

func TestAHookOfATypeThePageDoesNotKnowIsListedReadOnly(t *testing.T) {
	r, _ := newHookFixture(t, hookSettings)
	prompt := hookBy(t, r, func(h coder.Hook) bool { return h.Type == "prompt" })
	if prompt.Editable {
		t.Fatal("a prompt hook is editable")
	}
	if _, err := r.Delete(prompt.ID); !errors.Is(err, coder.ErrHookReadOnly) {
		t.Fatalf("delete answered %v", err)
	}
}

func TestACreatedHookJoinsTheGroupOfItsMatcherOrOpensOne(t *testing.T) {
	r, path := newHookFixture(t, hookSettings)
	if _, err := r.Create(coder.HookInput{Event: "PreToolUse", Matcher: "Bash", Command: "one", Timeout: "5"}); err != nil {
		t.Fatal(err)
	}
	created, err := r.Create(coder.HookInput{Event: "PreToolUse", Matcher: "Edit", Command: "two", StatusMessage: "Two"})
	if err != nil {
		t.Fatal(err)
	}
	groups := readJSON(t, path)["hooks"].(map[string]any)["PreToolUse"].([]any)
	if len(groups) != 2 {
		t.Fatalf("groups: %v", groups)
	}
	bash := groups[0].(map[string]any)["hooks"].([]any)
	if len(bash) != 3 || bash[2].(map[string]any)["timeout"] != float64(5) {
		t.Fatalf("bash group: %v", bash)
	}
	if edit := groups[1].(map[string]any); edit["matcher"] != "Edit" {
		t.Fatalf("new group: %v", edit)
	}
	if found, err := r.Find(created.ID); err != nil || found.Command != "two" || found.StatusMessage != "Two" {
		t.Fatalf("the created hook is not found under its id: %+v %v", found, err)
	}
}

func TestAHookThatChangesItsEventMovesAndLeavesNoEmptyGroupBehind(t *testing.T) {
	r, path := newHookFixture(t, hookSettings)
	lint := hookBy(t, r, func(h coder.Hook) bool { return h.Command == "bash /x/lint.sh" })
	moved, err := r.Update(lint.ID, coder.HookInput{Event: "SessionEnd", Command: "bash /x/lint.sh"})
	if err != nil {
		t.Fatal(err)
	}
	byEvent := readJSON(t, path)["hooks"].(map[string]any)
	if _, ok := byEvent["Stop"]; ok {
		t.Fatalf("Stop stays empty: %v", byEvent)
	}
	if byEvent["SessionEnd"] == nil || moved.Event != "SessionEnd" {
		t.Fatalf("not moved: %v", byEvent)
	}
}

func TestDeletingTheLastHookRemovesTheHooksKeyAlone(t *testing.T) {
	r, path := newHookFixture(t, `{"model": "opus", "hooks": {"Stop": [{"hooks": [{"type": "command", "command": "x"}]}]}}`)
	stop := hookBy(t, r, func(h coder.Hook) bool { return h.Command == "x" })
	if _, err := r.Delete(stop.ID); err != nil {
		t.Fatal(err)
	}
	doc := readJSON(t, path)
	if _, ok := doc["hooks"]; ok || doc["model"] != "opus" {
		t.Fatalf("file is %v", doc)
	}
}

func TestAFormOfAHookThatChangedSinceFindsNothing(t *testing.T) {
	r, path := newHookFixture(t, hookSettings)
	lint := hookBy(t, r, func(h coder.Hook) bool { return h.Command == "bash /x/lint.sh" })
	if err := os.WriteFile(path, []byte(strings.Replace(hookSettings, "lint.sh", "lint2.sh", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Delete(lint.ID); !errors.Is(err, coder.ErrHookNotFound) {
		t.Fatalf("delete answered %v", err)
	}
	if !strings.Contains(string(must(os.ReadFile(path))), "lint2.sh") {
		t.Fatal("the changed hook was touched")
	}
}

func TestTheCockpitsOwnHooksAreListedManagedAndRefused(t *testing.T) {
	r, _ := newHookFixture(t, "")
	hooks, err := r.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(hooks) != len(turnHooks) {
		t.Fatalf("listed %d hooks, want the %d turn hooks", len(hooks), len(turnHooks))
	}
	for _, h := range hooks {
		if !h.Managed || h.Editable || !strings.Contains(h.Command, r.inbox) {
			t.Fatalf("managed hook read as %+v", h)
		}
	}
	if _, err := r.Update(hooks[0].ID, coder.HookInput{Event: "Stop", Command: "x"}); !errors.Is(err, coder.ErrHookReadOnly) {
		t.Fatalf("update answered %v", err)
	}
	if _, err := r.Delete(hooks[0].ID); !errors.Is(err, coder.ErrHookReadOnly) {
		t.Fatalf("delete answered %v", err)
	}
}

func TestEveryTurnHookIsAnEventTheFormOffers(t *testing.T) {
	for _, event := range turnHooks {
		if !slices.Contains(hookEvents, event) {
			t.Errorf("%s is missing from hookEvents", event)
		}
	}
}

func TestAFileThatIsNoJSONIsNeverWritten(t *testing.T) {
	r, path := newHookFixture(t, `{"hooks": {`)
	if _, err := r.Create(coder.HookInput{Event: "Stop", Command: "x"}); err == nil {
		t.Fatal("a broken file took a hook")
	}
	if string(must(os.ReadFile(path))) != `{"hooks": {` {
		t.Fatal("the broken file was rewritten")
	}
	if hooks, err := r.List(); err == nil || len(hooks) != len(turnHooks) {
		t.Fatalf("list answered %d hooks, %v", len(hooks), err)
	}
}

func TestTheWriteReplacesTheFileBehindASymlinkAndKeepsItsMode(t *testing.T) {
	r, link := newHookFixture(t, "")
	target := filepath.Join(t.TempDir(), "real.json")
	if err := os.WriteFile(target, []byte(`{"theme": "dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Create(coder.HookInput{Event: "Stop", Command: "x"}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the symlink was replaced: %v", err)
	}
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode is %v, %v", info.Mode(), err)
	}
	if doc := readJSON(t, target); doc["theme"] != "dark" || doc["hooks"] == nil {
		t.Fatalf("target holds %v", doc)
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(target), "*.tmp"))
	if len(left) > 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}

func TestAnEnabledPluginsHooksAreListedReadOnlyWithItsScripts(t *testing.T) {
	r, _ := newHookFixture(t, `{"enabledPlugins": {"guard@market": true, "off@market": false}}`)
	root := filepath.Join(t.TempDir(), "guard")
	writeFile(t, filepath.Join(root, "hooks", "hooks.json"), `{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "bash \"${CLAUDE_PLUGIN_ROOT}/hooks/stop.sh\""}]}]}}`)
	writeFile(t, filepath.Join(root, "hooks", "stop.sh"), "#!/bin/sh\necho stop\n")
	offRoot := filepath.Join(t.TempDir(), "off")
	writeFile(t, filepath.Join(offRoot, "hooks", "hooks.json"), `{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "off"}]}]}}`)
	installed, _ := json.Marshal(map[string]any{"plugins": map[string]any{
		"guard@market": []any{map[string]any{"scope": "user", "installPath": root}},
		"off@market":   []any{map[string]any{"scope": "user", "installPath": offRoot}},
	}})
	writeFile(t, filepath.Join(r.plugins, "installed_plugins.json"), string(installed))

	hooks, _ := r.List()
	var plugin []coder.Hook
	for _, h := range hooks {
		if h.Plugin != "" {
			plugin = append(plugin, h)
		}
	}
	if len(plugin) != 1 || plugin[0].Plugin != "guard@market" || plugin[0].Editable || plugin[0].Script != "stop.sh" {
		t.Fatalf("plugin hooks: %+v", plugin)
	}
	scripts := r.Scripts(plugin[0].ID)
	if len(scripts) != 1 || scripts[0].Path != filepath.Join(root, "hooks", "stop.sh") || scripts[0].Text != "#!/bin/sh\necho stop\n" {
		t.Fatalf("scripts: %+v", scripts)
	}
	if _, err := r.Delete(plugin[0].ID); !errors.Is(err, coder.ErrHookReadOnly) {
		t.Fatalf("delete answered %v", err)
	}
}

func TestOnlyTextFilesTheCommandNamesAreShownAsScripts(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.sh"), "echo a\n")
	writeFile(t, filepath.Join(dir, "bin"), "\x7fELF\x00\x01")
	writeFile(t, filepath.Join(dir, "big.sh"), strings.Repeat("x", maxScriptBytes+1))
	command := "bash " + filepath.Join(dir, "a.sh") + " " + filepath.Join(dir, "bin") + " " + filepath.Join(dir, "big.sh") + " " + filepath.Join(dir, "missing.sh") + " " + dir
	scripts := readScripts(command, dir, "")
	if len(scripts) != 2 || scripts[0].Text != "echo a\n" || scripts[1].Text != "" || scripts[1].Note == "" {
		t.Fatalf("scripts: %+v", scripts)
	}
}

func TestAHookPageShowsNoFileOutsideItsRootNotEvenThroughALink(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeFile(t, filepath.Join(home, ".ssh", "id_ed25519"), "PRIVATE KEY\n")
	writeFile(t, filepath.Join(home, ".claude", "hooks", "ok.sh"), "echo ok\n")
	if err := os.Symlink(filepath.Join(home, ".ssh", "id_ed25519"), filepath.Join(home, ".claude", "hooks", "key")); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(home, ".claude", "settings.json")
	writeFile(t, settings, `{"hooks": {"Stop": [{"hooks": [
		{"type": "command", "command": "ssh -i ~/.ssh/id_ed25519 host notify"},
		{"type": "command", "command": "bash ~/.claude/hooks/ok.sh ~/.claude/hooks/key ~/.claude/../.ssh/id_ed25519 $HOME/.ssh/id_ed25519"}
	]}]}}`)
	r := &hookRepository{settings: settings, plugins: filepath.Join(home, ".claude", "plugins")}
	key := hookBy(t, r, func(h coder.Hook) bool { return strings.HasPrefix(h.Command, "ssh") })
	if scripts := r.Scripts(key.ID); len(scripts) != 0 {
		t.Fatalf("a command naming ~/.ssh/id_ed25519 shows %+v", scripts)
	}
	mixed := hookBy(t, r, func(h coder.Hook) bool { return strings.HasPrefix(h.Command, "bash") })
	scripts := r.Scripts(mixed.ID)
	if len(scripts) != 1 || scripts[0].Path != filepath.Join(home, ".claude", "hooks", "ok.sh") {
		t.Fatalf("scripts: %+v", scripts)
	}
	plugin := filepath.Join(home, ".claude", "plugins", "guard")
	writeFile(t, filepath.Join(plugin, "hooks", "run.sh"), "echo run\n")
	got := readScripts("bash ${CLAUDE_PLUGIN_ROOT}/hooks/run.sh ~/.ssh/id_ed25519 ${CLAUDE_PLUGIN_ROOT}/../../hooks/ok.sh", plugin, plugin)
	if len(got) != 1 || got[0].Text != "echo run\n" {
		t.Fatalf("a plugin's hook shows %+v", got)
	}
}

func TestAHookIsNotAddedToAnEventWhoseValueIsNoList(t *testing.T) {
	r, path := newHookFixture(t, `{"hooks": {"Stop": {"note": "wip"}}}`)
	before, _ := os.ReadFile(path)
	if _, err := r.Create(coder.HookInput{Event: "Stop", Command: "echo stop"}); !errors.Is(err, errEventNotAList) {
		t.Fatalf("create answered %v", err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatalf("the file became %s", after)
	}
}

func TestAHookIsNamedByTheLastFileItsCommandNames(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "sg-python.sh"), "exec python3 \"$@\"\n")
	writeFile(t, filepath.Join(dir, "ensure_agent_sdk.py"), "print()\n")
	for command, want := range map[string]string{
		`bash "${CLAUDE_PLUGIN_ROOT}/sg-python.sh" "${CLAUDE_PLUGIN_ROOT}/ensure_agent_sdk.py"`: "ensure_agent_sdk.py",
		"bash ${CLAUDE_PLUGIN_ROOT}/sg-python.sh ${CLAUDE_PLUGIN_ROOT}/missing.py":              "sg-python.sh",
		"bash ${CLAUDE_PLUGIN_ROOT}/sg-python.sh ${CLAUDE_PLUGIN_ROOT}":                         "sg-python.sh",
		"echo done": "",
	} {
		if got := scriptName(command, dir); got != want {
			t.Errorf("%s is named %q, want %q", command, got, want)
		}
	}
}

func TestAHookIsRefusedWithoutACommandAnEventItKnowsOrAPositiveTimeout(t *testing.T) {
	r, _ := newHookFixture(t, "")
	for _, c := range []struct {
		field string
		in    coder.HookInput
	}{
		{"event", coder.HookInput{Event: "Whenever", Command: "x"}},
		{"command", coder.HookInput{Event: "Stop", Command: "  "}},
		{"timeout", coder.HookInput{Event: "Stop", Command: "x", Timeout: "0"}},
		{"timeout", coder.HookInput{Event: "Stop", Command: "x", Timeout: "-3"}},
		{"timeout", coder.HookInput{Event: "Stop", Command: "x", Timeout: "soon"}},
		{"matcher", coder.HookInput{Event: "Stop", Command: "x", Matcher: "a\nb"}},
	} {
		_, err := r.Create(c.in)
		var field *coder.HookFieldError
		if !errors.As(err, &field) || field.Field != c.field {
			t.Errorf("%+v answered %v, want a refusal at %s", c.in, err, c.field)
		}
	}
	if _, err := os.Stat(r.settings); !os.IsNotExist(err) {
		t.Fatal("a refused hook wrote the file")
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func must(data []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return data
}

func TestASaveKeepsTheOrderOfEveryKeyAndLeavesAmpersandsAndBracketsAsTheyAre(t *testing.T) {
	before := `{
  "theme": "auto",
  "hooks": {
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "cd /x && make lint > /dev/null",
            "statusMessage": "Linting",
            "timeout": 900,
            "async": true
          }
        ]
      }
    ],
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "prompt",
            "prompt": "Safe <yes/no>?"
          }
        ]
      }
    ]
  },
  "permissions": {
    "defaultMode": "auto",
    "allow": [
      "Bash(ls)"
    ]
  },
  "cost": 1.50
}
`
	r, path := newHookFixture(t, before)
	lint := hookBy(t, r, func(h coder.Hook) bool { return h.Event == "Stop" && h.Editable })
	if _, err := r.Update(lint.ID, coder.HookInput{Event: "Stop", Command: "cd /x && make lint2 > /dev/null", StatusMessage: "Linting", Timeout: "900"}); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(before, "make lint >", "make lint2 >", 1)
	if got := string(must(os.ReadFile(path))); got != want {
		t.Fatalf("the file changed beyond the command:\n%s", got)
	}
}
