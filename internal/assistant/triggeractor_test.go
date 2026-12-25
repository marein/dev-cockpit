package assistant

import (
	"os"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/approval"
)

func TestWhatAGlobalTriggerStartedEndsInItsHistory(t *testing.T) {
	f := newEventFixture(t)
	var rung []string
	f.svc.OnTriggerAnswer(func(trigger, entry string) { rung = append(rung, trigger+" "+entry) })
	var events []CockpitEvent
	f.reactor.OnPublish(func(ev CockpitEvent, _ bool) { events = append(events, ev) })
	bystander := f.create(t)
	trigger := f.global(t, TriggerSpec{Event: "cron", Spec: "0 11 * * *", Timezone: "UTC"})

	run := ComposeReport{Owner: trigger.ID, Run: "run1", Project: "shop", Action: "Compose up", Failed: true, Reason: "exit 1"}
	id := f.svc.RecordCompose(run)
	if id == "" || f.svc.RecordCompose(run) != id {
		t.Fatalf("the end of the run was kept as %q, a second report as another", id)
	}
	approved := f.svc.RecordApproval(ApprovalReport{ID: "a1", Owner: trigger.ID, What: "Delete project shop", Outcome: approval.Outcome{Verdict: approval.Done, Text: "gone", Quiet: true}})
	declined := f.svc.RecordApproval(ApprovalReport{ID: "a2", Owner: trigger.ID, What: "Compose down on shop", Outcome: approval.Outcome{Verdict: approval.Declined, Text: "the approval expired unanswered"}, Event: ComposeApprovalEvent})

	kept := f.reactor.History(trigger.ID)
	if len(kept) != 3 || kept[0].Note.Headline != "Compose failed: Compose up on shop" || kept[1].Note.Headline != "Approved: Delete project shop" ||
		!strings.Contains(kept[2].Content, "expired") || !kept[2].IsNote() {
		t.Fatalf("the history holds %+v", kept)
	}
	if want := []string{trigger.ID + " " + id, trigger.ID + " " + declined}; strings.Join(rung, ",") != strings.Join(want, ",") {
		t.Errorf("rang %v, want %v and no word about the user's own click %s", rung, want, approved)
	}
	if len(events) != 3 || events[0].Kind != ComposeKindFailed || events[0].Owner != trigger.ID || events[2].Kind != ComposeKindDeclined {
		t.Errorf("the ends were published as %+v", events)
	}
	if c, _ := f.svc.Get(bystander.ID); len(c.Messages) != 0 {
		t.Error("an assistant's thread took a note of a trigger")
	}

	if err := f.reactor.Remove(trigger.ID, ""); err != nil {
		t.Fatal(err)
	}
	if id := f.svc.RecordCompose(ComposeReport{Owner: trigger.ID, Run: "run2"}); id != "" {
		t.Error("the end of a run of a deleted trigger was kept")
	}
	if _, err := os.Stat(f.store.TriggerDir(trigger.ID)); err == nil {
		t.Error("a late end brought the directory of a deleted trigger back")
	}
}

func TestOnlyAGlobalTriggerIsAnIdentity(t *testing.T) {
	f := newEventFixture(t)
	mine := f.create(t)
	own, err := f.reactor.Add(TriggerSpec{Owner: mine.ID, Event: "job-done", Task: "x"})
	if err != nil {
		t.Fatal(err)
	}
	trigger := f.global(t, TriggerSpec{Event: "coder-news"})
	other := f.global(t, TriggerSpec{Event: "coder-news"})
	for _, id := range []string{"", mine.ID, own.ID, GlobalOwner, "../" + trigger.ID} {
		if _, ok := f.reactor.Global(id); ok {
			t.Errorf("%q passes for a global trigger", id)
		}
	}
	if _, ok := f.reactor.Global(trigger.ID); !ok {
		t.Error("a global trigger does not pass for one")
	}

	_, _, err = f.reactor.Edit(own.ID, trigger.ID, TriggerSpec{Task: "y"})
	if err == nil || !strings.Contains(err.Error(), "assistant-send-prompt") {
		t.Errorf("the change of an assistant's trigger answered %v", err)
	}
	if err := f.reactor.Remove(own.ID, trigger.ID); err == nil || !strings.Contains(err.Error(), "removes only global ones") {
		t.Errorf("the removal of an assistant's trigger answered %v", err)
	}
	if _, _, err := f.reactor.Edit(other.ID, trigger.ID, TriggerSpec{Task: "y"}); err != nil {
		t.Errorf("the change of another global trigger: %v", err)
	}
	if err := f.reactor.Remove(trigger.ID, trigger.ID); err != nil {
		t.Errorf("the removal of itself: %v", err)
	}
}
