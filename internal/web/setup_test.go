package web

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/browserextension"
	"github.com/marein/dev-cockpit/internal/forge"
	"github.com/marein/dev-cockpit/internal/notify"
	"github.com/marein/dev-cockpit/internal/push"
	"github.com/marein/dev-cockpit/internal/slack"
	"github.com/marein/dev-cockpit/internal/telegram"
	"github.com/marein/dev-cockpit/internal/web/render"
)

type setupSession struct {
	*sharingSession
	t *testing.T
}

func newSetupSession(t *testing.T) setupSession {
	t.Helper()
	ss := newForgeSession(t)
	s := ss.s
	pusher, err := push.NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.pusher = pusher
	s.browserExtensionTokens = browserextension.NewStore(t.TempDir())
	s.browserExtensionControl = browserextension.NewControl()
	s.setup = s.newSetup()
	s.SetSlack(slack.New(s.cfg.StateDir, "http://127.0.0.1:1/api", s.ChatAssistants(assistant.FromSlack)))
	return setupSession{ss, t}
}

// stands reads each item off the page as id=state, in its order.
func (ss setupSession) stands(page string) string {
	var out []string
	for _, part := range strings.Split(page, `data-setup-item="`)[1:] {
		id, rest, _ := strings.Cut(part, `"`)
		state, _, _ := strings.Cut(strings.SplitN(rest, `data-setup-state="`, 2)[1], `"`)
		out = append(out, id+"="+state)
	}
	return strings.Join(out, " ")
}

func (ss setupSession) want(when, want string, open int) {
	ss.t.Helper()
	for _, path := range []string{setupPath, setupPath + "/items"} {
		if got := ss.stands(ss.get(path)); got != want {
			ss.t.Fatalf("%s %s reads %q, want %q", when, path, got, want)
		}
	}
	page := ss.get("/docs")
	if dots, hidden := strings.Count(page, "data-setup-dot"), strings.Count(page, `d-none" data-setup-dot`); dots != 1 || (hidden == 0) != (open > 0) {
		ss.t.Fatalf("%s the rail has %d dots, %d hidden, with %d open", when, dots, hidden, open)
	}
	if nav := between(ss.t, ss.get(setupPath), `data-settings-nav`, "</nav>"); strings.Contains(nav, `d-none" data-setup-dot`) != (open == 0) || strings.Index(nav, `href="/setup"`) > strings.Index(nav, `href="/settings/`) {
		ss.t.Fatalf("%s the settings column reads %s", when, nav)
	}
}

func TestTheSetupPageListsWhatIsOpen(t *testing.T) {
	ss := newSetupSession(t)
	ss.want("fresh", "messengers=open push=open browser-extension=open forge=open", 4)
	page := ss.get(setupPath)
	for _, want := range []string{"Talk to your assistants from Slack<", "0 of 4 done", `href="/settings/messengers/slack?setup=messengers#settings-messengers"`, `href="/settings/notifications?setup=push#settings-webpush"`, `href="/settings/browser?setup=browser-extension#settings-browser-extension"`, `href="/settings/forges?setup=forge#settings-forge-hosts" aria-label="Set up Forge token"`} {
		if !strings.Contains(page, want) {
			t.Fatalf("the page lacks %q", want)
		}
	}
	if items := ss.get(setupPath + "/items"); strings.Contains(items, "<html") {
		t.Fatal("the pulled list is a page")
	}
	ss.s.slack = nil
	ss.want("without a bot in the distribution", "push=open browser-extension=open forge=open", 3)
	ss.s.SetTelegram(telegram.New(ss.s.cfg.StateDir, "http://127.0.0.1:1", ss.s.ChatAssistants(assistant.FromTelegram)))
	ss.want("with Telegram alone", "messengers=open push=open browser-extension=open forge=open", 4)
	if page := ss.get(setupPath); !strings.Contains(page, "Talk to your assistants from Telegram<") || !strings.Contains(page, `href="/settings/messengers/telegram?setup=messengers#settings-messengers"`) {
		t.Fatal("without Slack the messengers do not lead to Telegram")
	}
	for _, path := range []string{telegramSettingsPath, slackSettingsPath} {
		if got := ss.way(ss.get(path)); got != "messengers open" {
			t.Fatalf("without Slack the line on %s reads %q", path, got)
		}
	}
}

