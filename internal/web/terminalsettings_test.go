package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/restore"
	"github.com/marein/dev-cockpit/internal/shell"
)

func (ss *sharingSession) terminals() string {
	stored := func(key string) string {
		value, ok := ss.s.settings.Lookup(key)
		if !ok {
			return "-"
		}
		return value
	}
	return "restore=" + stored(restore.SettingKey) + " history=" + stored(shell.HistorySettingKey)
}

func TestTheTerminalsPageSavesWhatItsFormCarries(t *testing.T) {
	ss := newSharingSession(t)
	const restoreOn, historyOn = `name="restore" value="on" checked`, `name="history" value="on" checked`
	page := ss.get(settingsTerminalsPath)
	if strings.Contains(page, restoreOn) || strings.Contains(page, historyOn) || ss.terminals() != "restore=- history=-" {
		t.Fatalf("before a save the page reads wrongly, stored %s", ss.terminals())
	}
	for _, tc := range []struct {
		form url.Values
		want string
	}{
		{url.Values{"history": {"off", "on"}}, "restore=- history=on"},
		{url.Values{"restore": {"off"}}, "restore=off history=on"},
		{url.Values{}, "restore=off history=on"},
		{url.Values{"restore": {"off", "on"}, "history": {"off"}}, "restore=on history=off"},
		{url.Values{"restore": {"off"}, "history": {"off", "on"}}, "restore=off history=on"},
	} {
		rec := ss.post(settingsTerminalsPath, tc.form)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != settingsTerminalsPath+"#settings-terminals" || ss.terminals() != tc.want {
			t.Fatalf("%v answered %d to %s and stored %s, want %s", tc.form, rec.Code, rec.Header().Get("Location"), ss.terminals(), tc.want)
		}
	}
	page = ss.get(settingsTerminalsPath)
	if strings.Contains(page, restoreOn) || !strings.Contains(page, historyOn) {
		t.Fatal("the page does not show what is stored")
	}
}

