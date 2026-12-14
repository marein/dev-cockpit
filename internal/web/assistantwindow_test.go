package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	ginsessions "github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// The page renders the last messages alone, each the way a longer thread
// renders it: a question at the start of the window shows the answer that came
// after it, one before the window is no concern of the page. The line over
// the window names its first message, the one under it its last, unseen, and
// a from that names an older message starts the thread there while the window
// stays where it was.
func TestTheWindowRendersItsMessagesAsALongerThreadDoes(t *testing.T) {
	sa := newSharedAssistant(t)
	s := sa.s
	current, err := s.assistants.Get(sa.id)
	if err != nil {
		t.Fatal(err)
	}
	ask := "Pick one.\n\n```ask\nWhich database?\n- PostgreSQL\n- SQLite\n```\n"
	at := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	add := func(m assistant.Message) {
		m.CreatedAt = at.Add(time.Duration(len(current.Messages)) * time.Minute)
		current.Messages = append(current.Messages, m)
	}
	for len(current.Messages) < 9 {
		add(assistant.Message{ID: fmt.Sprintf("old%d", len(current.Messages)), Role: assistant.RoleUser, State: assistant.StateComplete, Content: "earlier"})
	}
	add(assistant.Message{ID: "before", Role: assistant.RoleAssistant, State: assistant.StateComplete, Content: ask})
	from := len(current.Messages)
	add(assistant.Message{ID: "first", Role: assistant.RoleAssistant, State: assistant.StateComplete, Content: ask})
	add(assistant.Message{ID: "reply", Role: assistant.RoleUser, State: assistant.StateComplete, Content: "PostgreSQL",
		Answers: &assistant.Answers{Message: "first", Picks: []assistant.Pick{{Option: 0}}}})
	for len(current.Messages) < from+assistantWindowSize {
		add(assistant.Message{ID: fmt.Sprintf("m%d", len(current.Messages)), Role: assistant.RoleAssistant, State: assistant.StateComplete, Content: "**done** in `" + fmt.Sprint(len(current.Messages)) + "`"})
	}
	assistant.NewStore(s.cfg.StateDir).Save(current)

	base := "/assistants/" + sa.id
	window := s.assistantData(current, "")
	longer := s.assistantData(current, current.Messages[2].ID)
	if len(window.Messages) != assistantWindowSize || window.PullFrom != "first" || window.Earlier.Count != from ||
		window.Earlier.URL != base+"/messages?before=first" || window.Earlier.PageURL != base+"?from="+current.Messages[0].ID+"#message-before" ||
		window.Later != (render.AssistantLater{URL: base + "/messages?after=" + current.Messages[len(current.Messages)-1].ID}) {
		t.Fatalf("want the last %d messages from first, got %d messages, pull from %q, earlier %+v", assistantWindowSize, len(window.Messages), window.PullFrom, window.Earlier)
	}
	if len(longer.Messages) != len(current.Messages)-2 || longer.PullFrom != "first" || longer.Earlier.Count != 2 || longer.Earlier.URL != base+"/messages?before=old2" {
		t.Fatalf("want the thread from old2 with the window still at first, got %d messages, pull from %q, earlier %+v", len(longer.Messages), longer.PullFrom, longer.Earlier)
	}
	if !reflect.DeepEqual(window.Messages, longer.Messages[from-2:]) {
		t.Fatal("the window renders its messages unlike a longer thread")
	}
	if choices := window.Messages[0].Parts[1].Choices; choices == nil || !choices.Answered || !choices.Questions[0].Options[0].Picked {
		t.Fatalf("want the first question of the window answered with its pick, got %+v", choices)
	}
	for _, other := range []string{"no-such-message", current.Messages[len(current.Messages)-1].ID} {
		if got := s.assistantData(current, other); len(got.Messages) != assistantWindowSize || got.Earlier != window.Earlier {
			t.Fatalf("from %q: want the window, got %d messages, earlier %+v", other, len(got.Messages), got.Earlier)
		}
	}
}

