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
// after it, one before the window is no concern of the page. The button over
// the window names its first message, and a from that names an older message
// starts the thread there while the window stays where it was.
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
		window.Earlier.URL != base+"/messages?before=first" || window.Earlier.PageURL != base+"?from="+current.Messages[0].ID+"#message-first" {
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
// its id, with the button for the batch before it, and none before the first
// message. since brings everything from an older message on instead, and a
// since that is not before it, another thread's message or none, brings no
// message. A request that names no message of the thread is a plain 404, and
// without the owner's session nothing is answered.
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
		query  string
		ids    []string
		button string
	}{
		{"before=m110", span(60, 110), `data-assistant-earlier-url="` + base + `/messages?before=m060">` + "\n    " + `<i class="ti ti-chevron-up me-1"></i>Show 60 earlier messages`},
		{"before=m030", span(0, 30), ""},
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
		if tc.button == "" && strings.Contains(html, "data-assistant-earlier") || tc.button != "" && !strings.Contains(html, tc.button) {
			t.Fatalf("%s: want the button %q: %s", tc.query, tc.button, html)
		}
	}
	for _, query := range []string{"", "before=", "before=nope", "before=nope&since=m005"} {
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
