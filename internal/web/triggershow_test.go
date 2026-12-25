package web

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/notify"
)

func TestTriggerShowReadsTheHistoryAndMarksNothing(t *testing.T) {
	ts := globalTriggerServer(t)
	id := ts.global(t, "shared", nil)
	long := strings.Repeat("a", assistant.TranscriptMessageRunes+100)
	note := assistant.Message{ID: "note", Role: assistant.RoleCockpit, State: assistant.StateComplete, Content: "It exited with 1.",
		CreatedAt: time.Now(), Note: &assistant.Note{Source: assistant.NoteCompose, Headline: "Compose failed: up"}}
	broke := keptAnswer("broke", "")
	broke.State, broke.Error = assistant.StateFailed, "claude takes no such model."
	kept := []assistant.Message{keptAnswer("first", "The first one."), keptAnswer("long", long)}
	for i := range assistant.TranscriptEntriesShown {
		kept = append(kept, keptAnswer(fmt.Sprintf("m%d", i), "x"))
	}
	ts.keep(t, id, append(kept, note, broke)...)
	ts.s.notifier.AddResolved(notify.TriggerTarget(id), notify.TargetInfo{Title: "Global trigger fired."})

	show := func(as, query string) (map[string]any, []map[string]any) {
		t.Helper()
		code, answer := ts.call(t, as, nil, GlobalTriggerURL(id, "")+query)
		if code != http.StatusOK {
			t.Fatalf("trigger-show of %q answered %d %v", as, code, answer)
		}
		var messages []map[string]any
		for _, m := range answer["messages"].([]any) {
			messages = append(messages, m.(map[string]any))
		}
		return answer, messages
	}
	total := float64(len(kept) + 2)
	for _, as := range []string{assistantA, assistantB, id, addGlobalTrigger(t, ts.s, "Another").ID, ""} {
		answer, messages := show(as, "")
		if len(messages) != assistant.TranscriptEntriesShown || answer["messageCount"] != total || answer["dropped"] != total-assistant.TranscriptEntriesShown {
			t.Errorf("%q reads %d entries, %v dropped of %v", as, len(messages), answer["dropped"], answer["messageCount"])
		}
		if row := answer["trigger"].(map[string]any); row["id"] != id || row["name"] != "shared" || row["coder"] != "claude" {
			t.Errorf("%q reads the trigger %v", as, row)
		}
	}
	_, messages := show(assistantA, "?entries=2")
	if m := messages[0]; m["note"] != true || m["headline"] != "Compose failed: up" || m["content"] != "It exited with 1." {
		t.Errorf("the note reads %v", m)
	}
	if m := messages[1]; m["note"] != false || m["state"] != "failed" || m["error"] != broke.Error || m["headline"] != "Job done: a" || m["createdAt"] == "" {
		t.Errorf("the failed answer reads %v", m)
	}
	for word, want := range map[string]int{"NO SUCH MODEL": 1, "compose failed": 1, "first one": 1, "job done": len(kept) + 1, "shared": 0} {
		if _, messages := show(assistantA, "?entries=100&contains="+strings.ReplaceAll(word, " ", "+")); len(messages) != want {
			t.Errorf("%q is in %d entries, want %d", word, len(messages), want)
		}
	}
	if _, messages := show(assistantA, "?contains=aaa"); !strings.Contains(messages[0]["content"].(string), "use --full") {
		t.Errorf("a long answer arrives as %v", messages[0]["content"])
	}
	if _, messages := show(assistantA, "?contains=aaa&full=1"); messages[0]["content"] != long {
		t.Error("full does not lift the cut")
	}

	if n := ts.s.notifier.UnreadCount(); n != 1 {
		t.Errorf("%d news are unread after the reading", n)
	}
	if names := ts.s.triggerRecent.Names(); len(names) != 0 {
		t.Errorf("the reading left %v as looked at last", names)
	}
}

func TestTriggerShowNamesWhereAnotherTriggersAnswersAre(t *testing.T) {
	ts := globalTriggerServer(t)
	_, own := ts.call(t, assistantA, newForm("own", nil), "")
	for id, want := range map[string]string{
		own["id"].(string): "That trigger belongs to an assistant. Its answers land in that assistant's thread, read them there: assistant-show " + assistantA + ".",
		"nobody":           "There is no trigger with that id, trigger-list --global lists the global ones.",
		assistantA:         "There is no trigger with that id, trigger-list --global lists the global ones.",
	} {
		code, answer := ts.call(t, assistantB, nil, GlobalTriggerURL(id, ""))
		if code != http.StatusNotFound || answer["error"] != want {
			t.Errorf("%q answered %d %v", id, code, answer)
		}
	}
}