var batchMessage = regexp.MustCompile(`data-message-id="([^"]+)"`)

// A batch is the 50 messages before the one the thread starts at, named by
// its id, with the line for the batch before it, unseen before the first
// message, the 50 after the one it ends with, with the line for the batch
// after it, unseen after the last, the 50 from a message on, or the last 50.
// since brings everything from an older message on instead, and a since that
// is not before it, another thread's message or none, brings no message, like
// a from the thread does not hold. A before or an after that names no message
// of the thread is a plain 404, and without the owner's session nothing is
// answered.
func TestEarlierMessagesComeInBatchesBeforeTheOneNamed(t *testing.T) {
	sa := newSharedAssistant(t)
	store := assistant.NewStore(sa.s.cfg.StateDir)
	inst, _ := store.Load(sa.id)
	inst.Messages = nil
	for i := range 130 {
		inst.Messages = append(inst.Messages, assistant.Message{ID: fmt.Sprintf("m%03d", i), Role: assistant.RoleUser, State: assistant.StateComplete, CreatedAt: time.Now(), Content: fmt.Sprintf("message %d", i)})
	}
	store.Save(inst)
	send, _ := ownerSession(t, sa.s)
	get := func(target string) *httptest.ResponseRecorder {
		return send(httptest.NewRequest(http.MethodGet, target, nil))
	}
	base := "/assistants/" + sa.id
	ids := func(html string) []string {
		var out []string
		for _, m := range batchMessage.FindAllStringSubmatch(html, -1) {
			out = append(out, m[1])
		}
		return out
	}
	span := func(from, to int) []string {
		var out []string
		for i := from; i < to; i++ {
			out = append(out, fmt.Sprintf("m%03d", i))
		}
		return out
	}
	for _, tc := range []struct {
		query string
		ids   []string
		line  string
	}{
		{"before=m110", span(60, 110), `data-assistant-earlier data-assistant-earlier-url="` + base + `/messages?before=m060" data-assistant-earlier-count="60">` + "\n  " + `<div class="text-secondary small invisible" data-assistant-earlier-hint><span class="spinner-border spinner-border-sm me-2" aria-hidden="true"></span>Loading earlier messages</div>` + "\n  " + `<noscript><a href="` + base + `?from=m010#message-m059" class="btn btn-sm"><i class="ti ti-chevron-up me-1"></i>Show 60 earlier messages</a></noscript>`},
		{"before=m030", span(0, 30), `data-assistant-earlier-url="` + base + `/messages?before=m000" data-assistant-earlier-count="0" hidden>`},
		{"after=m009", span(10, 60), `data-assistant-later data-assistant-later-url="` + base + `/messages?after=m059" data-assistant-later-count="70">` + "\n  " + `<div class="text-secondary small invisible" data-assistant-later-hint>`},
		{"after=m100", span(101, 130), `data-assistant-later-url="` + base + `/messages?after=m129" data-assistant-later-count="0" hidden>`},
		{"after=m129", nil, `data-assistant-later-url="` + base + `/messages?after=m129" data-assistant-later-count="0" hidden>`},
		{"from=m020", span(20, 70), `<noscript><a href="` + base + `?from=m070" class="btn btn-sm"><i class="ti ti-chevron-down me-1"></i>Show 60 later messages</a></noscript>`},
		{"from=nope", nil, `data-assistant-earlier-count="0" hidden>`},
		{"", span(80, 130), `data-assistant-earlier-url="` + base + `/messages?before=m080" data-assistant-earlier-count="80">`},
		{"before=m110&since=m005", span(5, 110), `Show 5 earlier messages`},
		{"before=m110&since=nope", nil, `Show 110 earlier messages`},
		{"before=m110&since=m110", nil, `Show 110 earlier messages`},
		{"before=m110&since=m120", nil, `Show 110 earlier messages`},
	} {
		rec := get(base + "/messages?" + tc.query)
		html := rec.Body.String()
		if rec.Code != http.StatusOK || !reflect.DeepEqual(ids(html), tc.ids) {
			t.Fatalf("%s: %d, messages %v", tc.query, rec.Code, ids(html))
		}
		if !strings.Contains(html, tc.line) {
			t.Fatalf("%s: want the line around the batch %q: %s", tc.query, tc.line, html)
		}
	}
	for _, query := range []string{"before=", "before=nope", "before=nope&since=m005", "after=", "after=nope"} {
		if rec := get(base + "/messages?" + query); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "data-message-id") {
			t.Fatalf("%q answered %d: %s", query, rec.Code, rec.Body.String())
		}
	}
	if rec := get("/assistants/nope/messages?before=m110"); rec.Code != http.StatusNotFound {
		t.Fatalf("an unknown assistant answered %d", rec.Code)
	}
	anon := gin.New()
	anon.SetHTMLTemplate(render.HTMLTemplate(sa.s.assets.assetPath, "test", "test", sa.s.plugins, nil))
	anon.Use(ginsessions.Sessions("session", cookie.NewStore([]byte("test-key"))))
	sa.s.registerRoutes(anon)
	r := httptest.NewRecorder()
	anon.ServeHTTP(r, httptest.NewRequest(http.MethodGet, base+"/messages?before=m110", nil))
	if r.Code == http.StatusOK || strings.Contains(r.Body.String(), "data-message-id") {
		t.Fatalf("without a session the batch answered %d", r.Code)
	}

	page := sa.get(base + "?from=m050")
	if got := ids(page); !reflect.DeepEqual(got, span(50, 130)) || !strings.Contains(page, `pull-from="m110"`) || !strings.Contains(page, "Show 50 earlier messages") {
		t.Fatalf("the page from m050 holds %v", got)
	}
}