// Every item of the one list has words, a way to its settings and a picture.
func TestEverySetupItemIsWhole(t *testing.T) {
	ss := newSetupSession(t)
	data := ss.s.setupData(render.Page{})
	var ids []string
	for _, item := range data.Items {
		if slices.Contains(ids, item.ID) || item.Name == "" || item.Title == "" || item.Text == "" || item.URL == "" || item.Icon == "" {
			t.Fatalf("item %+v", item)
		}
		ids = append(ids, item.ID)
		picture := between(t, ss.get(setupPath), `data-setup-item="`+item.ID+`"`, `<h2`)
		_, picture, _ = strings.Cut(picture, "data-setup-picture>")
		if strings.Count(picture, "<") < 5 {
			t.Fatalf("%s has no picture: %q", item.ID, picture)
		}
	}
	if len(ids) != len(ss.s.setupEntries()) {
		t.Fatalf("the page lists %v", ids)
	}
}

func TestHiddenSetupItemsFoldAtTheirPlaceAndComeBack(t *testing.T) {
	ss := newSetupSession(t)
	for _, id := range []string{"push", "forge"} {
		if rec := ss.post(setupPath, url.Values{"form": {"hide"}, "id": {id}}); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != setupPath {
			t.Fatalf("hiding answered %d %s", rec.Code, rec.Header().Get("Location"))
		}
	}
	said := func(want ...string) {
		t.Helper()
		head := between(t, ss.get(setupPath), "data-setup-summary>", `<div class="card">`)
		for _, text := range want {
			if !strings.Contains(head, text) {
				t.Fatalf("the head lacks %q: %s", text, head)
			}
		}
	}
	ss.want("two hidden", "messengers=open push=hidden browser-extension=open forge=hidden", 2)
	said("Optional features", ">0 of 2 done<")
	page := ss.get(setupPath)
	for id, open := range map[string]bool{"messengers": true, "push": false} {
		item := between(t, page, `data-setup-item="`+id+`"`, "</details>")
		tag, _, _ := strings.Cut(item, ">")
		if strings.HasSuffix(tag, " open") != open || strings.Contains(item, `value="hide"`) != open || strings.Contains(item, `value="show"`) == open || !strings.Contains(item, ">Set up</a>") {
			t.Fatalf("%s reads %s", id, item)
		}
	}
	ss.s.setup = ss.s.newSetup()
	ss.want("after a restart", "messengers=open push=hidden browser-extension=open forge=hidden", 2)
	for _, id := range []string{"messengers", "browser-extension"} {
		ss.post(setupPath, url.Values{"form": {"hide"}, "id": {id}})
	}
	ss.want("all hidden", "messengers=hidden push=hidden browser-extension=hidden forge=hidden", 0)
	said("All items are hidden.", "invisible")
	ss.post(setupPath, url.Values{"form": {"show"}, "id": {"push"}})
	ss.want("one shown again", "messengers=hidden push=open browser-extension=hidden forge=hidden", 1)
	ss.post(settingsBrowserPath, url.Values{"form": {"new-token"}, "name": {"Chrome"}})
	ss.post(setupPath, url.Values{"form": {"hide"}, "id": {"push"}})
	ss.want("one done", "messengers=hidden push=hidden browser-extension=done forge=hidden", 0)
	said("All items are done or hidden.", ">1 of 1 done<")

	for _, form := range []url.Values{{"form": {"hide"}, "id": {"nobody"}}, {"form": {"show"}, "id": {"nobody"}}, {"form": {"show"}}, {"form": {"other"}}} {
		rec := ss.post(setupPath, form)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `role="alert"`) || !strings.Contains(rec.Body.String(), `data-setup-item="push"`) {
			t.Fatalf("%v answered %d", form, rec.Code)
		}
	}
}

