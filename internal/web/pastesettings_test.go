package web

import (
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/restore"
	"github.com/marein/dev-cockpit/internal/settings"
	"github.com/marein/dev-cockpit/internal/share"
	"github.com/marein/dev-cockpit/internal/shell"
	"github.com/marein/dev-cockpit/internal/tmux"
	"github.com/marein/dev-cockpit/internal/web/render"
)

func TestThePasteThresholdsReadTheStore(t *testing.T) {
	for _, target := range []pasteTarget{assistantPaste, coderPaste} {
		if got := target.chars(nil); got != target.def {
			t.Fatalf("%s, no store: %d, want %d", target.field, got, target.def)
		}
		max := strconv.Itoa(target.max)
		over := strconv.Itoa(target.max + 1)
		for _, tc := range []struct {
			on, chars string
			want      int
		}{
			{"", "", target.def},
			{"", "1200", 1200},
			{"", "500", 500},
			{"", max, target.max},
			{"", "499", target.def},
			{"", over, target.def},
			{"", "many", target.def},
			{"off", "1200", 0},
		} {
			store := settings.New(filepath.Join(t.TempDir(), "settings.json"))
			if tc.on != "" {
				store.Set(target.key, tc.on)
			}
			if tc.chars != "" {
				store.Set(target.charsKey, tc.chars)
			}
			if got := target.chars(store); got != tc.want {
				t.Errorf("%s, stored %q %q: %d, want %d", target.field, tc.on, tc.chars, got, tc.want)
			}
		}
	}
	if assistantPaste.def != 7500 || coderPaste.def != 7500 || coderPaste.max != tmux.MaxPasteBytes {
		t.Fatalf("the defaults or the coder's bound moved: %d %d %d", assistantPaste.def, coderPaste.def, coderPaste.max)
	}
}

// Each page saves the threshold of its own kind, beside whatever else it holds.
func TestAPasteThresholdSavesOnItsPage(t *testing.T) {
	for _, tc := range []struct {
		path   string
		target pasteTarget
		other  pasteTarget
	}{
		{settingsTerminalsPath, coderPaste, assistantPaste},
		{assistantThreadSettingsPath, assistantPaste, coderPaste},
	} {
		t.Run(tc.path, func(t *testing.T) {
			ss := newSharingSession(t)
			s, field, max := ss.s, tc.target.field, strconv.Itoa(tc.target.max)
			s.settings.Set(tc.other.charsKey, "3000")
			number := func(value string) string {
				return `name="` + field + `_chars" min="500" max="` + max + `" step="1" required inputmode="numeric" value="` + value + `"`
			}
			page := ss.get(tc.path)
			for _, want := range []string{`name="` + field + `" value="0"`, `name="` + field + `" value="1" checked`, number("7500"), "Between 500 and " + max + ", 7500 by default."} {
				if !strings.Contains(page, want) {
					t.Fatalf("the page lacks %s", want)
				}
			}
			if strings.Contains(page, tc.other.field) {
				t.Fatal("the page carries the other threshold too")
			}

			for _, save := range []struct {
				on      []string
				chars   string
				reads   int
				shows   string
				key     bool
				charKey bool
			}{
				{[]string{"0", "1"}, " 1200 ", 1200, "1200", false, true},
				{[]string{"0"}, "900", 0, "900", true, true},
				{[]string{"0", "1"}, "7500", 7500, "7500", false, false},
			} {
				rec := ss.post(tc.path, url.Values{field: save.on, field + "_chars": {save.chars}})
				if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), tc.path) {
					t.Fatalf("%v answered %d to %s", save, rec.Code, rec.Header().Get("Location"))
				}
				_, key := s.settings.Lookup(tc.target.key)
				_, charKey := s.settings.Lookup(tc.target.charsKey)
				if got := tc.target.chars(s.settings); got != save.reads || key != save.key || charKey != save.charKey {
					t.Fatalf("%v reads %d, stored %v %v", save, got, key, charKey)
				}
				if !strings.Contains(ss.get(tc.path), number(save.shows)) {
					t.Fatalf("%v does not show %s", save, save.shows)
				}
			}

			s.settings.Set(tc.target.charsKey, "2000")
			for _, sent := range []string{"499", strconv.Itoa(tc.target.max + 1), "-1", "", "12.5", "lots", strings.Repeat("9", 400)} {
				rec := ss.post(tc.path, url.Values{
					field: {"0", "1"}, field + "_chars": {sent},
					"restore": {"off", "on"}, "history": {"off", "on"}, "unfold-done": {"0", "1"},
				})
				shown := sent[:min(len(sent), 20)]
				body := rec.Body.String()
				if rec.Code != http.StatusUnprocessableEntity || strings.Count(body, "is-invalid") != 1 || !strings.Contains(body, "Between 500 and "+max+" characters.") || !strings.Contains(body, number(shown)) {
					t.Fatalf("%q answered %d: %s", sent, rec.Code, body)
				}
				kept := []string{`name="restore" value="on" checked>`, `name="history" value="on" checked>`}
				if tc.path == assistantThreadSettingsPath {
					kept = []string{`name="unfold-done" value="1" role="switch" aria-label="Done arrives unfolded" checked>`}
				}
				for _, want := range kept {
					if !strings.Contains(body, want) {
						t.Fatalf("%q: the refusal lost %s", sent, want)
					}
				}
				if tc.target.chars(s.settings) != 2000 || s.settings.Get(restore.SettingKey) == "on" || s.settings.Get(shell.HistorySettingKey) == "on" || NoteUnfolded(s.settings, noteKindDone) {
					t.Fatalf("%q: a refused save stored something", sent)
				}
			}

			if rec := ss.post(tc.path, url.Values{}); rec.Code != http.StatusSeeOther || tc.target.chars(s.settings) != 2000 {
				t.Fatalf("a form without the threshold answered %d and left %d", rec.Code, tc.target.chars(s.settings))
			}
			if got := tc.other.chars(s.settings); got != 3000 {
				t.Fatalf("the other threshold moved to %d", got)
			}
		})
	}
}

