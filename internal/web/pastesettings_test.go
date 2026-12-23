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

func TestTheGeneralFormSavesThePasteThresholds(t *testing.T) {
	r, s := modelSettingsServer(t)
	r.GET("/settings/general", s.handleSettingsGeneral)
	r.POST("/settings/general", s.handleSettingsGeneralSave)

	page := getPage(t, r, "/settings/general")
	for _, want := range []string{
		`name="paste_assistant" value="0"`,
		`name="paste_assistant" value="1" checked`,
		`name="paste_assistant_chars" min="500" max="32768" step="1" required inputmode="numeric" value="7500"`,
		`Between 500 and 32768, 7500 by default.`,
		`name="paste_coder" value="0"`,
		`name="paste_coder" value="1" checked`,
		`name="paste_coder_chars" min="500" max="16000" step="1" required inputmode="numeric" value="7500"`,
		`Between 500 and 16000, 7500 by default.`,
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("the page lacks %s", want)
		}
	}

	save := func(values url.Values) int {
		values.Set("form", "general")
		return postForm(t, r, "/settings/general", values).Code
	}
	if code := save(url.Values{"paste_assistant": {"0", "1"}, "paste_assistant_chars": {" 1200 "}, "paste_coder": {"0", "1"}, "paste_coder_chars": {"900"}}); code != http.StatusSeeOther {
		t.Fatalf("a valid save answered %d", code)
	}
	if a, c := assistantPaste.chars(s.settings), coderPaste.chars(s.settings); a != 1200 || c != 900 {
		t.Fatalf("saved 1200 and 900, reads %d and %d", a, c)
	}
	for _, key := range []string{assistantPaste.key, coderPaste.key} {
		if _, ok := s.settings.Lookup(key); ok {
			t.Fatalf("switched on, %s is stored", key)
		}
	}
	if code := save(url.Values{"paste_assistant": {"0", "1"}, "paste_assistant_chars": {"1200"}, "paste_coder": {"0"}, "paste_coder_chars": {"900"}}); code != http.StatusSeeOther {
		t.Fatalf("switching the coder's off answered %d", code)
	}
	if a, c := assistantPaste.chars(s.settings), coderPaste.chars(s.settings); a != 1200 || c != 0 {
		t.Fatalf("the coder's switched off, reads %d and %d", a, c)
	}
	if !strings.Contains(getPage(t, r, "/settings/general"), `name="paste_coder_chars" min="500" max="16000" step="1" required inputmode="numeric" value="900"`) {
		t.Fatal("switched off, the page forgot the coder's number")
	}
	if code := save(url.Values{"paste_assistant": {"0", "1"}, "paste_assistant_chars": {"7500"}, "paste_coder": {"0", "1"}, "paste_coder_chars": {"7500"}}); code != http.StatusSeeOther {
		t.Fatalf("the defaults answered %d", code)
	}
	for _, key := range []string{assistantPaste.charsKey, coderPaste.charsKey} {
		if _, ok := s.settings.Lookup(key); ok {
			t.Fatalf("the default is stored as a number under %s", key)
		}
	}

	s.settings.Set(assistantPaste.charsKey, "2000")
	s.settings.Set(coderPaste.charsKey, "3000")
	for _, tc := range []struct {
		target pasteTarget
		values []string
		error  string
	}{
		{assistantPaste, []string{"499", "32769", "-1", "", "12.5", "lots", strings.Repeat("9", 400)}, "Between 500 and 32768 characters."},
		{coderPaste, []string{"499", "16001", "32768", "", "lots"}, "Between 500 and 16000 characters."},
	} {
		for _, sent := range tc.values {
			form := url.Values{
				"form": {"general"}, "restore": {"on"},
				"paste_assistant": {"0", "1"}, "paste_assistant_chars": {"2000"},
				"paste_coder": {"0", "1"}, "paste_coder_chars": {"3000"},
			}
			form.Set(tc.target.field+"_chars", sent)
			rec := postForm(t, r, "/settings/general", form)
			body := rec.Body.String()
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("%s %q answered %d", tc.target.field, sent, rec.Code)
			}
			shown := sent
			if len(shown) > 20 {
				shown = shown[:20]
			}
			for _, want := range []string{"is-invalid", tc.error, `name="` + tc.target.field + `_chars" min="500" max="` + strconv.Itoa(tc.target.max) + `" step="1" required inputmode="numeric" value="` + shown + `"`, `name="restore" value="on" checked`} {
				if !strings.Contains(body, want) {
					t.Fatalf("%s %q: the refusal lacks %s", tc.target.field, sent, want)
				}
			}
			if strings.Count(body, "is-invalid") != 1 {
				t.Fatalf("%s %q: the refusal marks %d fields", tc.target.field, sent, strings.Count(body, "is-invalid"))
			}
			if s.settings.Get(restore.SettingKey) == "on" || assistantPaste.chars(s.settings) != 2000 || coderPaste.chars(s.settings) != 3000 {
				t.Fatalf("%s %q: a refused save stored something", tc.target.field, sent)
			}
		}
	}

	if code := save(url.Values{"restore": {"on"}}); code != http.StatusSeeOther {
		t.Fatalf("a form without the paste fields answered %d", code)
	}
	if a, c := assistantPaste.chars(s.settings), coderPaste.chars(s.settings); a != 2000 || c != 3000 {
		t.Fatalf("a form without the paste fields moved the thresholds to %d and %d", a, c)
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