func TestSetupItemsAreDoneForGoodOnceTheyWork(t *testing.T) {
	ss := newSetupSession(t)
	s := ss.s
	events, cancel := s.bus.Subscribe()
	defer cancel()
	told := func(open int) {
		t.Helper()
		for {
			select {
			case ev := <-events:
				if ev.Type != "setup" {
					continue
				}
				if got := ev.Data.(map[string]int)["open"]; got != open {
					t.Fatalf("the event says %d open, want %d", got, open)
				}
				return
			default:
				t.Fatalf("no event says %d open", open)
			}
		}
	}

	if rec := ss.post(settingsBrowserPath, url.Values{"form": {"new-token"}, "name": {"Chrome"}}); rec.Code != http.StatusOK {
		t.Fatalf("the token answered %d", rec.Code)
	}
	told(3)
	ss.want("with a token", "messengers=open push=open browser-extension=done forge=open", 3)
	ss.post(settingsBrowserPath, url.Values{"form": {"revoke-token"}, "id": {s.browserExtensionTokens.List()[0].ID}})
	if len(s.browserExtensionTokens.List()) != 0 {
		t.Fatal("the token was not revoked")
	}

	key := func(size int) string { return base64.RawURLEncoding.EncodeToString(make([]byte, size)) }
	send, token := ownerSession(t, s)
	req := httptest.NewRequest(http.MethodPost, "/push/subscribe", strings.NewReader(`{"endpoint":"https://push.example.com/1","p256dh":"`+key(65)+`","auth":"`+key(16)+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", token)
	if rec := send(req); rec.Code != http.StatusOK {
		t.Fatalf("the device answered %d %s", rec.Code, rec.Body)
	}
	told(2)
	s.pusher.WebPush.RemoveEndpoint("https://push.example.com/1")

	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Header.Get("Authorization") != "Bearer glpat-Xq3vR8sT2uW5yZ7aB9cD":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"401 Unauthorized"}`))
		case r.URL.Path == "/api/v4/version":
			_, _ = w.Write([]byte(`{"version":"17.5.1"}`))
		default:
			_, _ = w.Write([]byte(`{"username":"root"}`))
		}
	}))
	defer fake.Close()
	host, err := s.forge.Add(forge.Input{Kind: "gitlab", WebURL: fake.URL})
	if err != nil {
		t.Fatal(err)
	}
	ss.post(forgeTokenPath(host.ID), url.Values{"token": {"glpat-refused-0123456789"}})
	s.CheckSetup()
	ss.want("with a refused token", "messengers=open push=done browser-extension=done forge=open", 2)
	ss.post(forgeTokenPath(host.ID), url.Values{"token": {"glpat-Xq3vR8sT2uW5yZ7aB9cD"}})
	told(1)
	ss.post(forgeTokenPath(host.ID), url.Values{"token_remove": {"1"}})

	s.setup = s.newSetup()
	s.CheckSetup()
	ss.want("after a restart with everything gone", "messengers=open push=done browser-extension=done forge=done", 1)
	if page := ss.get(setupPath); !strings.Contains(page, "3 of 4 done") || strings.Count(page, ">Open settings<") != 3 {
		t.Fatal("the done items do not lead to their settings")
	}
}

func TestTheLocalSocketSeesNoSetup(t *testing.T) {
	ss := newSetupSession(t)
	send, token := ownerSession(t, ss.s)
	local := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return send(req.WithContext(context.WithValue(req.Context(), localCallKey, true)))
	}
	for _, rec := range []*httptest.ResponseRecorder{
		local(http.MethodGet, setupPath, ""), local(http.MethodGet, setupPath+"/items", ""),
		local(http.MethodGet, setupPath+"/ring", ""), local(http.MethodGet, setupPath+"/way/push", ""),
		local(http.MethodPost, setupPath, url.Values{"form": {"hide"}, "id": {"push"}, csrfFieldName: {token}}.Encode()),
		local(http.MethodPost, setupPath, url.Values{"form": {"read"}, "id": {"install"}, csrfFieldName: {token}}.Encode()),
	} {
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), setupLocalRefusal) {
			t.Fatalf("the local socket got %d %s", rec.Code, rec.Body)
		}
	}
	if page := local(http.MethodGet, "/settings/notifications?setup=push", "").Body.String(); ss.way(page) != "" || ss.ring(page) != "" {
		t.Fatal("a page over the local socket shows the ring or the line")
	}
	if page := local(http.MethodGet, "/docs", "").Body.String(); !strings.Contains(page, `d-none" data-setup-dot`) || !strings.Contains(page, `data-setup="0"`) {
		t.Fatal("a page over the local socket shows the setup")
	}
	req := httptest.NewRequest(http.MethodPost, setupPath, strings.NewReader("form=hide&id=push"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if rec := send(req); rec.Code != http.StatusForbidden {
		t.Fatalf("a post without the CSRF token answered %d", rec.Code)
	}
	ss.want("after the refusals", "messengers=open push=open browser-extension=open forge=open", 4)
}

// ring reads the status line's ring as "count: ids", empty while it is hidden.
func (ss setupSession) ring(page string) string {
	part := between(ss.t, page, `<dc-setup-ring class="dropup"`, "</dc-setup-ring>")
	if strings.HasPrefix(part, " hidden") {
		return ""
	}
	count := between(ss.t, part, `data-setup-ring-count>`, "<span")
	var ids []string
	for _, item := range strings.Split(part, `data-setup-ring-item="`)[1:] {
		id, _, _ := strings.Cut(item, `"`)
		ids = append(ids, id)
	}
	if !strings.Contains(part, `href="/setup" data-setup-ring-page`) {
		ss.t.Fatalf("the menu reads %s", part)
	}
	return count + ": " + strings.Join(ids, " ")
}

func TestTheRingCountsTheSetupAndListsWhatIsOpen(t *testing.T) {
	ss := newSetupSession(t)
	want := func(when, want string) {
		t.Helper()
		for _, path := range []string{"/docs", setupPath + "/ring"} {
			if got := ss.ring(ss.get(path)); got != want {
				t.Fatalf("%s the ring of %s reads %q, want %q", when, path, got, want)
			}
		}
	}
	want("fresh", "0 of 4: messengers push browser-extension forge")
	if sheet := ss.get("/ctx/cockpit"); !strings.Contains(sheet, `href="/setup"`) || !strings.Contains(sheet, "data-setup-dot") {
		t.Fatal("the Cockpit sheet has no Setup row with its dot")
	}
	ss.post(settingsBrowserPath, url.Values{"form": {"new-token"}, "name": {"Chrome"}})
	want("with a token", "1 of 4: messengers push forge")
	for _, id := range []string{"push", "forge"} {
		ss.post(setupPath, url.Values{"form": {"hide"}, "id": {id}})
	}
	want("two hidden", "1 of 2: messengers")
	ss.post(setupPath, url.Values{"form": {"hide"}, "id": {"messengers"}})
	want("nothing open", "")
}

// way reads the line as "item state next", empty where none shows.
func (ss setupSession) way(page string) string {
	_, part, found := strings.Cut(page, "<dc-setup-way ")
	if !found {
		return ""
	}
	part, _, _ = strings.Cut(part, "</dc-setup-way>")
	if tag, _, _ := strings.Cut(part, ">"); strings.HasSuffix(tag, " hidden") {
		return ""
	}
	line := between(ss.t, part, `item="`, `"`) + " " + between(ss.t, part, `data-setup-way="`, `"`)
	if _, next, ok := strings.Cut(part, `aria-label="Next: `); ok {
		next, _, _ = strings.Cut(next, `"`)
		line += " next " + next
	}
	return line
}

func TestTheLineOnTheSettingsFollowsTheItems(t *testing.T) {
	ss := newSetupSession(t)
	want := func(path, want string) {
		t.Helper()
		if got := ss.way(ss.get(path)); got != want {
			t.Fatalf("the line on %s reads %q, want %q", path, got, want)
		}
	}
	for _, item := range ss.s.setupData(render.Page{}).Items {
		page, spot, _ := strings.Cut(item.URL, "#")
		want(page, item.ID+" open")
		if !strings.Contains(ss.get(page), `id="`+spot+`"`) {
			t.Fatalf("%s has no place %q", page, spot)
		}
	}
	want("/settings/browser", "browser-extension open")
	want("/settings/forges/new", "forge open")
	want("/settings/messengers/slack/status", "")
	want("/settings/browser?setup=forge", "browser-extension open")
	for _, path := range []string{"/docs", setupPath, "/settings/approvals", "/settings/backup"} {
		want(path+"?setup=push", "")
	}

	ss.post(settingsBrowserPath, url.Values{"form": {"new-token"}, "name": {"Chrome"}})
	for _, path := range []string{"/settings/browser", setupPath + "/way/browser-extension"} {
		want(path, "browser-extension done next Forge token")
	}
	want(setupPath+"/way/nobody", "")
	ss.post(setupPath, url.Values{"form": {"hide"}, "id": {"forge"}})
	want("/settings/browser", "browser-extension done next Messengers")
	want("/settings/forges", "")
	want(setupPath+"/way/forge", "")
	for _, id := range []string{"messengers", "push"} {
		ss.post(setupPath, url.Values{"form": {"hide"}, "id": {id}})
	}
	for _, path := range []string{"/settings/browser", "/settings/notifications", setupPath + "/way/browser-extension"} {
		want(path, "")
	}
	if page := ss.get("/settings/browser"); !strings.Contains(page, `<dc-setup-way `) {
		t.Fatal("a page without a line has nothing to show it again")
	}
	ss.post(setupPath, url.Values{"form": {"show"}, "id": {"push"}})
	want("/settings/browser", "browser-extension done next Push notifications")
	want("/settings/notifications", "push open")
}

func TestTheLastSetupItemDoneRingsUntilSetupIsOpened(t *testing.T) {
	ss := newSetupSession(t)
	s := ss.s
	unread := func(when string, want bool) {
		t.Helper()
		if got := s.notifier.UnreadTargets()[notify.SetupTarget]; got != want {
			t.Fatalf("%s the notification is unread %v", when, got)
		}
	}
	rung := 0
	s.MeetSetup(func(names []string, key string) {
		if len(names) > 0 || key != "" {
			t.Fatalf("rang %v %q", names, key)
		}
		rung++
		s.notifier.AddResolvedOnce(notify.SetupTarget, notify.TargetInfo{Title: "Setup is complete."}, key)
	})
	s.notifier.AddResolved(notify.SetupTarget, notify.TargetInfo{Title: "Setup has new items."})
	for _, id := range []string{"messengers", "push", "forge"} {
		ss.post(setupPath, url.Values{"form": {"hide"}, "id": {id}})
	}
	ss.post(settingsBrowserPath, url.Values{"form": {"new-token"}, "name": {"Chrome"}})
	unread("with the last item done", true)
	if list := s.notifier.List(0); rung != 1 || len(list) != 2 || list[0].Title != "Setup is complete." || !list[1].Read {
		t.Fatalf("rang %d times, the list is %+v", rung, list)
	}
	ss.post(setupPath, url.Values{"form": {"read"}, "id": {"install"}})
	for _, path := range []string{"/settings/browser", setupPath + "/way/browser-extension", setupPath + "/ring", setupPath + "/items"} {
		ss.get(path)
	}
	unread("after a read tip and the pulls of an open page", true)
	ss.get(setupPath)
	unread("with Setup opened", false)
}

func TestNewSetupItemsRingUntilSetupIsOpened(t *testing.T) {
	ss := newSetupSession(t)
	s := ss.s
	unread := func() bool { return s.notifier.UnreadTargets()[notify.SetupTarget] }
	meet := func(known, want string) {
		t.Helper()
		s.settings.Set("setup-known-items", known)
		s.setup = s.newSetup()
		rung := ""
		s.MeetSetup(func(names []string, key string) {
			rung = strings.Join(names, ", ") + " " + key
			s.notifier.AddResolvedOnce(notify.SetupTarget, notify.TargetInfo{Title: "Setup has new items."}, key)
		})
		if rung != want || !unread() {
			t.Fatalf("rang %q, want %q, unread %v", rung, want, unread())
		}
	}
	meet("messengers,push", "Browser extension, Forge token setup:browser-extension,forge")
	ss.get(setupPath)
	if unread() {
		t.Fatal("opening Setup left the notification unread")
	}

	for _, id := range []string{"push", "browser-extension", "forge"} {
		ss.post(setupPath, url.Values{"form": {"hide"}, "id": {id}})
	}
	meet("push,browser-extension,forge", "Messengers setup:messengers")
	ss.post(setupPath, url.Values{"form": {"hide"}, "id": {"messengers"}})
	if unread() {
		t.Fatal("the notification is unread with nothing open")
	}
}
