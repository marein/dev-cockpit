package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/approval"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/web/render"
)

func noteOfKind(kind, content string) assistant.Message {
	m := assistant.Message{ID: "m-" + kind, Role: assistant.RoleCockpit, Content: content, CreatedAt: time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC), State: assistant.StateComplete}
	switch kind {
	case noteKindDone, noteKindBlocked:
		verdict := map[string]assistant.Verdict{noteKindDone: assistant.VerdictDone, noteKindBlocked: assistant.VerdictBlocked}[kind]
		m.Note = &assistant.Note{Source: assistant.NoteCheck, Headline: "JOB: " + kind, Verdict: string(verdict)}
	case noteKindStopped:
		m.Note = &assistant.Note{Source: assistant.NoteCheck, Headline: "STOPPED: job", Verdict: string(assistant.VerdictExpired)}
	case noteKindCompose:
		m.Note = &assistant.Note{Source: assistant.NoteCompose, Headline: "Compose done: up", Verdict: assistant.ComposeKindDone}
	case noteKindApproval:
		m.Note = &assistant.Note{Source: assistant.NoteApproval, Headline: "Approved: delete", Verdict: approval.Declined}
	case noteKindEvent:
		m.Role = assistant.RoleAssistant
		m.Auto = true
		m.Origin = &assistant.Note{Source: assistant.NoteEvent, Headline: "nightly", Verdict: "done"}
	}
	return m
}

func TestEveryNoteKindIsTheSwitchItsBadgeNames(t *testing.T) {
	cases := map[string]*assistant.Note{
		noteKindDone:     {Source: assistant.NoteCheck, Verdict: "done"},
		noteKindBlocked:  {Source: assistant.NoteCheck, Verdict: "blocked"},
		noteKindStopped:  {Source: assistant.NoteCheck, Verdict: "expired"},
		noteKindCompose:  {Source: assistant.NoteCompose, Verdict: "failed"},
		noteKindApproval: {Source: assistant.NoteApproval, Verdict: "done"},
		noteKindEvent:    {Source: assistant.NoteEvent, Verdict: "done"},
	}
	for want, note := range cases {
		if got := noteKindOf(note); got != want {
			t.Fatalf("a %s note with %s reads as %s, want %s", note.Source, note.Verdict, got, want)
		}
	}
	if len(cases) != len(noteKinds) {
		t.Fatalf("the tab lists %d kinds, the thread knows %d", len(noteKinds), len(cases))
	}
	if got := noteKindOf(&assistant.Note{Source: assistant.NoteCheck, Verdict: "working"}); got != "" {
		t.Fatalf("a check of another verdict reads as %s, want no kind", got)
	}
}

// The server decides the start of every fold, so every surface that renders
// the bubble, the owner's page, an editor tab and a guest's link, shows a
// kind the same way and nothing opens a fold after the first paint.
func TestANoteArrivesUnfoldedOrFoldedAsItsKindsSwitchSays(t *testing.T) {
	_, s := modelSettingsServer(t)
	tpl := testTemplates(t)
	long := strings.Repeat("The job is finished and every file it was about is written. ", 5)
	render1 := func(kind, content string) string {
		view := s.assistantMessageView("inst", noteOfKind(kind, content), false, true, "claude")
		return renderTemplate(t, tpl, "chat_message.gohtml", render.ChatMessageData{Message: view})
	}
	check := func(kind string, unfolded bool) {
		t.Helper()
		out := render1(kind, long)
		id := "note-m-" + kind
		if !strings.Contains(out, `data-assistant-note-kind="`+kind+`"`) {
			t.Fatalf("%s does not name its kind: %s", kind, out)
		}
		state := `aria-expanded="false"`
		rest := `class="collapse" id="` + id + `"`
		if unfolded {
			state = `aria-expanded="true"`
			rest = `class="collapse show" id="` + id + `"`
		}
		if !strings.Contains(out, rest) || strings.Count(out, state) != 1 || strings.Count(out, `data-bs-target="#`+id+`"`) != 1 {
			t.Fatalf("%s should start unfolded=%v: %s", kind, unfolded, out)
		}
		fold := out[strings.Index(out, "data-assistant-note-fold"):]
		fold = fold[:strings.Index(fold, "</button>")]
		if !strings.Contains(fold, "data-assistant-note-preview>") || strings.Index(out, "data-assistant-note-fold") > strings.Index(out, rest) {
			t.Fatalf("%s does not keep its preview in the fold above the whole text: %s", kind, out)
		}
		if !strings.Contains(out[strings.Index(out, rest):], `data-assistant-text>`) {
			t.Fatalf("%s does not hold its whole text under the fold: %s", kind, out)
		}
		short := render1(kind, "Done.")
		if strings.Contains(short, "data-assistant-note-fold") || strings.Contains(short, "data-assistant-note-rest") {
			t.Fatalf("a short %s folds a text its preview holds whole: %s", kind, short)
		}
	}
	for _, kind := range noteKinds {
		check(kind.ID, false)
	}
	for _, kind := range noteKinds {
		setNoteUnfolded(s.settings, kind, true)
	}
	for _, kind := range noteKinds {
		check(kind.ID, true)
	}
	stray := noteOfKind(noteKindDone, long)
	stray.Note.Verdict = string(assistant.VerdictWorking)
	out := renderTemplate(t, tpl, "chat_message.gohtml", render.ChatMessageData{Message: s.assistantMessageView("inst", stray, false, true, "claude")})
	if !strings.Contains(out, `class="collapse" id="note-m-done"`) || !strings.Contains(out, `aria-expanded="false"`) {
		t.Fatalf("a check of another verdict does not arrive folded with every kind on: %s", out)
	}
}

