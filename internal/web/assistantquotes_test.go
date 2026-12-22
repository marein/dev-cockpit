package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/approval"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/web/render"
)

func TestAssistantQuotesSendAndDraftHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sa := newSharedAssistant(t)
	s := sa.s
	events, cancel := s.bus.Subscribe()
	defer cancel()

	r := gin.New()
	r.SetHTMLTemplate(render.HTMLTemplate(s.assets.assetPath, "test", "test", s.plugins, nil))
	r.POST("/assistants/:id", s.handleAssistantAction)
	r.GET("/assistants/:id/draft", s.handleAssistantDraft)

	postJSON := func(id string, form url.Values) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/assistants/"+id, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		r.ServeHTTP(rec, req)
		return rec
	}

	drainDraftEvents := func() int {
		n := 0
		for {
			select {
			case ev := <-events:
				if ev.Type == "draft" {
					n++
				}
			default:
				return n
			}
		}
	}

	for _, formKind := range []string{"draft", "message"} {
		for _, bad := range []string{"{bad}", "null", "not json"} {
			rec := postJSON(sa.id, url.Values{"form": {formKind}, "message": {"hi"}, "quotes": {bad}})
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "The quotes could not be read.") {
				t.Fatalf("%s with %q = %d %s", formKind, bad, rec.Code, rec.Body.String())
			}
		}
	}

	draftPayload := `[{"messageId":"m2","role":"cockpit","author":"Fake","headline":"Fake","text":"Here: the proof"},{"messageId":"gone","text":"stale"}]`
	rec := postJSON(sa.id, url.Values{"form": {"draft"}, "message": {"working on it"}, "quotes": {draftPayload}})
	if rec.Code != http.StatusOK || drainDraftEvents() != 1 {
		t.Fatalf("draft save = %d %s", rec.Code, rec.Body.String())
	}
	rec = postJSON(sa.id, url.Values{"form": {"draft"}, "message": {"working on it"}, "quotes": {draftPayload}})
	if rec.Code != http.StatusOK || drainDraftEvents() != 0 {
		t.Fatalf("repeated draft save published unexpectedly: %d", rec.Code)
	}

	getDraft := httptest.NewRecorder()
	r.ServeHTTP(getDraft, httptest.NewRequest(http.MethodGet, "/assistants/"+sa.id+"/draft", nil))
	var draftResp struct {
		Text   string                 `json:"text"`
		Quotes []render.ChatQuoteView `json:"quotes"`
	}
	if getDraft.Code != http.StatusOK || json.Unmarshal(getDraft.Body.Bytes(), &draftResp) != nil {
		t.Fatalf("GET draft = %d %s", getDraft.Code, getDraft.Body.String())
	}
	if draftResp.Text != "working on it" || len(draftResp.Quotes) != 1 {
		t.Fatalf("unexpected draft response: %+v", draftResp)
	}
	q := draftResp.Quotes[0]
	wantURL := "/assistants/" + sa.id + "?from=m2#message-m2"
	if q.MessageID != "m2" || q.Role != "assistant" || q.Author != "Claude" || q.Headline != "" || q.Tone != "assistant" || q.Icon != "ti-sparkles" || q.URL != wantURL {
		t.Fatalf("unexpected draft quote view: %+v", q)
	}

	inst, err := s.assistants.Get(sa.id)
	if err != nil {
		t.Fatal(err)
	}
	data := s.assistantData(inst, "")
	if data.DraftQuotes == "" || !strings.Contains(data.DraftQuotes, `"messageId":"m2"`) {
		t.Fatalf("DraftQuotes = %q", data.DraftQuotes)
	}
	page := sa.get("/assistants/" + sa.id)
	if !strings.Contains(page, `draft-quotes="`) || !strings.Contains(page, `Here: the proof`) {
		t.Fatalf("assistant page missing draft-quotes attribute")
	}

	otherInst, err := s.assistants.Get(sa.other)
	if err != nil {
		t.Fatal(err)
	}
	otherInst.Messages = []assistant.Message{{ID: "x1", Role: assistant.RoleUser, Content: "elsewhere", State: assistant.StateComplete, CreatedAt: time.Now()}}
	assistant.NewStore(s.cfg.StateDir).Save(otherInst)
	for _, badID := range []string{"missing", "x1"} {
		rec = postJSON(sa.id, url.Values{"form": {"message"}, "message": {"reply"}, "quotes": {`[{"messageId":"` + badID + `","text":"x"}]`}})
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "A quoted message is no longer in this conversation.") {
			t.Fatalf("send with %s = %d %s", badID, rec.Code, rec.Body.String())
		}
	}

	rec = postJSON(sa.id, url.Values{"form": {"message"}, "message": {"Look at this"}, "quotes": {`[{"messageId":"m1","role":"cockpit","author":"Spoof","text":"Show me"}]`}})
	if rec.Code != http.StatusOK || drainDraftEvents() != 1 {
		t.Fatalf("send with quotes = %d %s", rec.Code, rec.Body.String())
	}
	t.Cleanup(func() {
		s.assistants.Cancel(sa.id)
		for deadline := time.Now().Add(3 * time.Second); !s.assistants.RunningSince(sa.id).IsZero() && time.Now().Before(deadline); {
			time.Sleep(20 * time.Millisecond)
		}
	})
	getDraft = httptest.NewRecorder()
	r.ServeHTTP(getDraft, httptest.NewRequest(http.MethodGet, "/assistants/"+sa.id+"/draft", nil))
	draftResp = struct {
		Text   string                 `json:"text"`
		Quotes []render.ChatQuoteView `json:"quotes"`
	}{}
	if err := json.Unmarshal(getDraft.Body.Bytes(), &draftResp); err != nil || draftResp.Text != "" || len(draftResp.Quotes) != 0 {
		t.Fatalf("draft not cleared after send: %s", getDraft.Body.String())
	}
	inst, _ = s.assistants.Get(sa.id)
	if got := s.assistantData(inst, "").DraftQuotes; got != "" {
		t.Fatalf("want empty DraftQuotes after send, got %q", got)
	}
}

