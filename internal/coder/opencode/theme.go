package opencode

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// cliConfigEnv carries TUI settings inline. opencode merges them over the
// user's cli.json and never writes them back, so they hold in cockpit
// sessions alone.
const cliConfigEnv = "OPENCODE_CLI_CONFIG_CONTENT"

// themeName is the generated theme's file name under themes/ and the name
// cliConfig selects it by. Without the file opencode shows its own default.
const themeName = "dev-cockpit"

// cliConfig names the mode too, a mode the user locked in cli.json would keep
// the TUI from following the cockpit's theme. The web terminal sends several
// wheel events per notch, so one event moves one line. The tab bar lists the
// other sessions of the directory, which the cockpit has as terminals of their
// own.
const cliConfig = `{"theme":{"name":"` + themeName + `","mode":"system"},"scroll":{"speed":1},"tabs":{"mode":"off"}}`

// terminalTheme leaves the base background to the terminal, which fills it
// from the cockpit's palette. Everything else is a real color: opencode sends
// RGB whatever the terminal says, an ANSI slot number becomes the fixed VGA
// color, and "none" on a text makes it invisible (2.6.4). The colors are
// chosen to read on every palette of the cockpit (TERMINAL_THEMES in
// @dc/terminal), a new palette has to be checked against them.
const terminalTheme = `{
  "$schema": "https://opencode.ai/theme.json",
  "theme": {
    "primary": {"dark": "#8ab4ff", "light": "#1d4ed8"},
    "secondary": {"dark": "#d9a6f5", "light": "#7e22ce"},
    "accent": {"dark": "#e8c26a", "light": "#7c4a03"},
    "error": {"dark": "#ff9090", "light": "#b42318"},
    "warning": {"dark": "#e8c26a", "light": "#7c4a03"},
    "success": {"dark": "#8fd694", "light": "#166534"},
    "info": {"dark": "#6fcfdc", "light": "#0b5d6e"},
    "text": {"dark": "#e6e6e6", "light": "#202020"},
    "textMuted": {"dark": "#a8a8a8", "light": "#5c5c5c"},
    "background": "none",
    "backgroundPanel": {"dark": "#303030", "light": "#eeeeee"},
    "backgroundElement": {"dark": "#444444", "light": "#d0d0d0"},
    "border": {"dark": "#6e6e6e", "light": "#9a9a9a"},
    "borderActive": {"dark": "#c0c0c0", "light": "#404040"},
    "borderSubtle": {"dark": "#6e6e6e", "light": "#9a9a9a"},
    "diffAdded": {"dark": "#8fd694", "light": "#166534"},
    "diffRemoved": {"dark": "#ff9090", "light": "#b42318"},
    "diffContext": {"dark": "#a8a8a8", "light": "#5c5c5c"},
    "diffHunkHeader": {"dark": "#a8a8a8", "light": "#5c5c5c"},
    "diffHighlightAdded": {"dark": "#8fd694", "light": "#166534"},
    "diffHighlightRemoved": {"dark": "#ff9090", "light": "#b42318"},
    "diffAddedBg": {"dark": "#1f3d2a", "light": "#d3f0d9"},
    "diffRemovedBg": {"dark": "#4a2328", "light": "#fadcdc"},
    "diffContextBg": "none",
    "diffLineNumber": {"dark": "#a8a8a8", "light": "#5c5c5c"},
    "diffAddedLineNumberBg": {"dark": "#1f3d2a", "light": "#d3f0d9"},
    "diffRemovedLineNumberBg": {"dark": "#4a2328", "light": "#fadcdc"},
    "markdownText": {"dark": "#e6e6e6", "light": "#202020"},
    "markdownHeading": {"dark": "#d9a6f5", "light": "#7e22ce"},
    "markdownLink": {"dark": "#8ab4ff", "light": "#1d4ed8"},
    "markdownLinkText": {"dark": "#6fcfdc", "light": "#0b5d6e"},
    "markdownCode": {"dark": "#8fd694", "light": "#166534"},
    "markdownBlockQuote": {"dark": "#a8a8a8", "light": "#5c5c5c"},
    "markdownEmph": {"dark": "#e8c26a", "light": "#7c4a03"},
    "markdownStrong": {"dark": "#d9a6f5", "light": "#7e22ce"},
    "markdownHorizontalRule": {"dark": "#a8a8a8", "light": "#5c5c5c"},
    "markdownListItem": {"dark": "#8ab4ff", "light": "#1d4ed8"},
    "markdownListEnumeration": {"dark": "#6fcfdc", "light": "#0b5d6e"},
    "markdownImage": {"dark": "#d9a6f5", "light": "#7e22ce"},
    "markdownImageText": {"dark": "#6fcfdc", "light": "#0b5d6e"},
    "markdownCodeBlock": {"dark": "#e6e6e6", "light": "#202020"},
    "syntaxComment": {"dark": "#a8a8a8", "light": "#5c5c5c"},
    "syntaxKeyword": {"dark": "#d9a6f5", "light": "#7e22ce"},
    "syntaxFunction": {"dark": "#8ab4ff", "light": "#1d4ed8"},
    "syntaxVariable": {"dark": "#6fcfdc", "light": "#0b5d6e"},
    "syntaxString": {"dark": "#8fd694", "light": "#166534"},
    "syntaxNumber": {"dark": "#e8c26a", "light": "#7c4a03"},
    "syntaxType": {"dark": "#6fcfdc", "light": "#0b5d6e"},
    "syntaxOperator": {"dark": "#d9a6f5", "light": "#7e22ce"},
    "syntaxPunctuation": {"dark": "#e6e6e6", "light": "#202020"}
  }
}
`

// ensureTheme puts the theme in place and takes away the two files the
// cockpit wrote for opencode 1, which opencode 2 does not read.
func ensureTheme() error {
	if err := ensureGeneratedFile(filepath.Join(configDir(), "themes", themeName+".json"), terminalTheme); err != nil {
		return err
	}
	// TODO(v2.0.0): drop the removal.
	for _, name := range []string{"dev-cockpit-config.json", "dev-cockpit-tui.json"} {
		if err := os.Remove(filepath.Join(configDir(), name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