// A page from a message further back than the bound holds the batch that
// starts there and names what comes after it, one from a message within the
// bound holds the thread from there to its end.
func TestAPageFromFarBackHoldsOneBatch(t *testing.T) {
	var messages []assistant.Message
	for i := range 400 {
		messages = append(messages, assistant.Message{ID: fmt.Sprintf("m%03d", i)})
	}
	for _, tc := range []struct {
		from       string
		start, end int
	}{
		{"", 380, 400},
		{"m390", 380, 400},
		{"m250", 250, 400},
		{"m249", 249, 299},
		{"m000", 0, 50},
		{"nope", 380, 400},
	} {
		if start, end, window := assistantWindow(messages, tc.from); start != tc.start || end != tc.end || window != "m380" {
			t.Fatalf("from %q: the page holds %d to %d with its window at %q, want %d to %d", tc.from, start, end, window, tc.start, tc.end)
		}
	}
	later := assistantLater(messages, "/a", 299)
	if later != (render.AssistantLater{Count: 101, URL: "/a/messages?after=m298", PageURL: "/a?from=m299"}) {
		t.Fatalf("the batch after a page that ends at m298 is %+v", later)
	}
	if earlier := assistantEarlier(messages, "/a", 249); earlier != (render.AssistantEarlier{Count: 249, URL: "/a/messages?before=m249", PageURL: "/a?from=m199#message-m248"}) {
		t.Fatalf("the batch before a page that starts at m249 is %+v", earlier)
	}
}

// The whole thread stood at ?all=1, and a push or an open tab may still carry
// that address. It forwards to the thread without it, the rest of the query
// kept, and the browser keeps the fragment that names the message.
func TestTheWholeThreadsAddressForwardsToTheThread(t *testing.T) {
	sa := newSharedAssistant(t)
	send, _ := ownerSession(t, sa.s)
	base := "/assistants/" + sa.id
	for target, want := range map[string]string{
		base + "?all=1":                  base,
		base + "?all=1&from=m1":          base + "?from=m1",
		base + "/tab?all=1":              base + "/tab",
		"/assistant/" + sa.id + "?all=1": base + "?all=1",
	} {
		rec := send(httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusPermanentRedirect || rec.Header().Get("Location") != want {
			t.Fatalf("%s: %d to %q, want %q", target, rec.Code, rec.Header().Get("Location"), want)
		}
	}
}
