package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/slack"
	"github.com/marein/dev-cockpit/internal/telegram"
)

// The menu's items of a chat bot stand on the owner's rows alone: nothing
// without the bot, the reason while it cannot tie, nothing for a guest. A
// tie then answers that reason, one of an assistant that is not there the
// plain 404, one without the CSRF token 403, and the local socket ties and
// unties nothing.
func TestTheAssistantMenuOffersTheBotsToTheOwnerAlone(t *testing.T) {
	for _, bot := range []struct {
		name, key, thread string
		wire              func(*Server) (remove func())
	}{
		{"Slack", "slack", "thread", func(s *Server) func() {
			s.SetSlack(slack.New(s.cfg.StateDir, "http://127.0.0.1:1/api", s.ChatAssistants(assistant.FromSlack)))
			if err := s.slack.SetTokens("xoxb-secret-1", "xapp-secret-1"); err != nil {
				t.Fatal(err)
			}
			return func() { _ = s.slack.RemoveTokens() }
		}},
		{"Telegram", "telegram", "topic", func(s *Server) func() {
			s.SetTelegram(telegram.New(s.cfg.StateDir, "http://127.0.0.1:1", s.ChatAssistants(assistant.FromTelegram)))
			if err := s.telegram.SetToken("123456789:AAHsecretTokenOfTheTieTest_abcdefgh"); err != nil {
				t.Fatal(err)
			}
			return func() { _ = s.telegram.RemoveToken() }
		}},
	} {
		t.Run(bot.name, func(t *testing.T) {
			sa := newSharedAssistant(t)
			lists := func() string {
				return sa.get("/ctx/assistants?path=/assistants") + sa.get("/assistants/editor")
			}
			if body := lists(); strings.Contains(body, "data-assistant-"+bot.key) {
				t.Fatalf("a cockpit without %s offers it", bot.name)
			}
			defer bot.wire(sa.s)()
			body := lists()
			if strings.Count(body, `data-assistant-`+bot.key+`-tie="`+bot.name+` is not connected"`) != 4 || strings.Contains(body, "secret") {
				t.Fatalf("the rows do not say why %s cannot tie: %s", bot.name, body)
			}
			base := sa.link(t, []string{"shop"}, sa.id)
			if rec := sa.guest(base + "/ctx/assistants?path=/assistants/" + sa.id); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "data-assistant-"+bot.key) {
				t.Fatalf("a guest's column answered %d with %s in it", rec.Code, bot.name)
			}

			send, token := ownerSession(t, sa.s)
			post := func(path, form string, local bool, csrf string) *httptest.ResponseRecorder {
				values, _ := url.ParseQuery(form)
				values.Set(csrfFieldName, csrf)
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				req.Header.Set("Accept", "application/json")
				if local {
					req = req.WithContext(context.WithValue(req.Context(), localCallKey, true))
				}
				return send(req)
			}
			tie, untie := "form="+bot.key+"-tie", "form="+bot.key+"-untie"
			if rec := post("/assistants/"+sa.id, tie, false, token); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), bot.name+" is not connected.") {
				t.Fatalf("a tie while the bot cannot answered %d: %s", rec.Code, rec.Body.String())
			}
			if rec := post("/assistants/"+sa.id, untie, false, token); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "This assistant is not tied to a "+bot.name+" "+bot.thread+".") {
				t.Fatalf("an untie of an untied assistant answered %d: %s", rec.Code, rec.Body.String())
			}
			if rec := post("/assistants/nope", tie+"&link=x", false, token); rec.Code != http.StatusNotFound {
				t.Fatalf("a tie of no assistant answered %d", rec.Code)
			}
			for _, form := range []string{tie, untie} {
				if rec := post("/assistants/"+sa.id, form, false, "forged"); rec.Code != http.StatusForbidden {
					t.Fatalf("%s without the CSRF token answered %d", form, rec.Code)
				}
				if rec := post("/assistants/"+sa.id, form, true, token); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), tieLocalRefusal(bot.name)) {
					t.Fatalf("%s over the local socket answered %d", form, rec.Code)
				}
			}
		})
	}
}