// Releases posted four shapes of form to General: restore alone without a form
// field, the shell history alone, both, and both with the paste thresholds.
// Each still saves what it carried and nothing else.
func TestAFormLoadedBeforeGeneralWasSplitStillSaves(t *testing.T) {
	paste := func(assistant, coder string) url.Values {
		return url.Values{"form": {"general"}, "restore": {"on"},
			"paste_assistant": {"0", "1"}, "paste_assistant_chars": {assistant},
			"paste_coder": {"0"}, "paste_coder_chars": {coder}}
	}
	for _, tc := range []struct {
		name             string
		form             url.Values
		code             int
		want             string
		assistant, coder int
		shows            string
	}{
		{"restore alone, unticked", url.Values{}, http.StatusSeeOther, "restore=off history=on", 2000, 3000, ""},
		{"restore alone, ticked", url.Values{"restore": {"on"}}, http.StatusSeeOther, "restore=on history=on", 2000, 3000, ""},
		{"history alone, unticked", url.Values{"form": {"shell-history"}}, http.StatusSeeOther, "restore=- history=off", 2000, 3000, ""},
		{"both, without the thresholds", url.Values{"form": {"general"}, "restore": {"on"}}, http.StatusSeeOther, "restore=on history=off", 2000, 3000, ""},
		{"everything", paste("1200", "900"), http.StatusSeeOther, "restore=on history=off", 1200, 0, ""},
		{"a refused number of the assistants", paste("1", "900"), http.StatusUnprocessableEntity, "restore=on history=off", 2000, 0, `action="` + assistantThreadSettingsPath + `"`},
		{"a refused number of the coders", paste("1200", "1"), http.StatusUnprocessableEntity, "restore=- history=on", 1200, 3000, `action="` + settingsTerminalsPath + `"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ss := newSharingSession(t)
			ss.s.settings.Set(shell.HistorySettingKey, "on")
			ss.s.settings.Set(assistantPaste.charsKey, "2000")
			ss.s.settings.Set(coderPaste.charsKey, "3000")
			rec := ss.post(settingsGeneralPath, tc.form)
			if rec.Code != tc.code || ss.terminals() != tc.want || !strings.Contains(rec.Body.String(), tc.shows) {
				t.Fatalf("answered %d, stored %s", rec.Code, ss.terminals())
			}
			if to := rec.Header().Get("Location"); tc.code == http.StatusSeeOther && to != settingsTerminalsPath+"#settings-terminals" {
				t.Fatalf("leads to %s", to)
			}
			if a, c := assistantPaste.chars(ss.s.settings), coderPaste.chars(ss.s.settings); a != tc.assistant || c != tc.coder {
				t.Fatalf("the thresholds read %d and %d", a, c)
			}
		})
	}
}

func TestTheSettingsStartAtApprovals(t *testing.T) {
	ss := newSharingSession(t)
	send, _ := ownerSession(t, ss.s)
	for path, want := range map[string]struct {
		code int
		to   string
	}{
		"/settings":                {http.StatusSeeOther, settingsApprovalsPath},
		settingsGeneralPath:        {http.StatusPermanentRedirect, settingsTerminalsPath},
		settingsGeneralPath + "?a": {http.StatusPermanentRedirect, settingsTerminalsPath + "?a"},
	} {
		rec := send(httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want.code || rec.Header().Get("Location") != want.to {
			t.Errorf("%s answers %d to %s", path, rec.Code, rec.Header().Get("Location"))
		}
	}
	page := ss.get("/docs")
	link := `href="` + settingsApprovalsPath + `"`
	if !strings.Contains(between(t, page, `class="dc-rail-foot"`, "</div>"), link) || !strings.Contains(between(t, page, `id="settings"`, "</section>"), link) {
		t.Error("the rail or the docs do not lead to Approvals")
	}
	for _, old := range []string{settingsGeneralPath, "/settings/assistant/slack", "/settings/assistant/telegram", "Assistants &rarr; Slack", "Settings &rarr; General"} {
		if strings.Contains(page, old) {
			t.Errorf("the page still names %s", old)
		}
	}
}

var navRow = regexp.MustCompile(`(?s)<a href="([^"]+)" class="[^"]*?( is-nested)?(?: active)?"[^>]*>.*?<span[^>]*>\s*(?:<span>)?([^<]+)</span>|dc-section-head"><i[^>]*></i>([^<]+)<`)

// The rows are sorted by name. The coders stand as one group where Coder
// belongs, in the order they have everywhere.
func TestTheSettingsColumnIsSortedByName(t *testing.T) {
	ss := newSharingSession(t)
	want := []string{"Approvals", "Assistants", "Backup", "Browser", "Coder", "Costs", "Docker", "Editor", "Forges", "Messengers", "Notifications", "Plugins", "Projects", "Sharing", "SSH agent", "Terminals"}
	for _, several := range []bool{false, true} {
		if several {
			ss.s.coders = append(ss.s.coders, ss.s.coders[0])
		}
		for _, path := range []string{settingsApprovalsPath, "/ctx/settings", "/ctx/cockpit"} {
			nav := between(t, ss.get(path), "data-settings-nav", "</nav>")
			var names []string
			nested := 0
			for _, row := range navRow.FindAllStringSubmatch(nav, -1) {
				if row[2] != "" {
					if names[len(names)-1] != "Coder" {
						t.Errorf("%s: %s stands outside its group", path, row[1])
					}
					nested++
					continue
				}
				names = append(names, row[3]+row[4])
			}
			if !slices.Equal(names, want) {
				t.Errorf("%s: the rows are %q", path, names)
			}
			if links := strings.Count(nav, "<a href="); len(names)+nested != links+min(nested, 1) || several != (nested == 2) {
				t.Errorf("%s: %d links, %d coders in the group", path, links, nested)
			}
		}
	}
}
