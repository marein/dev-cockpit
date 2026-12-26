package web

import (
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/project"
)

type someCoders []string

func (ids someCoders) Available() []assistant.CoderInfo {
	out := make([]assistant.CoderInfo, 0, len(ids))
	for _, id := range ids {
		out = append(out, assistant.CoderInfo{ID: id, Label: id, Runner: answerRunner{}})
	}
	return out
}

type examplePages struct {
	s    *Server
	root string
	get  func(path string) string
	post func(path string, form url.Values) *httptest.ResponseRecorder
}

func assistantExamplePages(t *testing.T, coders assistant.Coders) examplePages {
	t.Helper()
	root := t.TempDir()
	s, raw := ownerPages(t, project.NewRepository(root, nil))
	assistants, _, err := assistant.New(s.cfg.StateDir, coders, assistant.Cockpit{StateDir: s.cfg.StateDir})
	if err != nil {
		t.Fatal(err)
	}
	s.assistants = assistants
	return examplePages{
		s: s, root: root,
		get: func(path string) string { return raw(http.MethodGet, path, "", "").Body.String() },
		post: func(path string, form url.Values) *httptest.ResponseRecorder {
			return raw(http.MethodPost, path, "application/x-www-form-urlencoded", form.Encode())
		},
	}
}

func (p examplePages) projects(t *testing.T) string {
	t.Helper()
	entries, err := os.ReadDir(p.root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return strings.Join(names, ",")
}

// settled waits until no turn runs, so no write of one outlives the test.
func (p examplePages) settled(t *testing.T, id string) assistant.Instance {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		in, err := p.s.assistants.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if last, ok := in.Last(); p.s.assistants.RunningSince(id).IsZero() && (!ok || last.State != assistant.StateStreaming) {
			return in
		}
		if time.Now().After(deadline) {
			t.Fatal("the turn does not end")
		}
	}
}

var assistantExampleLink = regexp.MustCompile(`href="(/assistants/new\?example=[a-z]+)"`)

func TestAnAssistantExampleShowsItsMessageAndAsksForTheCoder(t *testing.T) {
	for _, coders := range []someCoders{{"claude", "copilot"}, {"copilot"}} {
		p := assistantExamplePages(t, coders)
		page := p.get("/assistants")
		work := page[strings.Index(page, "data-assistant-none"):]
		links := assistantExampleLink.FindAllStringSubmatch(work, -1)
		if len(links) != 3 || len(assistantExamples) != 3 {
			t.Fatalf("the empty page offers %v", links)
		}
		if sheet := p.get("/ctx/assistants?path=/assistants"); len(assistantExampleLink.FindAllString(sheet, -1)) != 3 {
			t.Error("the phone's sheet does not offer them")
		}
		if !strings.Contains(work, "Three coders") {
			t.Error("the battle does not say that three coders work")
		}
		for i, e := range assistantExamples {
			uses := "Creates the project party-page."
			if !strings.Contains(work, e.name) || !strings.Contains(work, html.EscapeString(e.gives+" "+uses)) {
				t.Errorf("the page misses the words of %s", e.id)
			}
			message := assistant.ExampleMessage(e.id)
			if !strings.Contains(message, "party-page") {
				t.Errorf("%s says %q", e.id, message)
			}
			for _, modal := range []string{"", "&modal=1"} {
				form := p.get(links[i][1] + modal)
				if !strings.Contains(form, html.EscapeString(message)+"</blockquote>") || !strings.Contains(form, uses) || !strings.Contains(form, "Start with Copilot") {
					t.Errorf("%s%s asks %s", e.id, modal, form)
				}
				if strings.Count(form, "data-coder-pick=") != len(coders) || strings.Count(form, `name="example" value="`+e.id+`"`) != len(coders) {
					t.Errorf("%s%s does not offer each coder once", e.id, modal)
				}
			}
		}
		if made := p.s.assistants.List(); len(made) != 0 || p.projects(t) != "" {
			t.Fatalf("a look at the choices made %v and %q", made, p.projects(t))
		}
	}
}