func TestQuoteViewsOwnerAndGuestURLsAndAppearance(t *testing.T) {
	sa := newSharedAssistant(t)
	s := sa.s
	inst, err := s.assistants.Get(sa.id)
	if err != nil {
		t.Fatal(err)
	}

	longByLines := "1\n2\n3\n4\n5"
	shortByLines := "1\n2\n3\n4"
	longByRunes := strings.Repeat("a", 261)
	shortByRunes := strings.Repeat("a", 260)

	inst.Messages = append(inst.Messages, assistant.Message{
		ID:        "m3",
		Role:      assistant.RoleUser,
		Content:   "Follow up",
		State:     assistant.StateComplete,
		CreatedAt: time.Now(),
		Quotes: []assistant.MessageQuote{
			{MessageID: "m1", Role: assistant.RoleUser, Text: shortByLines},
			{MessageID: "m2", Role: assistant.RoleAssistant, Text: longByLines},
			{MessageID: "n1", Role: assistant.RoleCockpit, Headline: "DONE: job", NoteSource: assistant.NoteCheck, NoteVerdict: string(assistant.VerdictDone), Text: shortByRunes},
			{MessageID: "n2", Role: assistant.RoleCockpit, Headline: "BLOCKED: job", NoteSource: assistant.NoteCheck, NoteVerdict: string(assistant.VerdictBlocked), Text: longByRunes},
			{MessageID: "n3", Role: assistant.RoleCockpit, Headline: "STOPPED: job", NoteSource: assistant.NoteCheck, NoteVerdict: string(assistant.VerdictExpired), Text: "stopped"},
			{MessageID: "n4", Role: assistant.RoleCockpit, Headline: "Compose failed: app", NoteSource: assistant.NoteCompose, NoteVerdict: assistant.ComposeKindFailed, Text: "exit 1"},
			{MessageID: "n5", Role: assistant.RoleCockpit, Headline: "Approved: delete", NoteSource: assistant.NoteApproval, NoteVerdict: approval.Done, Text: "approved"},
			{MessageID: "n6", Role: assistant.RoleCockpit, Headline: "Declined: delete", NoteSource: assistant.NoteApproval, NoteVerdict: approval.Declined, Text: "declined"},
			{MessageID: "n7", Role: assistant.RoleAssistant, Headline: "nightly", NoteSource: assistant.NoteEvent, NoteVerdict: "tick", Text: "ran"},
			{MessageID: "u9", Role: assistant.RoleUser, Author: "Anna", Text: "from slack"},
		},
	})
	assistant.NewStore(s.cfg.StateDir).Save(inst)

	ownerViews := s.assistantMessageViews(inst, false, len(inst.Messages)-1, len(inst.Messages))
	if len(ownerViews) != 1 || len(ownerViews[0].Quotes) != 10 {
		t.Fatalf("unexpected owner quote views: %+v", ownerViews)
	}
	qs := ownerViews[0].Quotes
	ownerPrefix := "/assistants/" + sa.id + "?from="
	for _, q := range qs {
		if !strings.HasPrefix(q.URL, ownerPrefix) {
			t.Fatalf("owner quote URL = %q, want prefix %q", q.URL, ownerPrefix)
		}
	}

	checks := []struct {
		idx    int
		author string
		tone   string
		icon   string
		long   bool
	}{
		{0, "You", "user", "ti-user", false},
		{1, "Claude", "assistant", "ti-sparkles", true},
		{2, "Cockpit", "done", "ti-steering-wheel", false},
		{3, "Cockpit", "blocked", "ti-steering-wheel", true},
		{4, "Cockpit", "info", "ti-steering-wheel-off", false},
		{5, "Cockpit", "failed", "ti-brand-docker", false},
		{6, "Cockpit", "done", "ti-shield-check", false},
		{7, "Cockpit", "info", "ti-shield-check", false},
		{8, "Claude", "event", "ti-bolt", false},
		{9, "Anna", "user", "ti-user", false},
	}
	for _, want := range checks {
		got := qs[want.idx]
		if got.Author != want.author || got.Tone != want.tone || got.Icon != want.icon || got.Long != want.long {
			t.Errorf("quote[%d] = (%q, %q, %q, long=%v), want (%q, %q, %q, long=%v)",
				want.idx, got.Author, got.Tone, got.Icon, got.Long,
				want.author, want.tone, want.icon, want.long)
		}
	}

	base := sa.link(t, []string{"shop"}, sa.id)
	g := &guest{base: base}
	guestViews := s.guestChatViews(g, inst, len(inst.Messages)-1, len(inst.Messages))
	if len(guestViews) != 1 || len(guestViews[0].Quotes) != 10 {
		t.Fatalf("unexpected guest quote views: %+v", guestViews)
	}
	guestPrefix := base + "/assistants/" + sa.id + "?from="
	for _, q := range guestViews[0].Quotes {
		if !strings.HasPrefix(q.URL, guestPrefix) || strings.HasPrefix(q.URL, "/assistants/") {
			t.Fatalf("guest quote URL leaked outside share: %q", q.URL)
		}
	}

	baseMsg := assistant.Message{ID: "m", Role: assistant.RoleUser, State: assistant.StateComplete, Content: "hi"}
	withQuote := baseMsg
	withQuote.Quotes = []assistant.MessageQuote{{MessageID: "m1", Role: assistant.RoleUser, Text: "Show me"}}
	if messagePrint(baseMsg) == messagePrint(withQuote) {
		t.Fatal("messagePrint ignored Quotes")
	}
}

