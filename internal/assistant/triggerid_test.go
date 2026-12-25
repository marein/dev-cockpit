package assistant

import "testing"

func TestANewTriggerHasAUUIDWhoeverItBelongsTo(t *testing.T) {
	f := newEventFixture(t)
	f.create(t)
	for name, trigger := range map[string]Trigger{
		"an assistant's": f.trigger(t, TriggerSpec{Event: "coder-news", Task: "x"}),
		"a global":       f.global(t, TriggerSpec{Event: "coder-news"}),
	} {
		if !regexpUUID.MatchString(trigger.ID) {
			t.Errorf("%s trigger has the id %q, want a UUID", name, trigger.ID)
		}
	}
}

func TestAStoredTriggerKeepsItsShortId(t *testing.T) {
	const id = "8376889dfe7bd5d0"
	f := newEventFixture(t)
	f.create(t)
	f.oldRelease(t, []map[string]any{{
		"id": id, "name": "old", "source": EventCoder, "kind": CoderKindNews, "task": "NOTE", "batchSeconds": 30,
		"state": TriggerStanding, "createdAt": f.clock.now(), "updatedAt": f.clock.now(),
	}}, nil)
	f = f.restart(t)
	fresh := f.trigger(t, TriggerSpec{Event: "job-done", Task: "x"})

	f.reactor.Publish(coderNews("term-a"))
	f = f.restart(t)
	if held, ok := f.reactor.Get(id); !ok || held.Held() != 1 {
		t.Fatalf("after the restart the stored trigger stands as %+v, %v", held, ok)
	}
	if edited, changed := f.edit(t, id, TriggerSpec{Task: "say so"}); edited.ID != id || edited.Task != "say so" || changed != "task" {
		t.Errorf("the edit left %q on %q and changed %q", edited.Task, edited.ID, changed)
	}
	f.clock.advance(DefaultTriggerBatch)
	f.reactor.Tick()
	if answer := f.waitPushed(t, 1); answer.State != StateComplete || answer.Origin.Trigger != id {
		t.Errorf("the reaction pushed %+v with the origin %+v", answer, answer.Origin)
	}
	if after, _ := f.reactor.Get(id); after.Fired != 1 || !after.Answered() {
		t.Errorf("the trigger is left as %+v", after)
	}

	list := f.reactor.List()
	if len(list) != 2 || list[0].ID != id && list[1].ID != id {
		t.Errorf("the list holds %+v", list)
	}
	if err := f.reactor.Remove(id, f.owner.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.reactor.Get(id); ok {
		t.Error("the deleted trigger stands")
	}
	if _, ok := f.reactor.Get(fresh.ID); !ok {
		t.Error("the delete took the other trigger")
	}
}