// Every kind starts folded, only a kind switched on is stored, a kind the
// form did not post stays as it stands, and the page reads back what was
// saved.
func TestTheThreadTabRoundTrips(t *testing.T) {
	r, s := modelSettingsServer(t)
	r.GET(assistantThreadSettingsPath, s.handleSettingsAssistantThread)
	r.POST(assistantThreadSettingsPath, s.handleSettingsAssistantThreadSave)
	page := getPage(t, r, assistantThreadSettingsPath)
	for _, kind := range noteKinds {
		row := page[strings.Index(page, `data-assistant-unfold-kind="`+kind.ID+`"`):]
		row = row[:strings.Index(row, "</label>")]
		if !strings.Contains(row, kind.Label) || !strings.Contains(row, kind.Hint) || strings.Contains(row, " checked>") {
			t.Fatalf("the row of %s reads %s", kind.ID, row)
		}
	}
	if !strings.Contains(page, ">Thread</a>") || !strings.Contains(page, "Arrive unfolded") {
		t.Fatal("the tab is not named or its switches say nothing")
	}
	rec := postForm(t, r, assistantThreadSettingsPath, url.Values{"unfold-done": {"0", "1"}, "unfold-compose": {"0", "1"}, "unfold-event": {"0"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != assistantThreadSettingsPath {
		t.Fatalf("want the save to land back on the tab, got %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if s.settings.Get("assistant-unfold-done") != "on" || s.settings.Get("assistant-unfold-compose") != "on" {
		t.Fatalf("the switches were not stored: %q %q", s.settings.Get("assistant-unfold-done"), s.settings.Get("assistant-unfold-compose"))
	}
	if _, ok := s.settings.Lookup("assistant-unfold-event"); ok {
		t.Fatal("a switch left off was stored")
	}
	if !NoteUnfolded(s.settings, noteKindDone) || !NoteUnfolded(s.settings, noteKindCompose) || NoteUnfolded(s.settings, noteKindBlocked) {
		t.Fatal("the saved switches do not hold")
	}
	page = getPage(t, r, assistantThreadSettingsPath)
	row := page[strings.Index(page, `data-assistant-unfold-kind="done"`):]
	if !strings.Contains(row[:strings.Index(row, "</label>")], " checked>") {
		t.Fatal("the tab does not read back a switch that was saved on")
	}
	postForm(t, r, assistantThreadSettingsPath, url.Values{"unfold-done": {"0"}})
	if _, ok := s.settings.Lookup("assistant-unfold-done"); ok || !NoteUnfolded(s.settings, noteKindCompose) {
		t.Fatal("switching off kept a key, or a kind not posted moved")
	}
	if NoteUnfolded(s.settings, "nothing") {
		t.Fatal("an unknown kind unfolds")
	}
}