func TestAnAssistantExampleSendsItsMessage(t *testing.T) {
	for _, e := range assistantExamples {
		p := assistantExamplePages(t, someCoders{"claude", "copilot"})
		form := url.Values{"coder": {"copilot"}, "example": {e.id}}
		answer := p.post("/assistants/new?modal=1", form)
		list := p.s.assistants.List()
		if len(list) != 1 || answer.Code != http.StatusOK || !strings.Contains(answer.Body.String(), `"location":"/assistants/`+list[0].ID+`"`) {
			t.Fatalf("%s answered %d %s", e.id, answer.Code, answer.Body.String())
		}
		at := "/assistants/" + list[0].ID
		in := p.settled(t, list[0].ID)
		want := assistant.ExampleMessage(e.id)
		if p.projects(t) != "party-page" {
			t.Errorf("%s left the projects %q", e.id, p.projects(t))
		}
		if in.CoderID != "copilot" || in.Title != e.name || len(in.Messages) != 2 || in.Messages[0].Role != assistant.RoleUser || in.Messages[0].Content != want {
			t.Errorf("%s runs on %s, is called %q and holds %+v", e.id, in.CoderID, in.Title, in.Messages)
		}
		if draft, err := p.s.assistants.Draft(in.ID); err != nil || draft.Text != "" {
			t.Errorf("%s left the draft %q, %v", e.id, draft.Text, err)
		}
		if again := p.post("/assistants/new", url.Values{"coder": {"claude"}, "example": {e.id}}); again.Code != http.StatusSeeOther || again.Header().Get("Location") != at || len(p.s.assistants.List()) != 1 {
			t.Errorf("a second pick of %s answered %d %s", e.id, again.Code, again.Header().Get("Location"))
		}
		if page := p.get("/ctx/assistants?path=/assistants"); strings.Contains(page, "data-example") {
			t.Error("the examples stay beside an assistant")
		}
		if err := p.s.assistants.Delete(in.ID); err != nil {
			t.Fatal(err)
		}
		if next := p.post("/assistants/new", form); next.Code != http.StatusSeeOther || next.Header().Get("Location") == at || len(p.s.assistants.List()) != 1 {
			t.Errorf("after the first one was deleted a pick of %s answered %d %s", e.id, next.Code, next.Header().Get("Location"))
		}
		p.settled(t, p.s.assistants.List()[0].ID)
	}
}

// goneAfter is a coder that cannot run any more once an assistant was made on it.
type goneAfter struct {
	made func() bool
}

func (g goneAfter) Available() []assistant.CoderInfo {
	if g.made() {
		return nil
	}
	return someCoders{"claude"}.Available()
}

func TestAnAssistantStandsWhenItsMessageCannotGoOut(t *testing.T) {
	var p examplePages
	p = assistantExamplePages(t, goneAfter{func() bool { return p.s != nil && len(p.s.assistants.List()) > 0 }})
	answer := p.post("/assistants/new", url.Values{"coder": {"claude"}, "example": {"feature"}})
	list := p.s.assistants.List()
	if len(list) != 1 || list[0].MessageCount != 0 || answer.Header().Get("Location") != "/assistants/"+list[0].ID {
		t.Fatalf("the pick answered %d %s beside %v", answer.Code, answer.Header().Get("Location"), list)
	}
	if said := notice(p.get("/assistants/" + list[0].ID)); !strings.HasPrefix(said, "The message was not sent. ") || len(said) < 40 {
		t.Errorf("the page says %q", said)
	}
}

