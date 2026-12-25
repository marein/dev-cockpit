package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const oldApprovalsPath = "/settings/assistant/approvals"

func TestTheApprovalsAreASettingsSectionOfTheirOwn(t *testing.T) {
	f := newBrowserExtensionFixture(t)
	f.s.settings.Set("assistant-approval-tag-delete", "off")
	allowTool(f.s.settings, slackTool)
	get := func(path string) *httptest.ResponseRecorder {
		return f.send(httptest.NewRequest(http.MethodGet, path, nil))
	}

	page := get(settingsApprovalsPath).Body.String()
	row := `<a href="/settings/approvals" class="list-group-item list-group-item-action`
	nav := between(t, page, "data-settings-nav", "</nav>")
	if !strings.Contains(nav, row+` active"`) || strings.Count(nav, ` active"`) != 1 || strings.Contains(page, "data-assistant-sections") {
		t.Error("the section does not mark its own row alone, or stands in the assistants' tabs")
	}
	if strings.Count(page, `role="switch"`) != len(approvalKinds) || !strings.Contains(page, `data-allowed-tool="`+slackTool+`"`) {
		t.Error("the page lacks a switch or the tool allowed for good")
	}
	for id, on := range map[string]bool{approvalTagDelete: false, approvalTagMerge: true} {
		if got := strings.Contains(between(t, page, `data-approval-kind="`+id+`"`, "</label>"), " checked>"); got != on {
			t.Errorf("the switch of %s reads %v, stored is %v", id, got, on)
		}
	}
	if sheet := get("/ctx/cockpit?path=" + settingsApprovalsPath).Body.String(); !strings.Contains(sheet, row+` active"`) {
		t.Error("the Cockpit sheet does not mark the section")
	}
	jobs := get(assistantJobsSettingsPath).Body.String()
	if !strings.Contains(jobs, row+`"`) || strings.Contains(between(t, jobs, "data-assistant-sections", "</nav>"), "Approvals") {
		t.Error("the assistants' tabs still name the approvals, or their page lacks the section's row")
	}
}

func TestTheOldApprovalsAddressLeadsToTheNewOne(t *testing.T) {
	f := newBrowserExtensionFixture(t)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		req := httptest.NewRequest(method, oldApprovalsPath+"?a=b", nil)
		req.Header.Set("X-CSRF-Token", f.token)
		if rec := f.send(req); rec.Code != http.StatusPermanentRedirect || rec.Header().Get("Location") != settingsApprovalsPath+"?a=b" {
			t.Errorf("%s answered %d to %q", method, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestOnlyTheOwnersBrowserMovesAnApproval(t *testing.T) {
	f := newBrowserExtensionFixture(t)
	allowTool(f.s.settings, slackTool)
	send := f.makeToken(t, "send")
	_, control, err := f.s.browserExtensionTokens.CreateControl("control", 1)
	if err != nil {
		t.Fatal(err)
	}
	off := url.Values{"approval-" + approvalTagDelete: {"0"}}
	post := func(path string, form url.Values) *http.Request {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return req
	}
	local := func(req *http.Request) *http.Request {
		return req.WithContext(context.WithValue(req.Context(), localCallKey, true))
	}
	anonymous := func(req *http.Request) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		f.s.browserExtensionRouter().ServeHTTP(rec, req)
		return rec
	}
	for _, path := range []string{settingsApprovalsPath, oldApprovalsPath} {
		for _, form := range []url.Values{off, {"forget-tool": {slackTool}}} {
			if rec := f.send(post(path, form)); rec.Code != http.StatusForbidden {
				t.Errorf("%s without a CSRF token answered %d", path, rec.Code)
			}
			if rec := anonymous(post(path, form)); rec.Code != http.StatusForbidden {
				t.Errorf("%s without a session answered %d", path, rec.Code)
			}
			for _, token := range []string{send, control} {
				if rec := apiForm(f, path, token, form); rec.Code != http.StatusForbidden {
					t.Errorf("%s with an extension token answered %d", path, rec.Code)
				}
			}
		}
		if rec := api(f, http.MethodGet, path, send, nil, ""); rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/login") {
			t.Errorf("reading %s with an extension token answered %d", path, rec.Code)
		}
	}
	for _, form := range []url.Values{off, {"forget-tool": {slackTool}}} {
		if rec := f.send(local(post(settingsApprovalsPath, form))); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "in the browser. Ask the user.") {
			t.Errorf("the local socket answered %d: %s", rec.Code, rec.Body.String())
		}
	}
	if !ApprovalAsks(f.s.settings, approvalTagDelete) || len(AllowedTools(f.s.settings)) != 1 {
		t.Fatal("a refused call moved something")
	}
	if rec := f.owner(settingsApprovalsPath, off); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != settingsApprovalsPath || ApprovalAsks(f.s.settings, approvalTagDelete) {
		t.Fatalf("the owner's save answered %d", rec.Code)
	}
}
