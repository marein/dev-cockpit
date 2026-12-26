package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/slack"
	"github.com/marein/dev-cockpit/internal/telegram"
)

func TestChatPlatformSettings(t *testing.T) {
	for _, tt := range []struct {
		name            string
		slack, telegram bool
	}{
		{"none off", true, true},
		{"slack off", false, true},
		{"telegram off", true, false},
		{"both off", false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			session := newSharingSession(t)
			s := session.s
			if tt.slack {
				s.SetSlack(slack.New(s.cfg.StateDir, "http://127.0.0.1:1/api", s.ChatAssistants(assistant.FromSlack)))
			}
			if tt.telegram {
				s.SetTelegram(telegram.New(s.cfg.StateDir, "http://127.0.0.1:1", s.ChatAssistants(assistant.FromTelegram)))
			}
			for _, bot := range []struct {
				key, label string
				on         bool
				tokens     url.Values
			}{
				{"slack", "Slack", tt.slack, url.Values{"form": {"tokens"}, "bot_token": {"xoxb-secret-1"}, "app_token": {"xapp-secret-1"}}},
				{"telegram", "Telegram", tt.telegram, url.Values{"form": {"token"}, "token": {"123456789:AAHsecretTokenOfTheTieTest_abcdefgh"}}},
			} {
				path := "/settings/messengers/" + bot.key
				page := session.get(path)
				tabs := between(t, page, "data-messenger-sections", "</nav>")
				if !strings.Contains(tabs, `<a class="nav-link active" href="`+path+`">`) || strings.Count(tabs, "<a ") != 2 || strings.Count(tabs, " active") != 1 {
					t.Errorf("the tabs of %s: %s", bot.label, tabs)
				}
				if column := between(t, page, "data-settings-nav", "</nav>"); !strings.Contains(column, `<a href="`+slackSettingsPath+`" class="list-group-item list-group-item-action active"`) || strings.Count(column, " active") != 1 {
					t.Errorf("Messengers is not the active entry on %s: %s", path, column)
				}
				for _, marker := range []string{"<dc-bot-steps", `id="settings-assistant-` + bot.key + `"`, "data-" + bot.key + "-status", "data-" + bot.key + "-coder-form"} {
					if strings.Contains(page, marker) != bot.on {
						t.Errorf("%s expected %q present %t", path, marker, bot.on)
					}
				}
				alert := bot.label + " is turned off in this distribution. Ask its maintainer to turn it on."
				if bot.on {
					if strings.Contains(page, "turned off in this distribution") {
						t.Errorf("%s shows an alert for an enabled bot", path)
					}
					continue
				}
				if strings.Count(page, alert) != 1 || !strings.Contains(page, `role="alert">`+alert) {
					t.Errorf("%s should show one alert for the disabled bot", path)
				}
				for _, form := range []url.Values{bot.tokens, {"form": {"coder"}, "coder": {"claude"}}} {
					rec := session.post(path, form)
					if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), alert) {
						t.Errorf("POST %s answered %d, want 403 with the alert", path, rec.Code)
					}
				}
				if _, err := os.Stat(filepath.Join(s.cfg.StateDir, bot.key)); !os.IsNotExist(err) {
					t.Errorf("%s should have no saved state, got %v", bot.label, err)
				}
			}
		})
	}
}

func TestDisabledBotsHaveNoStatusOrMembers(t *testing.T) {
	_, s := modelSettingsServer(t)
	send, _ := ownerSession(t, s)
	for _, path := range []string{slackSettingsPath + "/status", slackSettingsPath + "/members", telegramSettingsPath + "/status"} {
		if rec := send(httptest.NewRequest(http.MethodGet, path, nil)); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s answered %d, want 404", path, rec.Code)
		}
	}
}

func TestOldMessagesKeepTheirSourceWhenBothBotsAreOff(t *testing.T) {
	sa := newSharedAssistant(t)
	current, err := sa.s.assistants.Get(sa.id)
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"slack", "telegram"} {
		current.Messages = append(current.Messages, assistant.Message{
			ID: source, Role: assistant.RoleUser, State: assistant.StateComplete, CreatedAt: time.Now(), Content: "Hello",
			From: &assistant.From{Source: source, Place: "a direct message", Author: "Markus"},
		})
	}
	assistant.NewStore(sa.s.cfg.StateDir).Save(current)
	body := sa.get("/assistants/" + sa.id)
	for _, label := range []string{"Slack", "Telegram"} {
		_, after, found := strings.Cut(body, `data-from-label="`+label+`"`)
		head, _, _ := strings.Cut(after, "</dc-message-from>")
		if !found || !strings.Contains(head, "ti-brand-"+strings.ToLower(label)) {
			t.Errorf("missing %s message head or icon", label)
		}
	}
}

// A page loaded before the move posts its forms and pulls its steps at the old
// addresses, a bookmark opens one.
func TestTheBotsOldAddressesLeadToMessengers(t *testing.T) {
	ss := newSharingSession(t)
	send, _ := ownerSession(t, ss.s)
	for old, to := range map[string]string{
		"/settings/assistant/slack":               slackSettingsPath,
		"/settings/assistant/slack/status":        slackSettingsPath + "/status",
		"/settings/assistant/slack/members?q=mar": slackSettingsPath + "/members?q=mar",
		"/settings/assistant/telegram":            telegramSettingsPath,
		"/settings/assistant/telegram/status":     telegramSettingsPath + "/status",
	} {
		rec := send(httptest.NewRequest(http.MethodGet, old, nil))
		if rec.Code != http.StatusPermanentRedirect || rec.Header().Get("Location") != to {
			t.Errorf("%s answers %d to %q", old, rec.Code, rec.Header().Get("Location"))
		}
	}
	for old, to := range map[string]string{"/settings/assistant/slack": slackSettingsPath, "/settings/assistant/telegram": telegramSettingsPath} {
		rec := ss.post(old, url.Values{"form": {"check"}})
		if rec.Code != http.StatusPermanentRedirect || rec.Header().Get("Location") != to {
			t.Errorf("a post to %s answers %d to %q", old, rec.Code, rec.Header().Get("Location"))
		}
	}
}
