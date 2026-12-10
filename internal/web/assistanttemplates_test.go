package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	ginsessions "github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/pluginhost"
	"github.com/marein/dev-cockpit/internal/web/render"
)

func templatesServer(t *testing.T) (*gin.Engine, *assistant.MessageTemplates) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	assets, err := newStaticAssetManifest(nil)
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	store := assistant.NewMessageTemplates(t.TempDir())
	s := &Server{templates: store}
	r := gin.New()
	r.Use(ginsessions.Sessions("session", cookie.NewStore([]byte("test-key"))))
	r.SetHTMLTemplate(render.HTMLTemplate(assets.assetPath, "test", "test", pluginhost.NewSet(nil, nil), nil))
	r.GET("/assistants/templates", s.handleAssistantTemplates)
	r.POST("/assistants/templates", s.handleAssistantTemplatesSave)
	return r, store
}

func templatesCall(r *gin.Engine, method, accept string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/assistants/templates", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", accept)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

// The picker's read is a JSON list of slug, title, text and whether one is
// among the ones used last, in the picker's order: a use marked through the
// form comes first, the rest by title.
func TestTheTemplatesReadAsJSONInThePickersOrder(t *testing.T) {
	r, store := templatesServer(t)
	second, _ := store.Save("", "beta", "two\nlines")
	first, _ := store.Save("", "Alpha", "one")
	read := func() []map[string]any {
		t.Helper()
		rec := templatesCall(r, http.MethodGet, "application/json", nil)
		var got []map[string]any
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
			t.Fatalf("read = %d %s", rec.Code, rec.Body.String())
		}
		return got
	}
	got := read()
	if len(got) != 2 || got[0]["slug"] != first.Slug || got[1]["text"] != "two\nlines" || got[0]["recent"] != false || len(got[0]) != 4 {
		t.Fatalf("read %v", got)
	}
	if rec := templatesCall(r, http.MethodPost, "application/json", url.Values{"form": {"use"}, "slug": {second.Slug}}); rec.Code != http.StatusOK {
		t.Fatalf("the use answered %d %s", rec.Code, rec.Body.String())
	}
	got = read()
	if got[0]["slug"] != second.Slug || got[0]["recent"] != true || got[1]["slug"] != first.Slug || got[1]["recent"] != false {
		t.Fatalf("after a use the read is %v", got)
	}
	for _, slug := range []string{"../beta", "ffffffffffffffff", ""} {
		if rec := templatesCall(r, http.MethodPost, "application/json", url.Values{"form": {"use"}, "slug": {slug}}); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("a use of %q answered %d", slug, rec.Code)
		}
	}
	empty, _ := templatesServer(t)
	if rec := templatesCall(empty, http.MethodGet, "application/json", nil); strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("an empty read = %s", rec.Body.String())
	}
}

// The sheet renders a template as text, never as markup, and its edit box
// holds the text with a first empty line of its own.
func TestTheTemplatesSheetRendersTheTextAsText(t *testing.T) {
	r, store := templatesServer(t)
	if _, err := store.Save("", "<b>bold</b>", "\n<script>alert(1)</script>"); err != nil {
		t.Fatal(err)
	}
	body := templatesCall(r, http.MethodGet, "text/html", nil).Body.String()
	if strings.Contains(body, "<b>bold") || strings.Contains(body, "<script>") {
		t.Fatalf("markup of a template reached the sheet: %s", body)
	}
	if !strings.Contains(body, "&lt;b&gt;bold&lt;/b&gt;") || !strings.Contains(body, "aria-label=\"Text\">\n\n&lt;script&gt;") {
		t.Fatalf("the template is not in the sheet as text: %s", body)
	}
	if !strings.Contains(body, "Up to 60 characters.") || !strings.Contains(body, "Up to 32 KB") {
		t.Fatal("the sheet does not name its bounds")
	}
}

// A refusal names its field so the sheet says it there and keeps what was
// typed; a save answers the slug the sheet marks.
func TestATemplateSaveAnswersItsFieldOrItsSlug(t *testing.T) {
	r, store := templatesServer(t)
	for _, c := range []struct {
		form  url.Values
		field string
	}{
		{url.Values{"form": {"save"}, "title": {""}, "text": {"x"}}, "title"},
		{url.Values{"form": {"save"}, "title": {strings.Repeat("x", assistant.MaxTemplateTitle+1)}, "text": {"x"}}, "title"},
		{url.Values{"form": {"save"}, "title": {"t"}, "text": {"  "}}, "text"},
		{url.Values{"form": {"save"}, "title": {"t"}, "text": {strings.Repeat("x", assistant.MaxPromptBytes+1)}}, "text"},
		{url.Values{"form": {"delete"}, "slug": {"../x"}}, ""},
	} {
		rec := templatesCall(r, http.MethodPost, "application/json", c.form)
		var answer map[string]string
		_ = json.Unmarshal(rec.Body.Bytes(), &answer)
		if rec.Code != http.StatusUnprocessableEntity || answer["field"] != c.field || answer["error"] == "" {
			t.Fatalf("%v answered %d %v", c.form, rec.Code, answer)
		}
	}
	if rec := templatesCall(r, http.MethodPost, "text/html", url.Values{"form": {"save"}, "title": {""}, "text": {"x"}}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a refused form post answered %d", rec.Code)
	}
	rec := templatesCall(r, http.MethodPost, "application/json", url.Values{"form": {"save"}, "title": {"Ship it"}, "text": {"Grüße 🚀"}})
	var answer map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &answer)
	list := store.List()
	if rec.Code != http.StatusOK || len(list) != 1 || answer["slug"] != list[0].Slug || list[0].Text != "Grüße 🚀" {
		t.Fatalf("the save answered %d %v, stored %#v", rec.Code, answer, list)
	}
	if rec := templatesCall(r, http.MethodPost, "application/json", url.Values{"form": {"delete"}, "slug": {list[0].Slug}}); rec.Code != http.StatusOK || len(store.List()) != 0 {
		t.Fatalf("the delete answered %d", rec.Code)
	}
}

// At the bound the sheet offers no add form, it says why.
func TestAFullTemplatesSheetOffersNoAdd(t *testing.T) {
	r, store := templatesServer(t)
	for i := 0; i < assistant.MaxTemplates; i++ {
		if _, err := store.Save("", "t", "x"); err != nil {
			t.Fatal(err)
		}
	}
	body := templatesCall(r, http.MethodGet, "text/html", nil).Body.String()
	if strings.Contains(body, `id="templates-new"`) || !strings.Contains(body, "Delete one to add another.") {
		t.Fatal("a full sheet still offers the add form")
	}
}
