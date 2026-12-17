package web

import (
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
)

// Every report a job closed with carries the plugins' report slot wherever
// the owner's chat renders it: the page, the one message a live report pulls,
// a batch of messages loaded later and the editor's tab. No other message
// carries it, and a guest's link renders none of it.
func TestTheReportSlotStandsUnderTheOwnersJobReportsAlone(t *testing.T) {
	sa := newSharedAssistant(t)
	store := assistant.NewStore(sa.s.cfg.StateDir)
	inst, _ := store.Load(sa.id)
	check := func(id, verdict, project string) assistant.Message {
		return assistant.Message{ID: id, Role: assistant.RoleCockpit, State: assistant.StateComplete, CreatedAt: time.Now(), Content: "The job ended " + verdict + ".",
			Note: &assistant.Note{Source: assistant.NoteCheck, Headline: strings.ToUpper(verdict) + ": job", Verdict: verdict, Terminal: "t-" + verdict, Name: "job", Project: project}}
	}
	compose := check("c-done", "done", "shop")
	compose.Note.Source = assistant.NoteCompose
	inst.Messages = append(inst.Messages, check("r-done", "done", `shop"<x`), check("r-blocked", "blocked", "shop"), check("r-expired", "expired", "blog"), check("r-working", "working", "shop"), compose)
	store.Save(inst)

	slot := func(id, verdict, project string) string {
		return `<div data-report-assistant="` + sa.id + `" data-report-message="` + id + `" data-report-terminal="t-` + verdict + `" data-report-project="` + project + `" data-report-verdict="` + verdict + `">`
	}
	reports := []string{slot("r-done", "done", "shop&#34;&lt;x"), slot("r-blocked", "blocked", "shop"), slot("r-expired", "expired", "blog")}
	for name, path := range map[string]string{
		"the page":             "/assistants/" + sa.id,
		"the batch of earlier": "/assistants/" + sa.id + "/messages",
		"the editor's tab":     "/assistants/" + sa.id + "/tab",
	} {
		out := sa.get(path)
		for _, want := range reports {
			if !strings.Contains(out, want) {
				t.Fatalf("%s lacks %s", name, want)
			}
		}
		if n := strings.Count(out, "data-report-message="); n != len(reports) {
			t.Fatalf("%s carries %d report slots, want %d", name, n, len(reports))
		}
		if n := strings.Count(out, `data-region="slot-assistant-report"`); n != len(reports) {
			t.Fatalf("%s carries %d live regions of the slot, want %d", name, n, len(reports))
		}
	}
	if out := sa.get("/assistants/" + sa.id + "/messages/r-blocked"); !strings.Contains(out, reports[1]) {
		t.Fatalf("the live report lacks its slot: %s", out)
	}
	for _, id := range []string{"m1", "m2", "r-working", "c-done"} {
		if out := sa.get("/assistants/" + sa.id + "/messages/" + id); strings.Contains(out, "data-report-") || strings.Contains(out, "slot-assistant-report") {
			t.Fatalf("%s is no report and carries the slot: %s", id, out)
		}
	}

	base := sa.link(t, []string{"shop"}, sa.id)
	for name, path := range map[string]string{
		"the guest's page":             base + "/assistants/" + sa.id,
		"the guest's batch of earlier": base + "/assistants/" + sa.id + "/messages",
	} {
		rec := sa.guest(path)
		out := rec.Body.String()
		if rec.Code != 200 || !strings.Contains(out, `data-message-id="r-done"`) {
			t.Fatalf("%s answered %d without the report", name, rec.Code)
		}
		if strings.Contains(out, "data-report-") || strings.Contains(out, "slot-assistant-report") {
			t.Fatalf("%s carries the report slot", name)
		}
	}
	sa.notFound(t, "the slot's region", base+"/plugin-regions/slot-assistant-report")
}
