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

func TestTheSearchHitsLinkTheMessageTheyFound(t *testing.T) {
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
	r.GET("/assistants/search", s.handleAssistantSearch)
	get := func(query string) (int, string) {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assistants/search?q="+query, nil))
		return rec.Code, rec.Body.String()
	}

	code, body := get("NEEDLE")
	if code != http.StatusOK {
		t.Fatalf("search: %d: %s", code, body)
	}
	recent := strings.Index(body, `href="/assistants/`+id+`?from=new#message-new"`)
	older := strings.Index(body, `href="/assistants/`+id+`?from=old#message-old"`)
	if recent < 0 || older < 0 || recent > older {
		t.Fatalf("want the newer hit first and each opening from its message:\n%s", body)
	}
	if !strings.Contains(body, "the &lt;b&gt;<mark>needle</mark>&lt;/b&gt; is old") || !strings.Contains(body, "Haystack") || !strings.Contains(body, "You") {
		t.Fatalf("a hit names the assistant and who spoke and marks the escaped word:\n%s", body)
	}

	if code, body := get("old+NEEDLE"); code != http.StatusOK || !strings.Contains(body, "the &lt;b&gt;<mark>needle</mark>&lt;/b&gt; is <mark>old</mark>") || strings.Contains(body, "?from=new") {
		t.Fatalf("every word has to occur, each is marked and escaped:\n%s", body)
	}
	if code, body := get("haysta"); code != http.StatusOK || strings.Contains(body, "data-assistant-hit") {
		t.Fatalf("the search answers messages only, never a name:\n%s", body)
	}
	if code, body := get("straw"); code != http.StatusOK || !strings.Contains(body, "No message matches.") || strings.Contains(body, "data-assistant-hit") {
		t.Fatalf("a word nobody wrote answers no hit: %d\n%s", code, body)
	}
	for _, query := range []string{"%3Cscript%3E", "%25", "%23", "%22%27", "e", "%20%20"} {
		if code, body := get(query); code != http.StatusOK || strings.Contains(body, "<script>") {
			t.Fatalf("%s answers %d:\n%s", query, code, body)
		}
	}
	if code, body := get("hay"); code != http.StatusOK || strings.Count(body, "data-assistant-hit") != assistant.MaxSearchHits || !strings.Contains(body, "5 older messages not shown") {
		t.Fatalf("past the bound the older messages are counted: %d\n%s", code, body)
	}
	if code, body := get("%20%20"); code != http.StatusOK || strings.TrimSpace(body) != "" {
		t.Fatalf("blanks answer nothing: %d\n%s", code, body)
	}
	if code, body := get(strings.Repeat("x", assistant.MaxSearchRunes+1)); code != http.StatusBadRequest || !strings.Contains(body, "at most") {
		t.Fatalf("a search past the bound is refused with a sentence: %d %s", code, body)
	}
	if !neverForGuest("/assistants/search") || guestMayRead(http.MethodGet, "/assistants/search") {
		t.Fatal("no link may reach the search across the owner's assistants")
	}
}
