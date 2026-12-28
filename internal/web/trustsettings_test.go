package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/share"
	"github.com/marein/dev-cockpit/internal/trust"
)

func trustRemoval(guest, key string) url.Values {
	return url.Values{"form": {"remove"}, "guest": {guest}, "key": {key}}
}

func giveTrust(t *testing.T, s *Server, guest, key string) {
	t.Helper()
	if _, err := s.trust.Give(guest, key); err != nil {
		t.Fatal(err)
	}
}

func (ss *sharingSession) pull(path string) string {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set(pullHeader, "1")
	return ss.send(req).Body.String()
}

func wantWholePage(t *testing.T, what, page string) {
	t.Helper()
	if !strings.HasSuffix(strings.TrimSpace(page), "</html>") || !strings.Contains(page, `class="dc-tabbar`) || !strings.Contains(page, "</dc-status-links>") {
		t.Fatalf("%s is not rendered to its end: %q", what, page[max(0, len(page)-200):])
	}
}

func TestTheTrustPageListsEverybodysAnswersByName(t *testing.T) {
	sa := newSharedAssistant(t)
	empty := sa.get(settingsTrustPath)
	if !strings.Contains(empty, "data-trust-empty") || strings.Contains(empty, "data-trust-row") {
		t.Fatal("the page with nothing trusted does not say so")
	}
	wantWholePage(t, "the page with nothing trusted", empty)
	trigger := addGlobalTrigger(t, sa.s, "Nightly <b>")
	anna, _, err := sa.s.shares.Create("Anna & Bo", linkTo("shop"), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	ended, _, err := sa.s.shares.Create("Ended", linkTo("blog"), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	helper, nightly := assistantKind.workspaceKey(sa.id), triggerKind.workspaceKey(trigger.ID)
	for _, answer := range [][2]string{{"", "shop"}, {"", "vanished"}, {"", helper}, {"", assistantKind.workspaceKey("gone")}, {"", nightly}, {"", triggerKind.workspaceKey("gone")}, {anna.ID, "shop"}, {ended.ID, "blog"}} {
		giveTrust(t, sa.s, answer[0], answer[1])
	}
	if err := sa.s.shares.Revoke(ended.ID); err != nil {
		t.Fatal(err)
	}
	page := sa.get(settingsTrustPath)
	wantWholePage(t, "the page with entries", page)
	row := func(key string) string {
		return between(t, between(t, page, "data-trust-owner", "</section>"), `data-trust-row="`+key+`"`, "</form>")
	}
	for key, wants := range map[string][]string{
		"shop":                             {"ti-folder", `href="/projects/shop/editor">shop<`, "Project, trusted <dc-time"},
		"vanished":                         {"ti-folder", ">vanished<", "Project, no longer there"},
		helper:                             {"ti-sparkles", `href="/assistants/` + sa.id + `">Shop helper<`, "Assistant, trusted"},
		assistantKind.workspaceKey("gone"): {">Unknown assistant<", "no longer there"},
		nightly:                            {"ti-bolt", `href="/triggers/` + trigger.ID + `">Nightly &lt;b&gt;<`, "Global trigger, trusted"},
		triggerKind.workspaceKey("gone"):   {">Unknown global trigger<", "no longer there"},
	} {
		for _, want := range wants {
			if got := row(key); !strings.Contains(got, want) {
				t.Errorf("the row of %s lacks %q: %s", key, want, got)
			}
		}
	}
	guests := between(t, page, `data-trust-link="`+anna.ID+`"`, "</section>")
	if !strings.Contains(guests, "Anna &amp; Bo") || strings.Count(guests, "data-trust-row=") != 1 || !strings.Contains(guests, `name="guest" value="`+anna.ID+`"`) {
		t.Errorf("the link's answers read %s", guests)
	}
	if strings.Contains(page, "Ended") || strings.Count(page, "data-trust-row=") != 7 {
		t.Error("the page lists an ended link or misses a row")
	}
}

func TestRemovingATrustReachesThatOneAnswerAlone(t *testing.T) {
	sa := newSharedAssistant(t)
	anna, _, err := sa.s.shares.Create("Anna", linkTo("shop"), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	helper := assistantKind.workspaceKey(sa.id)
	for _, answer := range [][2]string{{"", "shop"}, {"", "blog"}, {"", helper}, {anna.ID, "shop"}} {
		giveTrust(t, sa.s, answer[0], answer[1])
	}
	events, cancel := sa.s.bus.Subscribe()
	defer cancel()
	for _, tc := range []struct{ guest, key, field, id string }{
		{"", "shop", "project", "shop"},
		{"", helper, "assistant", sa.id},
		{anna.ID, "shop", "project", "shop"},
	} {
		for _, again := range []bool{false, true} {
			if rec := sa.post(settingsTrustPath, trustRemoval(tc.guest, tc.key)); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != settingsTrustPath {
				t.Fatalf("the removal of %q %s (again %v) answered %d", tc.guest, tc.key, again, rec.Code)
			}
		}
		if sa.s.trust.Has(tc.guest, tc.key) {
			t.Fatalf("%q still trusts %s", tc.guest, tc.key)
		}
		if ev := <-events; ev.Type != "trust" || ev.Data.(map[string]any)[tc.field] != tc.id {
			t.Fatalf("the removal of %s says %+v", tc.key, ev)
		}
		if len(events) != 0 {
			t.Fatalf("a second removal of %s says something", tc.key)
		}
		if tc.guest == "" && !sa.s.trust.Has(anna.ID, "shop") {
			t.Fatal("the owner's removal took the guest's answer")
		}
	}
	if !sa.s.trust.Has("", "blog") {
		t.Fatal("another project lost its trust")
	}
}

func TestTheTrustPageIsTheOwnersAlone(t *testing.T) {
	sa := newSharedAssistant(t)
	trustOwner(t, sa.s, "shop")
	local := gin.New()
	local.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), localCallKey, true))
	})
	local.GET(settingsTrustPath, sa.s.handleSettingsTrust)
	local.POST(settingsTrustPath, sa.s.handleSettingsTrustSave)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		req := httptest.NewRequest(method, settingsTrustPath, strings.NewReader(trustRemoval("", "shop").Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set(pullHeader, "1")
		rec := httptest.NewRecorder()
		local.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "shop") {
			t.Errorf("a local %s answered %d %s", method, rec.Code, rec.Body.String())
		}
	}
	base := sa.link(t, []string{"shop"}, sa.id)
	sa.notFound(t, "the page below a link", base+settingsTrustPath)
	if !sa.s.trust.Has("", "shop") {
		t.Fatal("somebody else removed the trust")
	}
}

