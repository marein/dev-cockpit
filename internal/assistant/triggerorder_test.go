package assistant

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func triggerIDs(list []Trigger) []string {
	out := make([]string, 0, len(list))
	for _, trigger := range list {
		out = append(out, trigger.ID)
	}
	return out
}

// The newest global trigger is first until the user sorts the list. An answer,
// an edit or the end of a trigger does not move it.
func TestTheGlobalTriggersKeepTheOrderOfTheUser(t *testing.T) {
	f := newEventFixture(t)
	order := func() []string { return triggerIDs(f.reactor.ListGlobal()) }
	made := func(spec TriggerSpec) Trigger {
		f.clock.advance(time.Minute)
		return f.global(t, spec)
	}
	once := made(TriggerSpec{Event: "coder-news", Once: true, BatchSet: true})
	short := made(TriggerSpec{Event: "cron", Spec: "0 9 * * *", Timezone: "UTC", Until: time.Hour})
	last := made(TriggerSpec{Event: "coder-news", BatchSet: true})

	f.reactor.Publish(coderNews("term-a"))
	f.waitHistory(t, once.ID, 1)
	f.waitHistory(t, last.ID, 1)
	if got := order(); !slices.Equal(got, []string{last.ID, short.ID, once.ID}) {
		t.Fatalf("before a sort the order is %v", got)
	}

	f.reactor.ReorderGlobal([]string{"gone", once.ID, once.ID, last.ID})
	want := []string{once.ID, short.ID, last.ID}
	if got := order(); !slices.Equal(got, want) {
		t.Fatalf("a sort that misses one and names a stranger left %v, want %v", got, want)
	}
	f.reactor.ReorderGlobal(nil)
	f.clock.advance(2 * time.Hour)
	f.reactor.Tick()
	if got, _ := f.reactor.Get(short.ID); got.State != TriggerExpired {
		t.Fatalf("the schedule is %s", got.State)
	}
	if _, _, err := f.reactor.Edit(last.ID, "", TriggerSpec{Name: "Named", NameSet: true}); err != nil {
		t.Fatal(err)
	}
	f.reactor.Publish(coderNews("term-a"))
	f.waitHistory(t, last.ID, 2)
	if got := order(); !slices.Equal(got, want) {
		t.Fatalf("an end, an edit and an answer left %v, want %v", got, want)
	}
	if again := NewTriggerStore(GlobalOwner, f.store.triggersDir()).List(); !slices.Equal(triggerIDs(again), want) {
		t.Fatalf("a restart reads %v, want %v", triggerIDs(again), want)
	}

	fresh := made(TriggerSpec{Event: "coder-news"})
	if err := f.reactor.Remove(short.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := order(); !slices.Equal(got, []string{fresh.ID, once.ID, last.ID}) {
		t.Fatalf("a new one and a delete left %v", got)
	}
}

func TestTheTriggersOfAnAssistantStandAsBefore(t *testing.T) {
	store := NewTriggerStore("owner", t.TempDir())
	at := time.Date(2026, 9, 18, 10, 0, 0, 0, time.UTC)
	store.Save(Trigger{ID: "old", State: TriggerStanding, CreatedAt: at})
	store.Save(Trigger{ID: "new", State: TriggerStanding, CreatedAt: at.Add(time.Hour)})
	store.Save(Trigger{ID: "done", State: TriggerDone, CreatedAt: at.Add(2 * time.Hour)})
	if got := triggerIDs(store.List()); !slices.Equal(got, []string{"new", "old", "done"}) {
		t.Fatalf("the list reads %v", got)
	}
}

func TestASortOfAnUnreadableFileWritesNothing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, triggersFileName)
	if err := os.WriteFile(path, []byte(`[{"id":"one"`), 0o600); err != nil {
		t.Fatal(err)
	}
	NewTriggerStore(GlobalOwner, dir).Reorder([]string{"one"})
	if data, err := os.ReadFile(path); err == nil {
		t.Fatalf("the sort wrote %s", data)
	}
}