func TestTheComposerGetsThePasteThreshold(t *testing.T) {
	sa := newSharedAssistant(t)
	s := sa.s
	current, err := s.assistants.Get(sa.id)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		on, chars string
		want      int
	}{
		{"", "", assistantPaste.def},
		{"", "900", 900},
		{"off", "900", 0},
	} {
		s.settings.Delete(assistantPaste.key)
		s.settings.Delete(assistantPaste.charsKey)
		if tc.on != "" {
			s.settings.Set(assistantPaste.key, tc.on)
		}
		if tc.chars != "" {
			s.settings.Set(assistantPaste.charsKey, tc.chars)
		}
		if got := s.assistantData(current, "").PasteFileChars; got != tc.want {
			t.Errorf("stored %q %q: the composer gets %d, want %d", tc.on, tc.chars, got, tc.want)
		}
	}
}

// The files dialog carries the threshold and the limit for the owner while
// on, nothing while off or for a guest.
func TestTheCoderFilesDialogGetsThePasteThreshold(t *testing.T) {
	_, s := modelSettingsServer(t)
	tmpl := render.HTMLTemplate(s.assets.assetPath, "test", "test", s.plugins, nil)
	dialog := func(acc render.Access) string {
		var out strings.Builder
		data := render.CoderFilesData{Page: render.Page{Access: acc}, Identifier: "c1", PasteFile: s.coderPasteFile(acc)}
		if err := tmpl.ExecuteTemplate(&out, "coder_files_modal.gohtml", data); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	guest := render.GuestAccess("/share/t", share.Share{}, share.KindProject, "shop")
	s.settings.Set(coderPaste.charsKey, "900")
	if got := dialog(render.Access{}); !strings.Contains(got, `data-coder-file-upload-form data-paste-file-chars="900" data-paste-file-bytes="16000" data-no-pe`) {
		t.Fatalf("the owner's dialog lacks the threshold: %s", got)
	}
	if got := dialog(guest); strings.Contains(got, "data-paste-file") {
		t.Fatalf("a guest's dialog carries the threshold: %s", got)
	}
	s.settings.Set(coderPaste.key, "off")
	if got := dialog(render.Access{}); strings.Contains(got, "data-paste-file") {
		t.Fatalf("switched off, the dialog carries the threshold: %s", got)
	}
}