func TestARefusedTrustRemovalSaysSo(t *testing.T) {
	sa := newSharedAssistant(t)
	trustOwner(t, sa.s, "shop")
	if rec := sa.post(settingsTrustPath, url.Values{"form": {"give"}, "key": {"blog"}}); rec.Code != http.StatusBadRequest || sa.s.trust.Has("", "blog") {
		t.Fatalf("an unknown form answered %d", rec.Code)
	}
	path := filepath.Join(sa.s.cfg.StateDir, "broken")
	if err := os.MkdirAll(filepath.Join(path, "trust.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	sa.s.trust = trust.New(path)
	rec := sa.post(settingsTrustPath, trustRemoval("", "shop"))
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "data-trust-error>The trust could not be removed.") {
		t.Fatalf("a file that cannot be read answered %d", rec.Code)
	}
	wantWholePage(t, "the refused removal", rec.Body.String())
}

func TestThePullOfTheTrustListKeepsTheFlash(t *testing.T) {
	sa := newSharedAssistant(t)
	trustOwner(t, sa.s, "shop")
	trustOwner(t, sa.s, "blog")
	sa.post(settingsTrustPath, trustRemoval("", "shop"))
	rows := sa.pull(settingsTrustPath)
	if !strings.HasPrefix(strings.TrimSpace(rows), "<div data-trust-list>") || !strings.Contains(rows, `data-trust-row="blog"`) || !strings.Contains(rows, csrfFieldName+`" value="`) || strings.Contains(rows, csrfFieldName+`" value=""`) {
		t.Fatalf("the pull answered %.300s", rows)
	}
	if !strings.Contains(sa.get(settingsTrustPath), "Trust removed.") {
		t.Fatal("the pull took the flash")
	}
}

func TestTheSweepLeavesNoRowBehindOnThePage(t *testing.T) {
	sa := newSharedAssistant(t)
	anna, _, err := sa.s.shares.Create("Anna", []share.Resource{{Kind: share.KindProject, Target: "shop"}, {Kind: share.KindProject, Target: "blog"}}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	giveTrust(t, sa.s, "", "vanished")
	giveTrust(t, sa.s, anna.ID, "vanished")
	giveTrust(t, sa.s, anna.ID, "blog")
	if n := strings.Count(sa.get(settingsTrustPath), "data-trust-row="); n != 3 {
		t.Fatalf("before the sweep %d rows", n)
	}
	sa.s.sweepTrust()
	if n := strings.Count(sa.get(settingsTrustPath), "data-trust-row="); n != 1 {
		t.Fatalf("after the sweep %d rows", n)
	}
}
