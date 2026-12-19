package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/slack"
)

// The menu's Slack items stand on the owner's rows alone: nothing without
// Slack, the reason while the bot cannot tie, nothing for a guest. A tie
// then answers that reason, one of an assistant that is not there the plain
// 404, and the local socket ties and unties nothing.
func TestTheAssistantMenuOffersSlackToTheOwnerAlone(t *testing.T) {
	sa := newSharedAssistant(t)
	sa.s.SetSlack(slack.New(sa.s.cfg.StateDir, "http://127.0.0.1:1/api", sa.s.SlackAssistants()))
	lists := func() string {
		return sa.get("/ctx/assistants?path=/assistants") + sa.get("/assistants/editor")
	}
	if body := lists(); strings.Contains(body, "data-assistant-slack") {
		t.Fatal("a cockpit without Slack offers it")
	}

	if err := sa.s.slack.SetTokens("xoxb-secret-1", "xapp-secret-1"); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sa.s.slack.RemoveTokens() }()
	body := lists()
	if strings.Count(body, `data-assistant-slack-tie="Slack is not connected"`) != 4 || strings.Contains(body, "secret") {
		t.Fatalf("the rows do not say why Slack cannot tie: %s", body)
	}
	base := sa.link(t, []string{"shop"}, sa.id)
	if rec := sa.guest(base + "/ctx/assistants?path=/assistants/" + sa.id); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "data-assistant-slack") {
		t.Fatalf("a guest's column answered %d with Slack in it", rec.Code)
	}

	send, token := ownerSession(t, sa.s)
	post := func(path, form string, local bool) *httptest.ResponseRecorder {
		values, _ := url.ParseQuery(form)
		values.Set(csrfFieldName, token)
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		if local {
			req = req.WithContext(context.WithValue(req.Context(), localCallKey, true))
		}
		return send(req)
	}
	if rec := post("/assistants/"+sa.id, "form=slack-tie", false); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Slack is not connected.") {
		t.Fatalf("a tie while the bot cannot answered %d: %s", rec.Code, rec.Body.String())
	}
	if rec := post("/assistants/"+sa.id, "form=slack-untie", false); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "This assistant is not tied to a Slack thread.") {
		t.Fatalf("an untie of an untied assistant answered %d: %s", rec.Code, rec.Body.String())
	}
	if rec := post("/assistants/nope", "form=slack-tie&link=x", false); rec.Code != http.StatusNotFound {
		t.Fatalf("a tie of no assistant answered %d", rec.Code)
	}
	for _, form := range []string{"form=slack-tie", "form=slack-untie"} {
		if rec := post("/assistants/"+sa.id, form, true); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), slackTieLocalRefusal) {
			t.Fatalf("%s over the local socket answered %d", form, rec.Code)
		}
	}
}