func TestARefusedAssistantExampleMakesNothing(t *testing.T) {
	p := assistantExamplePages(t, someCoders{"claude"})
	refused := func(form url.Values, want, mark string) {
		t.Helper()
		if page := p.post("/assistants/new", form); page.Code != http.StatusBadRequest || !strings.Contains(page.Body.String(), want) || !strings.Contains(page.Body.String(), mark) {
			t.Errorf("%v answered %d without its page", form, page.Code)
		}
		if dialog := p.post("/assistants/new?modal=1", form); dialog.Code != http.StatusBadRequest || !strings.Contains(dialog.Body.String(), `{"error":"`+want) {
			t.Errorf("%v answered the dialog %d %s", form, dialog.Code, dialog.Body.String())
		}
		if len(p.s.assistants.List()) != 0 {
			t.Errorf("%v made an assistant", form)
		}
	}
	refused(url.Values{"coder": {"nope"}, "example": {"rsvp"}}, "This coder cannot run an assistant.", "data-coder-choice")
	if page := p.post("/assistants/new", url.Values{"coder": {"claude"}, "example": {"build"}}); page.Code != http.StatusBadRequest || !strings.Contains(page.Body.String(), "Unknown example") || len(p.s.assistants.List()) != 0 {
		t.Errorf("an unknown example answered %d", page.Code)
	}
	if p.projects(t) != "" {
		t.Errorf("a refused pick made the projects %q", p.projects(t))
	}
	if _, err := p.s.exampleProject(t.Context()); err != nil {
		t.Fatal(err)
	}
	p.s.deletes.start(project.PartyPage, filepath.Join(p.root, project.PartyPage))
	refused(url.Values{"coder": {"claude"}, "example": {"battle"}}, "The project", "being deleted")
	for _, id := range []string{"nope", "../x", ""} {
		if page := p.get("/assistants/new?modal=1&example=" + url.QueryEscape(id)); strings.Contains(page, "data-coder-choice") || !strings.Contains(page, "data-assistant-none") {
			t.Errorf("%q is not the area", id)
		}
	}
}

func TestAnAssistantExampleRefusesATakenName(t *testing.T) {
	p := assistantExamplePages(t, someCoders{"claude"})
	if err := os.Mkdir(filepath.Join(p.root, "party-page"), 0o755); err != nil {
		t.Fatal(err)
	}
	taken := "The name party-page is already taken."
	for _, path := range []string{"/assistants", "/assistants/new?example=rsvp"} {
		if page := p.get(path); !strings.Contains(page, taken) || strings.Contains(page, "Creates the project") {
			t.Errorf("%s does not say that the name is taken", path)
		}
	}
	answer := p.post("/assistants/new?modal=1", url.Values{"coder": {"claude"}, "example": {"rsvp"}})
	if answer.Code != http.StatusBadRequest || !strings.Contains(answer.Body.String(), taken) || len(p.s.assistants.List()) != 0 {
		t.Errorf("the pick answered %d %s", answer.Code, answer.Body.String())
	}
	if left, err := os.ReadDir(filepath.Join(p.root, "party-page")); err != nil || len(left) != 0 || p.projects(t) != "party-page" {
		t.Errorf("the other directory holds %v %v beside %s", left, err, p.projects(t))
	}
}

func TestTheAnswerOfANewAssistantStays(t *testing.T) {
	p := assistantExamplePages(t, someCoders{"claude", "copilot"})
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/assistants/new", strings.NewReader("form=new&coder=copilot"))
	c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c.Request.Header.Set("Accept", "application/json")
	p.s.handleAssistantNew(c)
	var answer map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("the answer is %d %s", rec.Code, rec.Body.String())
	}
	id := p.s.assistants.List()[0].ID
	if name, ok := answer["name"]; len(answer) != 2 || answer["id"] != id || !ok || name != p.s.assistants.List()[0].Title {
		t.Errorf("the answer is %v", answer)
	}
	if made := p.s.assistants.List()[0]; made.MessageCount != 0 || p.projects(t) != "" {
		t.Errorf("a plain assistant holds %d messages beside %q", made.MessageCount, p.projects(t))
	}
	p.s.assistantRecent.Touch(id)
	if entry := p.get("/assistants/new"); !strings.Contains(entry, "/assistants/"+id) {
		t.Errorf("the bare address answered %s", entry)
	}
}

func TestNoCoderMeansNoAssistantExample(t *testing.T) {
	p := assistantExamplePages(t, someCoders{})
	for _, path := range []string{"/assistants", "/ctx/assistants?path=/assistants", "/assistants/new?example=rsvp"} {
		body := p.get(path)
		if strings.Contains(body, "data-example") || !strings.Contains(body, "No installed coder can run") {
			t.Errorf("%s offers an example without a coder", path)
		}
	}
}
