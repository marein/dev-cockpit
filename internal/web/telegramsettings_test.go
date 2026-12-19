package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/telegram"
)

// The Telegram tab takes the token and never shows it back: a token of the
// wrong shape is refused at its field with nothing of it on the page, a saved
// one reads as set. Its routes refuse the local socket, so no assistant
// changes the token or makes a binding link.
func TestTheTelegramTabKeepsTheTokenOffThePage(t *testing.T) {
	r, s := modelSettingsServer(t)
	s.bus = eventbus.New()
	s.SetTelegram(telegram.New(s.cfg.StateDir, "http://127.0.0.1:1", s.ChatAssistants(assistant.FromTelegram)))
	r.GET(telegramSettingsPath, s.handleSettingsAssistantTelegram)
	r.POST(telegramSettingsPath, s.handleSettingsAssistantTelegramSave)
	r.GET(telegramSettingsPath+"/status", s.handleSettingsAssistantTelegramStatus)

	page := getPage(t, r, telegramSettingsPath)
	for _, want := range []string{`data-telegram-step="bot" data-telegram-state="todo"`, `data-telegram-step="token" data-telegram-state="todo"`, `data-telegram-step="owner" data-telegram-state="later"`, `href="https://t.me/BotFather"`, "Threaded Mode", `name="token"`, `prefix="telegram"`} {
		if !strings.Contains(page, want) {
			t.Fatalf("the tab lacks %q", want)
		}
	}

	secret := "123456789:AAHsecretTokenOfTheWebTest_abcdefghij"
	rec := postForm(t, r, telegramSettingsPath, url.Values{"form": {"token"}, "token": {"xoxb-" + secret}})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Paste the token BotFather sent") || !strings.Contains(rec.Body.String(), "is-invalid") || strings.Contains(rec.Body.String(), secret) {
		t.Fatalf("a wrong token answered %d", rec.Code)
	}
	if rec := postForm(t, r, telegramSettingsPath, url.Values{"form": {"link"}}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Connect the bot first.") {
		t.Fatalf("a link without a bot answered %d", rec.Code)
	}
	rec = postForm(t, r, telegramSettingsPath, url.Values{"form": {"token"}, "token": {secret}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("a save answered %d: %s", rec.Code, rec.Body.String())
	}
	defer func() { _ = s.telegram.RemoveToken() }()
	page = getPage(t, r, telegramSettingsPath)
	if strings.Contains(page, secret) || strings.Contains(page, "AAHsecret") || !strings.Contains(page, "A token is set. A new one replaces it.") {
		t.Fatal("the tab does not keep the saved token to itself")
	}
	if fragment := getPage(t, r, telegramSettingsPath+"/status"); !strings.Contains(fragment, `data-telegram-step="token"`) || strings.Contains(fragment, "AAHsecret") {
		t.Fatalf("the status fragment: %s", fragment)
	}

	for _, method := range []string{http.MethodGet, http.MethodPost} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, telegramSettingsPath, strings.NewReader("form=remove"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.ServeHTTP(rec, req.WithContext(context.WithValue(req.Context(), localCallKey, true)))
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), telegramLocalRefusal) {
			t.Fatalf("%s over the local socket answered %d", method, rec.Code)
		}
	}
	if !s.telegram.Status().Set {
		t.Fatal("the local socket removed the token")
	}
	if rec := postForm(t, r, telegramSettingsPath, url.Values{"form": {"remove"}}); rec.Code != http.StatusSeeOther || s.telegram.Status().Set {
		t.Fatalf("a removal answered %d", rec.Code)
	}
}
