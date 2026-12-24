package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/share"
	"github.com/marein/dev-cockpit/internal/web/render"
)

func (w *writeGuests) owner(method, route string, form url.Values) *httptest.ResponseRecorder {
	r := gin.New()
	r.SetHTMLTemplate(render.HTMLTemplate(w.s.assets.assetPath, "test", "test", w.s.plugins, nil))
	r.POST("/assistants/:id", w.s.handleAssistantAction)
	r.GET("/assistants/:id/draft", w.s.handleAssistantDraft)
	r.GET("/assistants/:id/files/view", w.s.handleAssistantFileView)
	req := httptest.NewRequest(method, "/assistants/"+w.id+route, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func quoteOfFile(form, message, file string) url.Values {
	raw, _ := json.Marshal([]map[string]any{{"file": file, "before": "<b>words", "author": "Spoof", "headline": "Spoof", "url": "/spoof", "role": "cockpit", "text": "the passage"}})
	return url.Values{"form": {form}, "message": {message}, "quotes": {string(raw)}}
}

// A quote names only a file the Files tab opens for the sender. A missing file, a
// folder, a file the cockpit writes and a link out of the workspace get the same
// refusal.
func TestAQuoteNamesOnlyAFileTheTabOpens(t *testing.T) {
	w := newWriteGuests(t)
	w.put(t, "assistant-files/sub/plan.md", "# Plan")
	w.put(t, "CLAUDE.md", "memory")
	outside := filepath.Join(t.TempDir(), "host.md")
	if err := os.WriteFile(outside, []byte("host"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := w.s.workspace.Dir(w.id)
	for name, target := range map[string]string{"out.md": outside, "memory.md": filepath.Join(dir, "CLAUDE.md")} {
		if err := os.Symlink(target, filepath.Join(dir, "assistant-files", name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"assistant-files/nope.md", "assistant-files/sub", "assistant-files/out.md", "assistant-files/memory.md", "CLAUDE.md", "claude.md", "../transcript.json", "/etc/hosts", outside, "a/../CLAUDE.md", ".", " "} {
		refused(t, "a guest's quote of "+name, w.guestSend(w.request(w.token, w.id, quoteOfFile("message", "hi", name))), http.StatusBadRequest, errQuotedFile.Error())
		refused(t, "the owner's quote of "+name, w.owner(http.MethodPost, "", quoteOfFile("message", "hi", name)), http.StatusBadRequest, errQuotedFile.Error())
		if rec := w.owner(http.MethodPost, "", quoteOfFile("draft", "hi", name)); rec.Code != http.StatusOK {
			t.Fatalf("a draft with %s = %d", name, rec.Code)
		}
		if draft, _ := w.s.assistants.Draft(w.id); len(draft.Quotes) != 0 || draft.Text != "hi" {
			t.Fatalf("a draft keeps %+v", draft)
		}
	}
	if rec := w.guestSend(w.request(w.token, w.id, quoteOfFile("message", "hi", "./assistant-files//sub/plan.md"))); rec.Code != http.StatusOK {
		t.Fatalf("a quote of a file = %d %s", rec.Code, rec.Body.String())
	}
	messages := w.messages(t, w.id)
	sent := messages[len(messages)-2]
	if len(sent.Quotes) != 1 || sent.Quotes[0] != (assistant.MessageQuote{File: "assistant-files/sub/plan.md", Before: "<b>words", Text: "the passage"}) {
		t.Fatalf("the thread holds %+v", sent.Quotes)
	}
	guest := sharePathPrefix + w.token + "/assistants/" + w.id
	for _, tc := range []struct{ who, page, url string }{
		{"guest", w.guest(guest).Body.String(), guest + "/files/raw/assistant-files/sub/plan.md"},
		{"owner", w.get("/assistants/" + w.id), "/assistants/" + w.id + "/editor?file=assistant-files%2Fsub%2Fplan.md"},
	} {
		card := between(t, tc.page, `data-quote-file="assistant-files/sub/plan.md" data-quote-before="&lt;b&gt;words" data-quote-tone="file"`, "the passage")
		link := `href="` + tc.url + `" data-quote-jump="" data-chat-file-gone="assistant-files/sub/plan.md" title="Open assistant-files/sub/plan.md in Files"`
		if !strings.Contains(card, `>plan.md</span>`) || !strings.Contains(card, `>sub</span>`) || !strings.Contains(card, "ti-file-text") || !strings.Contains(card, link) || strings.Contains(strings.ToLower(tc.page), "spoof") {
			t.Fatalf("the %s's card reads %s", tc.who, card)
		}
	}
}

// A quote of a deleted file is sent if the tab showed the file to the sender, a
// message quotes it or the owner's draft does. That the owner saw the file does not
// count for a guest.
func TestAQuoteOutlivesItsFile(t *testing.T) {
	w := newWriteGuests(t)
	path := filepath.Join(w.s.workspace.Dir(w.id), "assistant-files/plan.md")
	w.put(t, "assistant-files/plan.md", "# Plan")
	view := "/files/view?path=assistant-files%2Fplan.md"
	if rec := w.owner(http.MethodGet, view, nil); rec.Code != http.StatusOK {
		t.Fatalf("the owner's view = %d", rec.Code)
	}
	if rec := w.owner(http.MethodPost, "", quoteOfFile("draft", "", "assistant-files/plan.md")); rec.Code != http.StatusOK {
		t.Fatalf("the draft = %d", rec.Code)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	refused(t, "a guest's quote of a file only the owner saw", w.guestSend(w.request(w.token, w.id, quoteOfFile("message", "hi", "assistant-files/plan.md"))), http.StatusBadRequest, errQuotedFile.Error())
	w.s.shownFiles.forget(w.id)
	var draft struct{ Quotes []render.ChatQuoteView }
	if rec := w.owner(http.MethodGet, "/draft", nil); json.Unmarshal(rec.Body.Bytes(), &draft) != nil || len(draft.Quotes) != 1 || draft.Quotes[0].File != "assistant-files/plan.md" || draft.Quotes[0].Author != "plan.md" || draft.Quotes[0].Before != "<b>words" || draft.Quotes[0].URL != "/assistants/"+w.id+"/editor?file=assistant-files%2Fplan.md" {
		t.Fatalf("the draft answers %+v", draft)
	}
	if rec := w.owner(http.MethodPost, "", quoteOfFile("message", "hi", "assistant-files/plan.md")); rec.Code != http.StatusOK {
		t.Fatalf("the owner's quote of a gone file = %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.guestSend(w.request(w.token, w.id, quoteOfFile("message", "hi", "assistant-files/plan.md"))); rec.Code != http.StatusOK {
		t.Fatalf("a guest's quote of a file a message quotes = %d %s", rec.Code, rec.Body.String())
	}
	path = filepath.Join(w.s.workspace.Dir(w.id), "assistant-files/other.md")
	w.put(t, "assistant-files/other.md", "# Other")
	if rec := w.guest(sharePathPrefix + w.token + "/assistants/" + w.id + "/files/view?path=assistant-files%2Fother.md"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "data-file-quote=") {
		t.Fatalf("the guest's view = %d", rec.Code)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if rec := w.guestSend(w.request(w.token, w.id, quoteOfFile("message", "hi", "assistant-files/other.md"))); rec.Code != http.StatusOK {
		t.Fatalf("a guest's quote of a gone file = %d %s", rec.Code, rec.Body.String())
	}
}

// The view of a rendered Markdown file carries the card of a quote, with name and
// folder, only for a reader who may write.
func TestTheTabOffersAQuoteOnlyToWhoMayWrite(t *testing.T) {
	w := newWriteGuests(t)
	w.put(t, "assistant-files/sub/plan.md", "# Plan")
	w.put(t, "assistant-files/code.go", "package main")
	view := "/assistants/" + w.id + "/files/view?path="
	page := w.guest(sharePathPrefix + w.token + view + "assistant-files/sub/plan.md").Body.String()
	if !strings.Contains(page, `data-file-quote="{&#34;messageId&#34;:&#34;&#34;,&#34;file&#34;:&#34;assistant-files/sub/plan.md&#34;`) || !strings.Contains(page, `&#34;author&#34;:&#34;plan.md&#34;,&#34;headline&#34;:&#34;sub&#34;,&#34;tone&#34;:&#34;file&#34;`) {
		t.Fatalf("the view of a guest who writes reads %s", page)
	}
	if page := w.guest(sharePathPrefix + w.token + view + "assistant-files/code.go").Body.String(); strings.Contains(page, "data-file-quote") {
		t.Fatal("a code file offers a quote")
	}
	_, reader := w.linkOf(t, "Rita", []share.Resource{{Kind: share.KindAssistant, Target: w.id}})
	if page := w.guest(sharePathPrefix + reader + view + "assistant-files/sub/plan.md").Body.String(); !strings.Contains(page, "data-file-html") || strings.Contains(page, "data-file-quote") {
		t.Fatalf("the view of a guest who reads reads %s", page)
	}
	for _, control := range []string{"data-assistant-quote-pop", "data-file-quotes-take", "data-file-quotes-answer"} {
		if page := w.guest(sharePathPrefix + w.token + "/assistants/" + w.id).Body.String(); !strings.Contains(page, control) {
			t.Errorf("the page of a guest who writes lacks %s", control)
		}
		if page := w.guest(sharePathPrefix + reader + "/assistants/" + w.id).Body.String(); strings.Contains(page, control) {
			t.Errorf("the page of a guest who reads holds %s", control)
		}
	}
	for rel, want := range map[string]string{"assistant-files/plan.md": "", "assistant-files/a/b/plan.md": "a/b", "user-upload/plan.md": "user-upload", "user-upload/x/plan.md": "user-upload/x", "plan.md": "workspace", "docs/plan.md": "docs"} {
		if got := quotedFolder(rel); got != want {
			t.Errorf("the folder of %s reads %q, want %q", rel, got, want)
		}
	}
}

// A chat gets the quotes of a message in their order, each with its author or
// file, the start of a long passage and its reply, apart from the text.
func TestAChatReadsWhatAMessageQuotes(t *testing.T) {
	long := strings.Repeat("a", quoteLongRunes+1)
	m := assistant.Message{ID: "1", Role: assistant.RoleUser, Content: "Go on.", State: assistant.StateComplete, Quotes: []assistant.MessageQuote{
		{File: "assistant-files/plan.md", Text: "one\ntwo", Comment: "Why?"},
		{MessageID: "a", Role: assistant.RoleAssistant, Text: "1\n2\n3\n4\n5\n6"},
		{MessageID: "b", Role: assistant.RoleUser, Text: "a < b & *c* `d`", Comment: "Yes."},
		{MessageID: "c", Role: assistant.RoleUser, Author: "Anna", Text: long},
		{MessageID: "d", Role: assistant.RoleCockpit, Headline: "DONE: docs", Text: "x"},
		{MessageID: "e", Role: assistant.RoleCockpit, Text: "y"},
	}}
	got := chatMessage(m)
	want := []chatbot.Quote{
		{Of: "From assistant-files/plan.md", Text: "one\ntwo", Reply: "Why?"},
		{Of: "Assistant", Text: "1\n2\n3\n4 …"},
		{Of: "Owner", Text: "a < b & *c* `d`", Reply: "Yes."},
		{Of: "Anna", Text: long[:quoteLongRunes] + " …"},
		{Of: "DONE: docs", Text: "x"},
		{Of: "Cockpit", Text: "y"},
	}
	if got.Kind != chatbot.KindTyped || got.Text != "Go on." || !slices.Equal(got.Quotes, want) {
		t.Fatalf("the chat reads %q under %+v, want %+v", got.Text, got.Quotes, want)
	}
	if messagePrint(assistant.Message{Quotes: []assistant.MessageQuote{{File: "a.md", Text: "x"}}}) == messagePrint(assistant.Message{Quotes: []assistant.MessageQuote{{File: "b.md", Text: "x"}}}) {
		t.Fatal("the print of a message leaves out the file")
	}
}
