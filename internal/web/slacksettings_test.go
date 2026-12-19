package web

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/slack"
)

// The Slack tab takes the two tokens and never shows one back: a token of the
// wrong shape is refused at its field with nothing of it on the page, a saved
// one reads as set. Its routes refuse the local socket, so no assistant reads
// the members of the workspace or changes the tokens and the owner.
func TestTheSlackTabKeepsTheTokensOffThePage(t *testing.T) {
	r, s := modelSettingsServer(t)
	s.bus = eventbus.New()
	s.SetSlack(slack.New(s.cfg.StateDir, "http://127.0.0.1:1/api", s.ChatAssistants(assistant.FromSlack)))
	r.GET(slackSettingsPath, s.handleSettingsAssistantSlack)
	r.POST(slackSettingsPath, s.handleSettingsAssistantSlackSave)
	r.GET(slackSettingsPath+"/status", s.handleSettingsAssistantSlackStatus)

	page := getPage(t, r, slackSettingsPath)
	for _, want := range []string{`data-slack-step="app" data-slack-state="todo"`, `data-slack-step="tokens" data-slack-state="todo"`, `data-slack-step="owner" data-slack-state="later"`, `href="` + html.EscapeString(slack.CreateLink()) + `"`, "socket_mode_enabled: true", "Copy manifest", `name="bot_token"`, `name="app_token"`} {
		if !strings.Contains(page, want) {
			t.Fatalf("the tab lacks %q", want)
		}
	}

	rec := postForm(t, r, slackSettingsPath, url.Values{"form": {"tokens"}, "bot_token": {"xoxp-a-user-token"}, "app_token": {"xapp-secret-1"}})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Paste the bot token, it starts with xoxb-.") || !strings.Contains(rec.Body.String(), "is-invalid") {
		t.Fatalf("a wrong token answered %d", rec.Code)
	}
	if body := rec.Body.String(); strings.Contains(body, "xoxp-a-user-token") || strings.Contains(body, "xapp-secret-1") {
		t.Fatal("a refused save shows a token")
	}

	rec = postForm(t, r, slackSettingsPath, url.Values{"form": {"tokens"}, "bot_token": {"xoxb-secret-1"}, "app_token": {"xapp-secret-1"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("a save answered %d: %s", rec.Code, rec.Body.String())
	}
	defer func() { _ = s.slack.RemoveTokens() }()
	page = getPage(t, r, slackSettingsPath)
	if strings.Contains(page, "xoxb-secret-1") || strings.Contains(page, "xapp-secret-1") || !strings.Contains(page, "A token is set. A new one replaces it.") {
		t.Fatal("the tab does not keep the saved tokens to itself")
	}
	if fragment := getPage(t, r, slackSettingsPath+"/status"); !strings.Contains(fragment, `data-slack-step="tokens"`) || !strings.Contains(fragment, "A token is set. A new one replaces it.") || strings.Contains(fragment, "xoxb-secret-1") {
		t.Fatalf("the status fragment: %s", fragment)
	}

	r.GET(slackSettingsPath+"/members", s.handleSettingsAssistantSlackMembers)
	for _, call := range []struct{ method, path string }{{http.MethodGet, slackSettingsPath}, {http.MethodPost, slackSettingsPath}, {http.MethodGet, slackSettingsPath + "/members?q=mar"}} {
		method := call.method
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, call.path, strings.NewReader("form=owner&user=U0OWNER"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.ServeHTTP(rec, req.WithContext(context.WithValue(req.Context(), localCallKey, true)))
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), slackLocalRefusal) {
			t.Fatalf("%s over the local socket answered %d", method, rec.Code)
		}
	}
	if s.slack.Status().Owner != "" {
		t.Fatal("the local socket picked an owner")
	}
	if rec := getPage(t, r, slackSettingsPath+"/members?q=mar"); !strings.Contains(rec, `"failure":"Slack is not connected."`) || !strings.Contains(rec, `"members":[]`) {
		t.Fatalf("a search while Slack is not connected answered %s", rec)
	}
}

// The Slack tab lists the owner's invited users and removes one, asked
// first, and refuses the removal of somebody who is not invited without
// echoing what was sent. The local socket invites nobody.
func TestTheSlackTabListsAndRemovesInvitedUsers(t *testing.T) {
	r, s := modelSettingsServer(t)
	s.bus = eventbus.New()
	s.SetSlack(slack.New(s.cfg.StateDir, "http://127.0.0.1:1/api", s.ChatAssistants(assistant.FromSlack)))
	r.GET(slackSettingsPath, s.handleSettingsAssistantSlack)
	r.POST(slackSettingsPath, s.handleSettingsAssistantSlackSave)
	if rec := postForm(t, r, slackSettingsPath, url.Values{"form": {"invite"}, "user": {"U0ANNA"}}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Save both tokens first.") {
		t.Fatalf("an invite without tokens answered %d", rec.Code)
	}
	dir := filepath.Join(s.cfg.StateDir, "slack")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	owner := `{"user":"U0OWNER","team":"T0TEAM","invited":[{"user":"U0ANNA","team":"T0TEAM"},{"user":"U0BEN","team":"T0TEAM"}]}`
	if err := os.WriteFile(filepath.Join(dir, "owner.json"), []byte(owner), 0o600); err != nil {
		t.Fatal(err)
	}
	if rec := postForm(t, r, slackSettingsPath, url.Values{"form": {"tokens"}, "bot_token": {"xoxb-secret-1"}, "app_token": {"xapp-secret-1"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("a save answered %d", rec.Code)
	}
	defer func() { _ = s.slack.RemoveTokens() }()

	page := getPage(t, r, slackSettingsPath)
	for _, want := range []string{`data-slack-person-name>U0OWNER<`, `data-slack-member="U0ANNA"`, `data-slack-person-name>U0ANNA<`, `data-confirm="Remove U0BEN?"`, `name="user" value="U0BEN"`, "The invited people lose their rights too.", `data-slack-pick-form="invite"`, `data-slack-owner-now="U0OWNER"`} {
		if !strings.Contains(page, want) {
			t.Fatalf("the tab lacks %q", want)
		}
	}
	rec := postForm(t, r, slackSettingsPath, url.Values{"form": {"uninvite"}, "user": {"U0NOBODY<b>"}})
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "That user is not invited.") || strings.Contains(rec.Body.String(), "U0NOBODY") {
		t.Fatalf("removing nobody answered %d", rec.Code)
	}
	if rec := postForm(t, r, slackSettingsPath, url.Values{"form": {"uninvite"}, "user": {"U0ANNA"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("a removal answered %d", rec.Code)
	}
	if got := s.slack.Invited(); len(got) != 1 || got[0].User != "U0BEN" {
		t.Fatalf("invited after the removal: %+v", got)
	}
	if page := getPage(t, r, slackSettingsPath); strings.Contains(page, "U0ANNA") {
		t.Fatal("the tab still lists Anna")
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, slackSettingsPath, strings.NewReader("form=invite&user=U0CLARA"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.ServeHTTP(rec, req.WithContext(context.WithValue(req.Context(), localCallKey, true)))
	if rec.Code != http.StatusForbidden || len(s.slack.Invited()) != 1 {
		t.Fatalf("an invite over the local socket answered %d", rec.Code)
	}
}
