package assistant

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

func pinThread(t *testing.T) (*Service, *Store, Instance) {
	t.Helper()
	svc, store, _ := newTestService(t, &fakeRunner{})
	c, err := svc.create("claude")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	at := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	c.Messages = []Message{
		{ID: "user0001", Role: RoleUser, Content: "Which database?", State: StateComplete, CreatedAt: at},
		{ID: "answer01", Role: RoleAssistant, Content: "Postgres.", State: StateComplete, CreatedAt: at},
		{ID: "report01", Role: RoleCockpit, Content: "", State: StateComplete, Note: &Note{Source: NoteCheck, Headline: "DONE: build", Verdict: "done"}, CreatedAt: at},
		{ID: "auto0001", Role: RoleAssistant, Content: "The nightly run passed.", State: StateComplete, Auto: true, Origin: &Note{Source: NoteEvent, Headline: "Nightly"}, CreatedAt: at},
		{ID: "compact1", Role: RoleCockpit, State: StateComplete, Compact: &Compaction{Outcome: CompactApplied}, CreatedAt: at},
		{ID: "failed01", Role: RoleAssistant, State: StateFailed, Error: "The coder could not answer.", CreatedAt: at},
		{ID: "stopped1", Role: RoleAssistant, Content: "Half an answer", State: StateCancelled, CreatedAt: at},
		{ID: "running1", Role: RoleAssistant, Content: "Still", State: StateStreaming, CreatedAt: at},
	}
	store.Save(c)
	return svc, store, c
}

func pinnedIDs(p Pins) []string {
	ids := make([]string, 0, len(p.Pins))
	for _, pin := range p.Pins {
		ids = append(ids, pin.Message)
	}
	return ids
}

func TestEveryKindOfMessageIsPinnedNewestFirstAndOneWithoutAnythingIsRefused(t *testing.T) {
	svc, _, c := pinThread(t)
	for _, id := range []string{"user0001", "answer01", "report01", "auto0001", "stopped1"} {
		if _, err := svc.SetPin(c.ID, id, true); err != nil {
			t.Fatalf("pin %s: %v", id, err)
		}
	}
	for _, id := range []string{"compact1", "failed01", "running1", "nothere1"} {
		if _, err := svc.SetPin(c.ID, id, true); err == nil {
			t.Fatalf("want the pin of %s refused", id)
		}
	}
	got := svc.Pins(c)
	if fmt.Sprint(pinnedIDs(got)) != "[stopped1 auto0001 report01 answer01 user0001]" || got.Rev != 5 || got.Assistant != c.ID {
		t.Fatalf("want five pins newest first at revision five, got %+v", got)
	}
}

func TestSettingAPinToWhatItIsWritesNothingAndTakingItAwayCountsOn(t *testing.T) {
	svc, _, c := pinThread(t)
	frames := collectFrames(svc, c.ID)
	if _, err := svc.SetPin(c.ID, "answer01", true); err != nil {
		t.Fatalf("pin: %v", err)
	}
	again, err := svc.SetPin(c.ID, "answer01", true)
	if err != nil || again.Rev != 1 || !again.Pinned("answer01") {
		t.Fatalf("want a second pin to change nothing, got %+v, %v", again, err)
	}
	off, err := svc.SetPin(c.ID, "answer01", false)
	if err != nil || off.Rev != 2 || off.Pinned("answer01") {
		t.Fatalf("want the pin taken away at revision two, got %+v, %v", off, err)
	}
	gone, err := svc.SetPin(c.ID, "nothere1", false)
	if err != nil || gone.Rev != 2 {
		t.Fatalf("want taking the pin of a message that left to answer the pins unchanged, got %+v, %v", gone, err)
	}
	got := frames.stop()
	if len(got) != 2 || got[0].Kind != FramePins || got[0].Pins.Rev != 1 || got[1].Pins.Rev != 2 || got[1].Pins.Assistant != c.ID {
		t.Fatalf("want one pins frame per write, got %+v", got)
	}
}

func TestAPinOfAMessageThatLeftIsDroppedWithoutAnError(t *testing.T) {
	svc, store, c := pinThread(t)
	for _, id := range []string{"user0001", "answer01"} {
		if _, err := svc.SetPin(c.ID, id, true); err != nil {
			t.Fatalf("pin %s: %v", id, err)
		}
	}
	c, _ = store.Load(c.ID)
	c.Messages = c.Messages[:1]
	store.Save(c)
	if got := pinnedIDs(svc.Pins(c)); fmt.Sprint(got) != "[user0001]" {
		t.Fatalf("want the pin of the answer that left dropped, got %v", got)
	}
	p, err := svc.SetPin(c.ID, "user0001", false)
	if err != nil || len(p.Pins) != 0 {
		t.Fatalf("want the next write to keep nothing of it, got %+v, %v", p, err)
	}
}

func TestPinsOutliveAServiceAndLeaveWithTheAssistant(t *testing.T) {
	dir := t.TempDir()
	svc, store, _, _ := newTestServiceIn(t, dir, &fakeRunner{})
	c, err := svc.create("claude")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	c.Messages = []Message{{ID: "answer01", Role: RoleAssistant, Content: "Postgres.", State: StateComplete}}
	store.Save(c)
	if _, err := svc.SetPin(c.ID, "answer01", true); err != nil {
		t.Fatalf("pin: %v", err)
	}
	next, _, _, _ := newTestServiceIn(t, dir, &fakeRunner{})
	loaded, err := next.Get(c.ID)
	if err != nil || !next.Pins(loaded).Pinned("answer01") {
		t.Fatalf("want the pin read by the next server, got %v", err)
	}
	if err := next.Delete(c.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := os.Stat(store.pinsPath(c.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("want the pins gone with the assistant, got %v", err)
	}
	if _, err := next.SetPin(c.ID, "answer01", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want a pin into a deleted assistant refused, got %v", err)
	}
	if _, err := os.Stat(store.InstanceDir(c.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("want no directory made for a deleted assistant, got %v", err)
	}
}

func TestPinsStopAtTheirBound(t *testing.T) {
	svc, store, c := pinThread(t)
	c.Messages = nil
	for i := range MaxPins + 1 {
		c.Messages = append(c.Messages, Message{ID: fmt.Sprintf("m%07d", i), Role: RoleUser, Content: "x", State: StateComplete})
	}
	store.Save(c)
	for i := range MaxPins {
		if _, err := svc.SetPin(c.ID, fmt.Sprintf("m%07d", i), true); err != nil {
			t.Fatalf("pin %d: %v", i, err)
		}
	}
	if _, err := svc.SetPin(c.ID, fmt.Sprintf("m%07d", MaxPins), true); err == nil {
		t.Fatal("want a pin past the bound refused")
	}
}
