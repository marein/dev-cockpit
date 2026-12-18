package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// The search sheet's rows: a hit links its thread from that message on with
// the message as its fragment, so the page lands on it at once, a hit on the
// assistant's name links the thread alone. What a message says is escaped, a
// word nobody types is refused with a sentence, and the route answers the
// owner alone: no link reaches it.
func TestTheSearchRowsLinkTheMessageTheyFound(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stateDir := t.TempDir()
	store := assistant.NewStore(stateDir)
	id := "11111111-1111-4111-8111-111111111111"
	at := time.Date(2026, 3, 4, 9, 0, 0, 0, time.UTC)
	messages := []assistant.Message{{ID: "old", Role: assistant.RoleUser, Content: "the <b>needle</b> is old", CreatedAt: at, State: assistant.StateComplete}}
	for i := range assistant.MaxSearchHits + 5 {
		messages = append(messages, assistant.Message{ID: fmt.Sprintf("m%d", i), Role: assistant.RoleAssistant, Content: "hay", CreatedAt: at.Add(time.Duration(i+1) * time.Minute), State: assistant.StateComplete})
	}
	messages = append(messages, assistant.Message{ID: "new", Role: assistant.RoleAssistant, Content: "a Needle again", CreatedAt: at.Add(time.Hour), State: assistant.StateComplete})
	store.Save(assistant.Instance{Summary: assistant.Summary{ID: id, Title: "Haystack", CoderID: "claude"}, Messages: messages})
	conversations, _, err := assistant.New(stateDir, oneCoder{}, assistant.Cockpit{StateDir: stateDir})
	if err != nil {
		t.Fatalf("assistant: %v", err)
	}
	s := &Server{assistants: conversations}
	r := gin.New()
	r.SetHTMLTemplate(render.HTMLTemplate(func(p string) string { return p }, "test", "test", nil, nil))
	r.GET(assistantSearchPath, s.handleAssistantSearch)
	get := func(query string) (int, string) {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, assistantSearchPath+"?q="+query, nil))
		return rec.Code, rec.Body.String()
	}

	code, body := get("NEEDLE")
	if code != http.StatusOK {
		t.Fatalf("search: %d: %s", code, body)
	}
	recent := strings.Index(body, `href="/assistants/`+id+`?from=new#message-new"`)
	older := strings.Index(body, `href="/assistants/`+id+`?from=old#message-old"`)
	if recent < 0 || older < 0 || recent > older {
		t.Fatalf("want the recent hit first and both from their message on:\n%s", body)
	}
	if !strings.Contains(body, "the &lt;b&gt;<mark>needle</mark>&lt;/b&gt; is old") || !strings.Contains(body, "Haystack") || !strings.Contains(body, "You") {
		t.Fatalf("a row names the assistant and who spoke and marks the escaped match:\n%s", body)
	}

	if code, body := get("haysta"); code != http.StatusOK || !strings.Contains(body, `href="/assistants/`+id+`"`) || !strings.Contains(body, "<mark>Haysta</mark>ck") || !strings.Contains(body, "Name") {
		t.Fatalf("a name's hit opens the thread plainly, no from and no fragment:\n%s", body)
	}
	if code, body := get("straw"); code != http.StatusOK || !strings.Contains(body, "No message carries this.") || strings.Contains(body, "data-assistant-hit") {
		t.Fatalf("a word nobody wrote answers no row: %d\n%s", code, body)
	}
	for _, query := range []string{"%3Cscript%3E", "%25", "%23", "%22%27", "e", "%20%20"} {
		if code, body := get(query); code != http.StatusOK || strings.Contains(body, "<script>") {
			t.Fatalf("%s answers %d:\n%s", query, code, body)
		}
	}
	if code, body := get("hay"); code != http.StatusOK || strings.Count(body, "data-assistant-hit") != assistant.MaxSearchHits || !strings.Contains(body, "6 older hits not shown") {
		t.Fatalf("past the bound the rest is counted: %d\n%s", code, body)
	}
	if code, body := get(strings.Repeat("x", assistant.MaxSearchRunes+1)); code != http.StatusBadRequest || !strings.Contains(body, "at most") {
		t.Fatalf("a word past the bound is refused with a sentence: %d %s", code, body)
	}
	if !neverForGuest(assistantSearchPath) || guestMayRead(http.MethodGet, assistantSearchPath) {
		t.Fatal("no link may reach the search across the owner's assistants")
	}
}
