package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
)

// notesInThread lands one note per kind under the shared assistant, each
// with a report longer than its preview, and answers the ids of the check
// notes and of the others.
func notesInThread(t *testing.T, sa *sharedAssistant) (checks, others []string) {
	t.Helper()
	inst, err := sa.s.assistants.Get(sa.id)
	if err != nil {
		t.Fatal(err)
	}
	report := strings.Repeat("The coder finished the readme and ran every test of the app. ", 6)
	note := func(id string, n assistant.Note) assistant.Message {
		return assistant.Message{ID: id, Role: assistant.RoleCockpit, Content: report, State: assistant.StateComplete, CreatedAt: time.Now(), Note: &n}
	}
	inst.Messages = append(inst.Messages,
		note("done", assistant.Note{Source: assistant.NoteCheck, Headline: "DONE: coder-1", Verdict: string(assistant.VerdictDone), Terminal: "coder-1"}),
		note("blocked", assistant.Note{Source: assistant.NoteCheck, Headline: "Blocked: coder-1", Verdict: string(assistant.VerdictBlocked), Terminal: "coder-1"}),
		note("stopped", assistant.Note{Source: assistant.NoteCheck, Headline: "Stopped: coder-1", Verdict: string(assistant.VerdictExpired), Terminal: "coder-1"}),
		note("checked", assistant.Note{Source: assistant.NoteCheck, Headline: "Checked: coder-1", Verdict: string(assistant.VerdictWorking), Terminal: "coder-1"}),
		note("compose", assistant.Note{Source: assistant.NoteCompose, Headline: "Compose done: app", Verdict: assistant.ComposeKindDone}),
		note("approval", assistant.Note{Source: assistant.NoteApproval, Headline: "Approved: delete blog", Verdict: "done"}),
		assistant.Message{ID: "trigger", Role: assistant.RoleAssistant, Content: report, State: assistant.StateComplete, CreatedAt: time.Now(), Auto: true,
			Origin: &assistant.Note{Source: assistant.NoteEvent, Headline: "coder-1 finished"}},
	)
	assistant.NewStore(sa.s.cfg.StateDir).Save(inst)
	return []string{"done", "blocked", "stopped", "checked"}, []string{"compose", "approval", "trigger"}
}

var noteFoldPattern = regexp.MustCompile(`aria-expanded="(true|false)" aria-controls="note-([a-z]+)" data-assistant-note-fold`)
var noteRestPattern = regexp.MustCompile(`class="(collapse(?: show)?)" id="note-([a-z]+)" data-assistant-note-rest`)

// noteFolds reads every note of a page: whether its fold says expanded and
// whether its report stands shown, keyed by message id.
func noteFolds(t *testing.T, page string) map[string][2]bool {
	t.Helper()
	out := map[string][2]bool{}
	for _, m := range noteFoldPattern.FindAllStringSubmatch(page, -1) {
		v := out[m[2]]
		v[0] = m[1] == "true"
		out[m[2]] = v
	}
	for _, m := range noteRestPattern.FindAllStringSubmatch(page, -1) {
		v := out[m[2]]
		v[1] = m[1] == "collapse show"
		out[m[2]] = v
	}
	return out
}

func assertNotesOpen(t *testing.T, surface, page string, open bool, checks, others []string) {
	t.Helper()
	folds := noteFolds(t, page)
	for _, id := range checks {
		got, ok := folds[id]
		if !ok {
			t.Fatalf("%s: the check note %s has no fold", surface, id)
		}
		if got != [2]bool{open, open} {
			t.Fatalf("%s: the check note %s reads expanded %v, shown %v, want %v", surface, id, got[0], got[1], open)
		}
	}
	for _, id := range others {
		got, ok := folds[id]
		if !ok {
			t.Fatalf("%s: the note %s has no fold", surface, id)
		}
		if got != [2]bool{false, false} {
			t.Fatalf("%s: the note %s stands open", surface, id)
		}
	}
}

func (sa *sharedAssistant) switchReportsOpen(values ...string) *httptest.ResponseRecorder {
	return sa.post(assistantJobsSettingsPath, url.Values{"reports_open": values})
}

func TestJobReportsStandOpenOnEverySurfaceOnceSwitchedOn(t *testing.T) {
	sa := newSharedAssistant(t)
	checks, others := notesInThread(t, sa)
	base := sa.link(t, nil, sa.id)
	surfaces := func() map[string]string {
		out := map[string]string{
			"page":  sa.get("/assistants/" + sa.id),
			"tab":   sa.get("/assistants/" + sa.id + "/tab"),
			"guest": sa.guest(base + "/assistants/" + sa.id).Body.String(),
		}
		for _, id := range append(append([]string{}, checks...), others...) {
			out["pull "+id] = sa.get("/assistants/" + sa.id + "/messages/" + id)
		}
		return out
	}

	for name, page := range surfaces() {
		if strings.HasPrefix(name, "pull ") {
			id := strings.TrimPrefix(name, "pull ")
			assertNotesOpen(t, name, page, false, nil, []string{id})
			continue
		}
		assertNotesOpen(t, name, page, false, checks, others)
	}

	if rec := sa.switchReportsOpen("0", "1"); rec.Code != http.StatusSeeOther || sa.s.settings.Get(assistantReportsOpenKey) != "on" {
		t.Fatalf("switching on answered %d", rec.Code)
	}
	for name, page := range surfaces() {
		if strings.HasPrefix(name, "pull ") {
			id := strings.TrimPrefix(name, "pull ")
			if slices.Contains(checks, id) {
				assertNotesOpen(t, name, page, true, []string{id}, nil)
			} else {
				assertNotesOpen(t, name, page, true, nil, []string{id})
			}
			continue
		}
		assertNotesOpen(t, name, page, true, checks, others)
	}

	sa.switchReportsOpen("0")
	assertNotesOpen(t, "page switched off again", sa.get("/assistants/"+sa.id), false, checks, others)
}

func TestTheReportsOpenSwitchIsOffUntilSavedAndRefusesAnythingButOnAndOff(t *testing.T) {
	sa := newSharedAssistant(t)
	page := sa.get(assistantJobsSettingsPath)
	if !strings.Contains(page, `name="reports_open" value="1" role="switch"`) || strings.Contains(page, `aria-label="Show job reports expanded" checked`) {
		t.Fatal("the jobs tab lacks the switch, or shows it on without a stored setting")
	}
	sa.switchReportsOpen("0", "1")
	if page := sa.get(assistantJobsSettingsPath); !strings.Contains(page, `aria-label="Show job reports expanded" checked`) {
		t.Fatal("the jobs tab shows the switch off after it was switched on")
	}
	rec := sa.switchReportsOpen("0", "yes")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "data-assistant-reports-open-error") || strings.Contains(rec.Body.String(), "data-assistant-turn-changes-error") {
		t.Fatalf("a switch posted as yes answered %d without its own error", rec.Code)
	}
	if sa.s.settings.Get(assistantReportsOpenKey) != "on" {
		t.Fatal("a refused post moved the switch")
	}
	if rec := sa.post(assistantJobsSettingsPath, url.Values{"turn_changes": {"0", "1"}}); rec.Code != http.StatusSeeOther || sa.s.settings.Get(assistantReportsOpenKey) != "on" {
		t.Fatal("a post without the switch moved it")
	}
	sa.switchReportsOpen("0")
	if _, ok := sa.s.settings.Lookup(assistantReportsOpenKey); ok {
		t.Fatal("switching off stored a copy of the default")
	}
}