func TestQuoteCardsAndHeadControlsRenderOwnerAndGuest(t *testing.T) {
	sa := newSharedAssistant(t)
	s := sa.s
	inst, err := s.assistants.Get(sa.id)
	if err != nil {
		t.Fatal(err)
	}

	xss := `<script>alert(1)</script><img src=x onerror="alert(2)">`
	longText := "line 1\nline 2\nline 3\nline 4\nline 5 with " + xss
	inst.Messages = append(inst.Messages,
		assistant.Message{
			ID:        "q-user",
			Role:      assistant.RoleUser,
			Content:   "My reply below",
			State:     assistant.StateComplete,
			CreatedAt: time.Now(),
			Quotes: []assistant.MessageQuote{
				{MessageID: "m1", Role: assistant.RoleUser, Author: "Bob " + xss, Text: "Short line"},
				{MessageID: "m2", Role: assistant.RoleAssistant, Headline: "DONE: " + xss, NoteSource: assistant.NoteCheck, NoteVerdict: string(assistant.VerdictDone), Text: longText, Whole: true},
			},
		},
		assistant.Message{ID: "m-stream", Role: assistant.RoleAssistant, Content: "typing", State: assistant.StateStreaming, CreatedAt: time.Now()},
		assistant.Message{ID: "m-queued", Role: assistant.RoleUser, Content: "waiting", State: assistant.StateQueued, CreatedAt: time.Now()},
		assistant.Message{ID: "m-compact", Role: assistant.RoleCockpit, State: assistant.StateComplete, Compact: &assistant.Compaction{Outcome: assistant.CompactApplied}, CreatedAt: time.Now()},
		assistant.Message{ID: "m-answered", Role: assistant.RoleUser, Content: "picked", State: assistant.StateComplete, Answers: &assistant.Answers{Message: "m2"}, CreatedAt: time.Now()},
		assistant.Message{ID: "m-failed", Role: assistant.RoleAssistant, Content: "", State: assistant.StateFailed, Error: "boom", CreatedAt: time.Now()},
		assistant.Message{ID: "m-stopped", Role: assistant.RoleAssistant, Content: "partial answer", State: assistant.StateCancelled, CreatedAt: time.Now()},
		assistant.Message{ID: "m-note", Role: assistant.RoleCockpit, Content: "Check details", State: assistant.StateComplete, Note: &assistant.Note{Source: assistant.NoteCheck, Headline: "DONE: build", Verdict: string(assistant.VerdictDone)}, CreatedAt: time.Now()},
	)
	assistant.NewStore(s.cfg.StateDir).Save(inst)

	tpl := render.HTMLTemplate(s.assets.assetPath, "test", "test", s.plugins, nil)
	renderBubble := func(view render.AssistantMessageView) string {
		t.Helper()
		var out strings.Builder
		if err := tpl.ExecuteTemplate(&out, "chat_message.gohtml", render.ChatMessageData{Message: view}); err != nil {
			t.Fatalf("render chat_message: %v", err)
		}
		return out.String()
	}

	ownerViews := s.assistantMessageViews(inst, false, 0, len(inst.Messages))
	byID := map[string]render.AssistantMessageView{}
	for _, v := range ownerViews {
		byID[v.ID] = v
	}

	userHTML := renderBubble(byID["q-user"])
	for _, want := range []string{
		`data-quote-stack`,
		`data-quote-id="m1" data-quote-tone="user"`,
		`data-quote-id="m2" data-quote-tone="done" data-quote-whole data-quote-long`,
		`href="/assistants/` + sa.id + `?from=m1#message-m1" data-quote-jump="m1"`,
		`href="/assistants/` + sa.id + `?from=m2#message-m2" data-quote-jump="m2"`,
		`Bob &lt;script&gt;alert(1)&lt;/script&gt;`,
		`DONE: &lt;script&gt;alert(1)&lt;/script&gt;`,
		`data-quote-toggle aria-expanded="false">Show more</button>`,
		`data-assistant-quote-msg`,
		`<dc-head-fold class="terminal-tab-menu my-n2"`,
	} {
		if !strings.Contains(userHTML, want) {
			t.Fatalf("owner user bubble missing %q:\n%s", want, userHTML)
		}
	}
	if strings.Contains(userHTML, "<script>") || strings.Contains(userHTML, "<img src=x") {
		t.Fatalf("unescaped XSS in owner quote card:\n%s", userHTML)
	}
	if strings.Count(userHTML, `data-quote-toggle aria-expanded="false" hidden>Show more</button>`) != 1 {
		t.Fatalf("want 1 hidden Show more toggle on short quote, got %d:\n%s", strings.Count(userHTML, `data-quote-toggle aria-expanded="false" hidden>Show more</button>`), userHTML)
	}
	if strings.Count(userHTML, `data-quote-toggle aria-expanded="false">Show more</button>`) != 1 {
		t.Fatalf("want 1 visible Show more toggle on Long quote, got %d:\n%s", strings.Count(userHTML, `data-quote-toggle aria-expanded="false">Show more</button>`), userHTML)
	}
	stackIdx := strings.Index(userHTML, "data-quote-stack")
	textIdx := strings.Index(userHTML, "data-assistant-text")
	if stackIdx < 0 || textIdx < 0 || stackIdx > textIdx {
		t.Fatalf("quote stack must render before data-assistant-text")
	}

	for _, id := range []string{"m1", "m2", "q-user", "m-stopped", "m-note"} {
		if !byID[id].CanQuote {
			t.Errorf("owner view %s should have CanQuote=true", id)
		}
		html := renderBubble(byID[id])
		if !strings.Contains(html, "data-assistant-quote-msg") || !strings.Contains(html, "<dc-head-fold") {
			t.Errorf("owner bubble %s missing quote button or head fold", id)
		}
	}
	withAudio := byID["m2"]
	withAudio.AudioURL = "/assistants/" + sa.id + "/messages/m2/audio"
	if !strings.Contains(renderBubble(withAudio), `<dc-head-fold class="terminal-tab-menu"`) {
		t.Fatalf("owner answer with AudioURL should not put my-n2 on dc-head-fold")
	}
	for _, id := range []string{"m-stream", "m-queued", "m-compact", "m-answered", "m-failed"} {
		if byID[id].CanQuote {
			t.Errorf("owner view %s must have CanQuote=false", id)
		}
		if strings.Contains(renderBubble(byID[id]), "data-assistant-quote-msg") {
			t.Errorf("owner bubble %s must not render data-assistant-quote-msg", id)
		}
	}

	blockedViews := s.assistantMessageViews(inst, true, 0, len(inst.Messages))
	for _, v := range blockedViews {
		if v.CanQuote {
			t.Errorf("blocked assistant view %s must have CanQuote=false", v.ID)
		}
		if strings.Contains(renderBubble(v), "data-assistant-quote-msg") {
			t.Errorf("blocked assistant bubble %s must not render data-assistant-quote-msg", v.ID)
		}
	}

	base := sa.link(t, []string{"shop"}, sa.id)
	guestPage := sa.guest(base + "/assistants/" + sa.id).Body.String()
	for _, want := range []string{
		`data-quote-stack`,
		`href="` + base + `/assistants/` + sa.id + `?from=m1#message-m1" data-quote-jump="m1"`,
		`href="` + base + `/assistants/` + sa.id + `?from=m2#message-m2" data-quote-jump="m2"`,
		`data-quote-toggle aria-expanded="false">Show more</button>`,
		`/css/chat-quote.`,
		`"@dc/chat-quote-spot":`,
	} {
		if !strings.Contains(guestPage, want) {
			t.Fatalf("guest page missing %q", want)
		}
	}
	for _, never := range []string{
		`data-assistant-quote-msg`,
		`<dc-head-fold`,
		`href="/assistants/` + sa.id,
		`<script>alert(1)</script>`,
	} {
		if strings.Contains(guestPage, never) {
			t.Fatalf("guest page must not contain %q", never)
		}
	}

	if got := string(plainTextHTML("> quoted line")); !strings.Contains(got, "dc-user-quote") {
		t.Fatalf("plainTextHTML missing dc-user-quote: %q", got)
	}

	copied := copyViews("Claude", []coder.Message{
		{ID: "c1", Role: coder.RoleUser, Parts: []coder.Part{{Kind: coder.PartText, Text: "hello"}}},
		{ID: "c2", Role: coder.RoleCoder, Parts: []coder.Part{{Kind: coder.PartText, Text: "world"}}},
	})
	for _, v := range copied {
		if v.CanQuote {
			t.Errorf("coder copy view %s must have CanQuote=false", v.ID)
		}
		if strings.Contains(renderBubble(v), "data-assistant-quote-msg") {
			t.Errorf("coder copy bubble %s must not render data-assistant-quote-msg", v.ID)
		}
	}
}

