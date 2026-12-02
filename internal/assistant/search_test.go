package assistant

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The search across the assistants reads every message of every thread by
// the rule `assistant-show --contains` reads one thread by: the body and the
// headline of a note, case insensitively, a match older than any window
// included. Each hit names its thread, how many messages follow it and the
// words around the match, the match apart, newest first.
func TestHitsSearchEveryThreadNewestFirst(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	at := func(i int) time.Time { return time.Date(2026, 3, 4, 9, i, 0, 0, time.UTC) }
	long := Instance{Summary: Summary{ID: "11111111-1111-4111-8111-111111111111", Title: "Long", CoderID: "claude"}}
	long.Messages = append(long.Messages, Message{
		ID: "old", Role: RoleUser, State: StateComplete, CreatedAt: at(0),
		Content: strings.Repeat("word ", 20) + "the\nRelease  notes are wrong " + strings.Repeat("tail ", 40),
	})
	for i := 1; i <= 30; i++ {
		long.Messages = append(long.Messages, Message{ID: fmt.Sprintf("m%d", i), Role: RoleAssistant, State: StateComplete, Content: "nothing", CreatedAt: at(i)})
	}
	other := Instance{Summary: Summary{ID: "22222222-2222-4222-8222-222222222222", Title: "Other", CoderID: "claude"}}
	other.Messages = []Message{
		{ID: "note", Role: RoleCockpit, State: StateComplete, CreatedAt: at(40), Note: &Note{Source: NoteCheck, Headline: "Job done: release-task"}, Content: "green"},
		{ID: "last", Role: RoleAssistant, State: StateComplete, CreatedAt: at(41), Content: "Release"},
	}
	store.Save(long)
	store.Save(other)

	hits, total := svc.Hits("  rElEaSe ")
	if total != 3 || len(hits) != 3 {
		t.Fatalf("want three hits over both threads, got %d of %d: %+v", len(hits), total, hits)
	}
	if hits[0].MessageID != "last" || hits[1].MessageID != "note" || hits[2].MessageID != "old" {
		t.Fatalf("the newest hit comes first, got %q %q %q", hits[0].MessageID, hits[1].MessageID, hits[2].MessageID)
	}
	if !hits[1].Note || hits[1].Match != "release" || hits[1].After != "-task" {
		t.Fatalf("a headline hit is a note's and cut out of the headline, got %+v", hits[1])
	}
	old := hits[2]
	if old.AssistantID != long.ID || old.Title != "Long" || old.Later != 30 || old.Role != RoleUser {
		t.Fatalf("a hit names its thread and the messages after it, got %+v", old)
	}
	if old.Match != "Release" || !strings.HasPrefix(old.Before, "…") || !strings.HasSuffix(old.Before, "word the ") {
		t.Fatalf("the match keeps how it was written, the words before it on one line, got %q %q", old.Before, old.Match)
	}
	if !strings.HasPrefix(old.After, " notes are wrong tail") || !strings.HasSuffix(old.After, "…") || strings.Contains(old.After, "  ") {
		t.Fatalf("the words after it fold onto one line and say they were cut, got %q", old.After)
	}
	if hits[0].Before != "" || hits[0].After != "" {
		t.Fatalf("a message that is the word alone has nothing around it, got %+v", hits[0])
	}

	if none, total := svc.Hits("   "); none != nil || total != 0 {
		t.Fatalf("an empty word finds nothing, got %d", total)
	}
}

// A word in a thousand messages answers the newest MaxSearchHits of them and
// says how many there are, the search stays bounded however much it finds.
func TestHitsAreBounded(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	c := Instance{Summary: Summary{ID: "33333333-3333-4333-8333-333333333333", Title: "Busy", CoderID: "claude"}}
	for i := range MaxSearchHits + 7 {
		c.Messages = append(c.Messages, Message{ID: fmt.Sprintf("m%d", i), Role: RoleAssistant, State: StateComplete, Content: "ünïcode Straße", CreatedAt: time.Unix(int64(i), 0)})
	}
	store.Save(c)
	hits, total := svc.Hits("STRASSE")
	if total != 0 || len(hits) != 0 {
		t.Fatalf("the match is a plain lowered compare, no folding, got %d", total)
	}
	hits, total = svc.Hits("straße")
	if total != MaxSearchHits+7 || len(hits) != MaxSearchHits {
		t.Fatalf("want %d of %d, got %d of %d", MaxSearchHits, MaxSearchHits+7, len(hits), total)
	}
	if hits[0].MessageID != fmt.Sprintf("m%d", MaxSearchHits+6) || hits[0].Before != "ünïcode " || hits[0].Match != "Straße" {
		t.Fatalf("the newest hit leads and multi byte runes cut where they stand, got %+v", hits[0])
	}
}
