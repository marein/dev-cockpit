package opencode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestEnvCarriesTheTUISettings(t *testing.T) {
	for name, err := range map[string]error{"theme written": nil, "theme refused": os.ErrPermission} {
		env := runtime{notifyInbox: "/inbox", ensureTheme: func() error { return err }}.Env()
		if env[cliConfigEnv] != cliConfig {
			t.Errorf("%s: the session environment misses the settings: %v", name, env)
		}
		if env[notifyEnv] != "/inbox" {
			t.Errorf("%s: the session environment misses the notify inbox: %v", name, env)
		}
	}
	var config struct {
		Theme  struct{ Name, Mode string }
		Scroll struct{ Speed int }
		Tabs   struct{ Mode string }
	}
	if err := json.Unmarshal([]byte(cliConfig), &config); err != nil {
		t.Fatalf("the settings are no JSON: %v", err)
	}
	if config.Theme.Name != themeName || config.Theme.Mode != "system" {
		t.Errorf("theme = %+v, want %s following the terminal", config.Theme, themeName)
	}
	if config.Scroll.Speed != 1 || config.Tabs.Mode != "off" {
		t.Errorf("scroll speed %d and tabs %q, want 1 and off", config.Scroll.Speed, config.Tabs.Mode)
	}
}

func TestEnsureThemeWritesTheThemeAndNothingOfTheUser(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := filepath.Join(configDir(), "themes", themeName+".json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	kept := map[string]string{"cli.json": `{"theme":{"name":"nord"}}`, "tui.json": `{"theme":"nord"}`}
	files := map[string]string{"dev-cockpit-config.json": "{}", "dev-cockpit-tui.json": "{}"}
	for name, content := range kept {
		files[name] = content
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(configDir(), name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, []byte(`{"theme": {}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := ensureTheme(); err != nil {
			t.Fatal(err)
		}
	}
	if content, _ := os.ReadFile(path); string(content) != terminalTheme {
		t.Error("a stale theme has to be brought current")
	}
	for name := range files {
		content, err := os.ReadFile(filepath.Join(configDir(), name))
		if want, user := kept[name]; user && string(content) != want {
			t.Errorf("%s is the user's and changed: %q, %v", name, content, err)
		} else if !user && !os.IsNotExist(err) {
			t.Errorf("%s of opencode 1 stayed behind: %v", name, err)
		}
	}
}

// opencode 2 turns a slot number into a fixed VGA color and draws a text in
// "none" invisible, and it falls back to its own theme over one broken value.
func TestThemeNamesRealColors(t *testing.T) {
	var theme struct {
		Theme map[string]json.RawMessage `json:"theme"`
	}
	if err := json.Unmarshal([]byte(terminalTheme), &theme); err != nil {
		t.Fatalf("theme is no JSON: %v", err)
	}
	hex := regexp.MustCompile(`^#[0-9a-f]{6}$`)
	for key, raw := range theme.Theme {
		if key == "background" || key == "diffContextBg" {
			if string(raw) != `"none"` {
				t.Errorf("%s has to leave the terminal's background, got %s", key, raw)
			}
			continue
		}
		var color struct{ Dark, Light string }
		if err := json.Unmarshal(raw, &color); err != nil || !hex.MatchString(color.Dark) || !hex.MatchString(color.Light) {
			t.Errorf("%s needs a color per mode, got %s", key, raw)
		}
	}
}