func TestQuoteCommentsHTTPInputCapRenderAndHash(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sa := newSharedAssistant(t)
	s := sa.s

	r := gin.New()
	r.SetHTMLTemplate(render.HTMLTemplate(s.assets.assetPath, "test", "test", s.plugins, nil))
	r.POST("/assistants/:id", s.handleAssistantAction)
	r.GET("/assistants/:id/draft", s.handleAssistantDraft)

	postJSON := func(form url.Values) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/assistants/"+sa.id, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		r.ServeHTTP(rec, req)
		return rec
	}

	oversized := `[{"messageId":"m1","text":"` + strings.Repeat("a", maxQuoteInputBytes+10) + `"}]`
	for _, formKind := range []string{"draft", "message"} {
		rec := postJSON(url.Values{"form": {formKind}, "message": {"hi"}, "quotes": {oversized}})
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "The quotes are too long.") {
			t.Fatalf("%s oversized quotes = %d %s", formKind, rec.Code, rec.Body.String())
		}
	}

	draftQuotes := `[{"messageId":"m2","text":"Here: the proof","comment":"Check this line"}]`
	rec := postJSON(url.Values{"form": {"draft"}, "message": {""}, "quotes": {draftQuotes}})
	if rec.Code != http.StatusOK {
		t.Fatalf("draft with comment = %d %s", rec.Code, rec.Body.String())
	}
	getDraft := httptest.NewRecorder()
	r.ServeHTTP(getDraft, httptest.NewRequest(http.MethodGet, "/assistants/"+sa.id+"/draft", nil))
	var draftResp struct {
		Quotes []render.ChatQuoteView `json:"quotes"`
	}
	if getDraft.Code != http.StatusOK || json.Unmarshal(getDraft.Body.Bytes(), &draftResp) != nil || len(draftResp.Quotes) != 1 || draftResp.Quotes[0].Comment != "Check this line" {
		t.Fatalf("GET draft quote comment = %d %s", getDraft.Code, getDraft.Body.String())
	}

	xss := `<script>alert(3)</script>`
	sendQuotes := `[{"messageId":"m1","text":"Show me","comment":"Reply ` + xss + `\nline 2"},{"messageId":"m2","text":"Here: the proof","comment":""}]`
	rec = postJSON(url.Values{"form": {"message"}, "message": {""}, "quotes": {sendQuotes}})
	if rec.Code != http.StatusOK {
		t.Fatalf("send comment only = %d %s", rec.Code, rec.Body.String())
	}
	t.Cleanup(func() {
		s.assistants.Cancel(sa.id)
		for deadline := time.Now().Add(3 * time.Second); !s.assistants.RunningSince(sa.id).IsZero() && time.Now().Before(deadline); {
			time.Sleep(20 * time.Millisecond)
		}
	})

	ownerPage := sa.get("/assistants/" + sa.id)
	for _, want := range []string{
		`"@dc/chat-quote-tray":`,
		`data-assistant-quote-pop`,
		`data-assistant-quote-copy`,
		`data-assistant-quote-preview`,
		`data-assistant-quotes`,
		`data-quote-entry`,
		`data-quote-reply`,
		`Reply &lt;script&gt;alert(3)&lt;/script&gt;<br>line 2`,
	} {
		if !strings.Contains(ownerPage, want) {
			t.Fatalf("owner page missing %q", want)
		}
	}
	if strings.Contains(ownerPage, xss) {
		t.Fatal("owner page rendered unescaped quote comment")
	}

	base := sa.link(t, []string{"shop"}, sa.id)
	guestPage := sa.guest(base + "/assistants/" + sa.id).Body.String()
	for _, want := range []string{
		`data-quote-entry`,
		`data-quote-reply`,
		`Reply &lt;script&gt;alert(3)&lt;/script&gt;<br>line 2`,
	} {
		if !strings.Contains(guestPage, want) {
			t.Fatalf("guest page missing %q", want)
		}
	}
	for _, never := range []string{`data-assistant-quote-pop`, `data-assistant-quotes`, xss} {
		if strings.Contains(guestPage, never) {
			t.Fatalf("guest page must not contain %q", never)
		}
	}

	mA := assistant.Message{ID: "m", Role: assistant.RoleUser, State: assistant.StateComplete, Quotes: []assistant.MessageQuote{{MessageID: "m1", Text: "Show me", Comment: "one"}}}
	mB := assistant.Message{ID: "m", Role: assistant.RoleUser, State: assistant.StateComplete, Quotes: []assistant.MessageQuote{{MessageID: "m1", Text: "Show me", Comment: "two"}}}
	if messagePrint(mA) == messagePrint(mB) {
		t.Fatal("messagePrint ignored Quote.Comment")
	}
}
