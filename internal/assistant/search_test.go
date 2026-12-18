package assistant

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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
	if old.AssistantID != long.ID || old.Title != "Long" || old.Role != RoleUser {
		t.Fatalf("a hit names its thread and who spoke, got %+v", old)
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

func TestHitsFoldCaseAndCutBehindMultiByteText(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	c := Instance{Summary: Summary{ID: "44444444-4444-4444-8444-444444444444", Title: "Umlaut", CoderID: "claude"}}
	c.Messages = []Message{
		{ID: "a", Role: RoleUser, State: StateComplete, CreatedAt: time.Unix(1, 0), Content: "日本語 🎉 Grüße, ÜBER den Fluß"},
		{ID: "b", Role: RoleAssistant, State: StateComplete, CreatedAt: time.Unix(2, 0), Content: "über Search\xffbroken"},
	}
	store.Save(c)
	for _, word := range []string{"über", "Über", "ÜBER"} {
		hits, total := svc.Hits(word)
		if total != 2 || hits[1].Match != "ÜBER" || hits[1].Before != "日本語 🎉 Grüße, " || hits[1].After != " den Fluß" {
			t.Fatalf("%q: want both messages, the older cut after its multi byte text, got %d %+v", word, total, hits)
		}
	}
	for _, word := range []string{"Search", "SEARCH", "search"} {
		if hits, total := svc.Hits(word); total != 1 || hits[0].Match != "Search" {
			t.Fatalf("%q: want the one message as written, got %d %+v", word, total, hits)
		}
	}
	if hits, total := svc.Hits("fluß"); total != 1 || hits[0].Match != "Fluß" || hits[0].After != "" {
		t.Fatalf("ß matches itself, got %d %+v", total, hits)
	}
	for _, word := range []string{"\xff", "h\xffb", "🎉", "<script>", "%", "#", `"'`} {
		svc.Hits(word)
	}
}

func TestHitsReadMarkdownAsItsWordsAndSkipDeletedAssistants(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	c := Instance{Summary: Summary{ID: "55555555-5555-4555-8555-555555555555", Title: "Markup", CoderID: "claude"}}
	c.Messages = []Message{
		{ID: "md", Role: RoleAssistant, State: StateComplete, CreatedAt: time.Unix(1, 0), Content: "## Done\n\nThe **needle** sits in `main.go`, see [the docs](https://example.com/needle)."},
	}
	c.Messages = append(c.Messages, Message{ID: "typed", Role: RoleUser, State: StateComplete, CreatedAt: time.Unix(0, 0), Content: "is the **needle** in <form>?"})
	store.Save(c)
	hits, _ := svc.Hits("needle")
	if len(hits) != 2 || hits[1].Before != "is the **" || hits[1].After != "** in <form>?" {
		t.Fatalf("the user's message is cut as typed, got %+v", hits)
	}
	if len(hits) != 2 || hits[0].Before != "Done The " || hits[0].After != " sits in main.go, see the docs." {
		t.Fatalf("want the rendered words around the match, got %+v", hits)
	}
	if hits, _ := svc.Hits("example.com"); len(hits) != 1 || hits[0].Match != "example.com" || !strings.Contains(hits[0].Before, "(https://") {
		t.Fatalf("a word only the markup holds is cut from the source, got %+v", hits)
	}
	if err := store.Delete(c.ID); err != nil {
		t.Fatal(err)
	}
	if hits, total := svc.Hits("needle"); total != 0 || len(hits) != 0 {
		t.Fatalf("a deleted assistant still answers: %+v", hits)
	}
}

func TestHitsFindAnAssistantByItsName(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	last := time.Date(2026, 3, 4, 9, 0, 0, 0, time.UTC)
	renamed := Instance{Summary: Summary{ID: "66666666-6666-4666-8666-666666666666", Title: "Release Plan", CoderID: "claude", LastMessageAt: last}}
	renamed.Messages = []Message{{ID: "m", Role: RoleUser, State: StateComplete, CreatedAt: last, Content: "nothing here"}}
	both := Instance{Summary: Summary{ID: "77777777-7777-4777-8777-777777777777", Title: "Deploy", CoderID: "claude", LastMessageAt: last.Add(time.Hour)}}
	both.Messages = []Message{{ID: "d", Role: RoleAssistant, State: StateComplete, CreatedAt: last.Add(time.Hour), Content: "deploy is done"}}
	store.Save(renamed)
	store.Save(both)

	hits, total := svc.Hits("PLAN")
	if total != 1 || len(hits) != 1 {
		t.Fatalf("want the renamed assistant once, got %d: %+v", total, hits)
	}
	if h := hits[0]; h.AssistantID != renamed.ID || h.MessageID != "" || h.Before != "Release " || h.Match != "Plan" || h.After != "" || !h.CreatedAt.Equal(last) {
		t.Fatalf("a name's hit carries no message, the name cut as written, the last message's time, got %+v", h)
	}

	hits, total = svc.Hits("deploy")
	if total != 2 || hits[0].AssistantID != both.ID || hits[1].AssistantID != both.ID {
		t.Fatalf("want the name and the message of one assistant, got %d: %+v", total, hits)
	}
	if hits[0].MessageID != "" || hits[1].MessageID != "d" {
		t.Fatalf("want one name hit and one message hit, got %q and %q", hits[0].MessageID, hits[1].MessageID)
	}
}

func BenchmarkHits(b *testing.B) {
	dir := b.TempDir()
	store := NewStore(dir)
	svc := newService(store, NewRunStore(dir), fakeCoders{}, &fakeWorkdirs{root: filepath.Join(dir, "projects")})
	body := strings.Repeat("the cockpit runs a **coder** in `tmux`, see [docs](https://example.com) and ", 8)
	for a := range 45 {
		c := Instance{Summary: Summary{ID: fmt.Sprintf("%08d-0000-4000-8000-000000000000", a), Title: fmt.Sprintf("Thread %d", a), CoderID: "claude"}}
		for i := range 300 {
			c.Messages = append(c.Messages, Message{ID: fmt.Sprintf("m%d", i), Role: RoleAssistant, State: StateComplete, Content: body, CreatedAt: time.Unix(int64(a*1000+i), 0)})
		}
		store.Save(c)
	}
	for _, word := range []string{"xylophone", "the", "e"} {
		b.Run(word, func(b *testing.B) {
			for b.Loop() {
				svc.Hits(word)
			}
		})
	}
}
