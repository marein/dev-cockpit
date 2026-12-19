package assistant

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/marein/dev-cockpit/internal/markdown"
)

// shown writes a hit's text with its marks in brackets.
func shown(parts []Part) string {
	var b strings.Builder
	for _, part := range parts {
		if part.Mark {
			b.WriteString("[" + part.Text + "]")
		} else {
			b.WriteString(part.Text)
		}
	}
	return b.String()
}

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
	if got := shown(hits[1].Parts); !hits[1].Note || got != "Job done: [release]-task green" {
		t.Fatalf("a note's headline reads before its body, got %q", got)
	}
	old := hits[2]
	if old.AssistantID != long.ID || old.Title != "Long" || old.Role != RoleUser {
		t.Fatalf("a hit names its assistant and who spoke, got %+v", old)
	}
	got := shown(old.Parts)
	if !strings.HasPrefix(got, "…word") || !strings.Contains(got, "word the [Release] notes are wrong tail") || !strings.HasSuffix(got, "…") || strings.Contains(got, "  ") {
		t.Fatalf("the word keeps its case, the text around it folds onto one line with … where it was cut, got %q", got)
	}
	if got := shown(hits[0].Parts); got != "[Release]" {
		t.Fatalf("a message that is the word alone has nothing around it, got %q", got)
	}

	if none, total := svc.Hits("   "); none != nil || total != 0 {
		t.Fatalf("blanks find nothing, got %d", total)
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
		t.Fatalf("case is lowered per letter, SS does not find ß, got %d", total)
	}
	hits, total = svc.Hits("straße")
	if total != MaxSearchHits+7 || len(hits) != MaxSearchHits {
		t.Fatalf("want %d of %d, got %d of %d", MaxSearchHits, MaxSearchHits+7, len(hits), total)
	}
	if got := shown(hits[0].Parts); hits[0].MessageID != fmt.Sprintf("m%d", MaxSearchHits+6) || got != "ünïcode [Straße]" {
		t.Fatalf("the newest hit leads and the mark stands on the multi byte word, got %+v", hits[0])
	}
}

func TestHitsIgnoreCaseAndMarkAfterMultiByteText(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	c := Instance{Summary: Summary{ID: "44444444-4444-4444-8444-444444444444", Title: "Umlaut", CoderID: "claude"}}
	c.Messages = []Message{
		{ID: "a", Role: RoleUser, State: StateComplete, CreatedAt: time.Unix(1, 0), Content: "日本語 🎉 Grüße, ÜBER den Fluß"},
		{ID: "b", Role: RoleAssistant, State: StateComplete, CreatedAt: time.Unix(2, 0), Content: "über Search\xffbroken"},
	}
	store.Save(c)
	for _, word := range []string{"über", "Über", "ÜBER"} {
		hits, total := svc.Hits(word)
		if total != 2 || shown(hits[1].Parts) != "日本語 🎉 Grüße, [ÜBER] den Fluß" {
			t.Fatalf("%q: want both messages, the older marked after its multi byte text, got %d %+v", word, total, hits)
		}
	}
	for _, word := range []string{"Search", "SEARCH", "search"} {
		if hits, total := svc.Hits(word); total != 1 || !strings.HasPrefix(shown(hits[0].Parts), "über [Search]") {
			t.Fatalf("%q: want the one message as written, got %d %+v", word, total, hits)
		}
	}
	for _, word := range []string{"fluß", "FLUß", "GRÜßE"} {
		if hits, total := svc.Hits(word); total != 1 || !strings.Contains(shown(hits[0].Parts), "]") {
			t.Fatalf("%q: ß matches itself, got %d %+v", word, total, hits)
		}
	}
	if hits, _ := svc.Hits("grüße fluß"); len(hits) != 1 || shown(hits[0].Parts) != "日本語 🎉 [Grüße], ÜBER den [Fluß]" {
		t.Fatalf("both words are marked, got %+v", hits)
	}
	if _, total := svc.Hits("grüsse"); total != 0 {
		t.Fatalf("ss is not ß, got %d", total)
	}
	c.Messages = append(c.Messages, Message{ID: "c", Role: RoleUser, State: StateComplete, CreatedAt: time.Unix(3, 0), Content: "\u212a und İstanbul"})
	store.Save(c)
	if hits, _ := svc.Hits("istanbul k"); len(hits) != 1 || shown(hits[0].Parts) != "[\u212a] und [İstanbul]" {
		t.Fatalf("Go lowers rune for rune, so marks stand where the words do, got %+v", hits)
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
	if len(hits) != 2 || shown(hits[1].Parts) != "is the **[needle]** in <form>?" {
		t.Fatalf("the user's message is cut as typed, got %+v", hits)
	}
	if len(hits) != 2 || shown(hits[0].Parts) != "Done The [needle] sits in main.go, see the docs." {
		t.Fatalf("want the rendered words around the match, got %+v", hits)
	}
	if hits, _ := svc.Hits("example.com"); len(hits) != 1 || !strings.Contains(shown(hits[0].Parts), "(https://[example.com]/needle)") {
		t.Fatalf("a word only the markup holds is cut from the source, got %+v", hits)
	}
	if hits, _ := svc.Hits("docs needle"); len(hits) != 1 || shown(hits[0].Parts) != "Done The [needle] sits in main.go, see the [docs]." {
		t.Fatalf("words that all stand in the rendered text are marked there, got %+v", hits)
	}
	if err := store.Delete(c.ID); err != nil {
		t.Fatal(err)
	}
	if hits, total := svc.Hits("needle"); total != 0 || len(hits) != 0 {
		t.Fatalf("a deleted assistant still answers: %+v", hits)
	}
}

func TestHitsMatchEveryWordInAnyOrder(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	at := func(i int) time.Time { return time.Date(2026, 3, 4, 9, i, 0, 0, time.UTC) }
	notes := Instance{Summary: Summary{ID: "99999999-9999-4999-8999-999999999999", Title: "Release notes v1.4", CoderID: "claude"}}
	notes.Messages = []Message{
		{ID: "apart", Role: RoleUser, State: StateComplete, CreatedAt: at(1), Content: "alpha " + strings.Repeat("filler ", 60) + "omega"},
	}
	plan := Instance{Summary: Summary{ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Title: "Notes on the RELEASE plan", CoderID: "claude"}}
	plan.Messages = []Message{
		{ID: "order", Role: RoleUser, State: StateComplete, CreatedAt: at(2), Content: "the notes for the next release"},
		{ID: "phrase", Role: RoleAssistant, State: StateComplete, CreatedAt: at(3), Content: "Release notes are out"},
		{ID: "one", Role: RoleUser, State: StateComplete, CreatedAt: at(4), Content: "release only"},
		{ID: "split", Role: RoleCockpit, State: StateComplete, CreatedAt: at(5), Note: &Note{Source: NoteCheck, Headline: "Job done: codex"}, Content: "the release is out"},
	}
	store.Save(notes)
	store.Save(plan)

	for _, query := range []string{"notes release", "release notes", "RELEASE   Notes", "otes eleas"} {
		hits, total := svc.Hits(query)
		if total != 2 || len(hits) != 2 {
			t.Fatalf("%q: want two messages and no name, got %d: %+v", query, total, hits)
		}
		if hits[0].MessageID != "phrase" || hits[1].MessageID != "order" {
			t.Fatalf("%q: messages come newest first, got %q then %q", query, hits[0].MessageID, hits[1].MessageID)
		}
	}
	hits, _ := svc.Hits("notes release")
	for i, want := range []string{"[Release] [notes] are out", "the [notes] for the next [release]"} {
		if got := shown(hits[i].Parts); got != want {
			t.Fatalf("every word is marked where it first stands, want %q, got %q", want, got)
		}
	}
	if _, total := svc.Hits("v1.4"); total != 0 {
		t.Fatalf("a word of a name alone finds nothing, the list filter covers the names, got %d", total)
	}
	if hits, _ := svc.Hits("release notes are"); len(hits) != 1 || shown(hits[0].Parts) != "[Release] [notes] [are] out" {
		t.Fatalf("a phrase still finds itself, got %+v", hits)
	}
	if hits, _ := svc.Hits("codex release"); len(hits) != 1 || shown(hits[0].Parts) != "Job done: [codex] the [release] is out" {
		t.Fatalf("a word of the headline and one of the body find the note, got %+v", hits)
	}
	hits, _ = svc.Hits("omega alpha")
	if len(hits) != 1 {
		t.Fatalf("want the message whose words stand far apart, got %+v", hits)
	}
	got := shown(hits[0].Parts)
	if !strings.HasPrefix(got, "[alpha] filler") || !strings.Contains(got, " … ") || !strings.HasSuffix(got, "filler [omega]") || len([]rune(got)) > hitRunesBefore+hitRunesAfter+30 {
		t.Fatalf("words far apart show in pieces of their own, both marked, about as long as one, got %q", got)
	}
	if _, total := svc.Hits("release nowhere"); total != 0 {
		t.Fatalf("a word nobody wrote finds nothing, got %d", total)
	}
}

// sortedWhole is the search that keeps every hit until it sorts them all.
// Hits keeps only the newest while it walks and has to answer the same.
func sortedWhole(store *Store, query string) ([]Hit, int) {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return nil, 0
	}
	type found struct {
		hit     Hit
		message Message
	}
	var all []found
	for _, entry := range store.List() {
		c, ok := store.Load(entry.ID)
		if !ok {
			continue
		}
		for _, m := range c.Messages {
			if !holds(strings.ToLower(strings.Join(m.searched(), "\n")), words) {
				continue
			}
			all = append(all, found{message: m, hit: Hit{AssistantID: c.ID, Title: c.Title, MessageID: m.ID, Role: m.Role, Note: m.IsNote(), CreatedAt: m.CreatedAt}})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].hit.CreatedAt.After(all[j].hit.CreatedAt) })
	hits := make([]Hit, 0, min(len(all), MaxSearchHits))
	for _, f := range all[:min(len(all), MaxSearchHits)] {
		heads := f.message.searched()[1:]
		join := func(body string) string { return strings.Join(append(heads[:len(heads):len(heads)], body), "\n") }
		text := join(f.message.Content)
		if f.message.Role != RoleUser {
			if plain := join(markdown.Plain(f.message.Content)); holds(strings.ToLower(plain), words) {
				text = plain
			}
		}
		f.hit.Parts = excerpt(text, marks(text, words))
		hits = append(hits, f.hit)
	}
	return hits, len(all)
}

func TestHitsAnswerAsIfEveryHitWasSorted(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	random := rand.New(rand.NewPCG(3, 50))
	said := []string{"alpha", "Beta", "GAMMA", "release", "Notes", "über", "Straße", "deploy", "**bold** alpha", "see [the docs](https://example.com/alpha)", "`tmux` coder", "\u212a and İstanbul", "日本語 🎉"}
	roles := []Role{RoleUser, RoleAssistant, RoleCockpit}
	var ids []string
	for a := range 6 {
		c := Instance{Summary: Summary{ID: fmt.Sprintf("%08d-bbbb-4bbb-8bbb-bbbbbbbbbbbb", a), Title: fmt.Sprintf("Thread %d", a), CoderID: "claude"}}
		for i := range 120 {
			m := Message{ID: fmt.Sprintf("m%d", i), Role: roles[random.IntN(len(roles))], State: StateComplete, CreatedAt: time.Unix(int64(random.IntN(8))*60, 0)}
			for range 1 + random.IntN(4) {
				m.Content += said[random.IntN(len(said))] + " " + strings.Repeat("filler ", random.IntN(30))
			}
			switch random.IntN(5) {
			case 0:
				m.Role, m.Note = RoleCockpit, &Note{Source: NoteCheck, Headline: "Job done: " + said[random.IntN(len(said))]}
			case 1:
				m.Auto, m.Origin = true, &Note{Source: NoteEvent, Headline: said[random.IntN(len(said))]}
			}
			c.Messages = append(c.Messages, m)
		}
		store.Save(c)
		ids = append(ids, c.ID)
	}
	queries := []string{"a", "e", " ", "alpha", "ALPHA beta", "beta alpha", "release notes", "über straße", "example.com", "docs alpha", "tmux", "k", "istanbul", "🎉", "job done", "filler", "nowhere", "alpha nowhere"}
	same := func(when string) {
		t.Helper()
		for _, query := range queries {
			hits, total := svc.Hits(query)
			want, wantTotal := sortedWhole(store, query)
			if total != wantTotal || !reflect.DeepEqual(hits, want) {
				t.Fatalf("%s, %q: got %d hits of %d, want %d of %d\ngot  %+v\nwant %+v", when, query, len(hits), total, len(want), wantTotal, hits, want)
			}
		}
	}
	same("first search")
	same("second search")
	slices.Reverse(ids)
	store.Reorder(ids)
	same("after a reorder")
}

func TestHitsReadATranscriptAgainOnlyWhenItChanged(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	other := NewStoreAt(store.indexPath, store.dir)
	message := func(id, text string, at int64) Message {
		return Message{ID: id, Role: RoleUser, State: StateComplete, CreatedAt: time.Unix(at, 0), Content: text}
	}
	one := Instance{Summary: Summary{ID: "cccccccc-cccc-4ccc-8ccc-cccccccccccc", Title: "One", CoderID: "claude"}, Messages: []Message{message("a", "first word", 1)}}
	two := Instance{Summary: Summary{ID: "dddddddd-dddd-4ddd-8ddd-dddddddddddd", Title: "Two", CoderID: "claude"}, Messages: []Message{message("b", "second word", 2)}}
	store.Save(one)
	store.Save(two)
	found := func(query string) []string {
		t.Helper()
		hits, _ := svc.Hits(query)
		var got []string
		for _, hit := range hits {
			got = append(got, hit.Title+"/"+hit.MessageID)
		}
		return got
	}
	if got := found("word"); !slices.Equal(got, []string{"Two/b", "One/a"}) {
		t.Fatalf("want both messages, got %v", got)
	}
	kept := store.threads[two.ID]
	found("nothing")
	if store.threads[two.ID] != kept {
		t.Fatal("a transcript nobody wrote was read again")
	}

	one.Messages = append(one.Messages, message("c", "fresh", 3))
	store.Save(one)
	one.Messages[1].Content = "fresher"
	store.Save(one)
	if got := found("fresher"); !slices.Equal(got, []string{"One/c"}) || store.threads[two.ID] != kept {
		t.Fatalf("want the saved message from the one transcript read again, got %v", got)
	}
	one.Messages[1].Content = "frisch!"
	store.Save(one)
	if got := found("frisch"); !slices.Equal(got, []string{"One/c"}) {
		t.Fatalf("a save of the same size right after a search shows, got %v", got)
	}

	two.Messages = append(two.Messages, message("d", "outside", 4))
	other.Save(two)
	if got := found("outside"); !slices.Equal(got, []string{"Two/d"}) {
		t.Fatalf("a save by another store shows, got %v", got)
	}
	if err := svc.Rename(two.ID, "Renamed"); err != nil {
		t.Fatal(err)
	}
	if got := found("outside"); !slices.Equal(got, []string{"Renamed/d"}) {
		t.Fatalf("a hit carries the new name, got %v", got)
	}

	if err := svc.Delete(one.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.threads[one.ID]; ok {
		t.Fatal("a deleted assistant stays in memory")
	}
	if got := found("word"); !slices.Equal(got, []string{"Renamed/b"}) {
		t.Fatalf("a deleted assistant still answers, got %v", got)
	}
	if err := other.Delete(two.ID); err != nil {
		t.Fatal(err)
	}
	if got := found("word"); got != nil {
		t.Fatalf("an assistant another store deleted still answers, got %v", got)
	}
	if len(store.threads) != 0 {
		t.Fatalf("an assistant another store deleted stays in memory: %v", store.threads)
	}
}

func TestHitsWhileThreadsAreWritten(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	var wg sync.WaitGroup
	for w := range 3 {
		c := Instance{Summary: Summary{ID: fmt.Sprintf("%08d-eeee-4eee-8eee-eeeeeeeeeeee", w), Title: "Busy", CoderID: "claude"}}
		wg.Go(func() {
			for i := range 40 {
				c.Messages = append(c.Messages, Message{ID: fmt.Sprintf("m%d", i), Role: RoleAssistant, State: StateComplete, CreatedAt: time.Unix(int64(i), 0), Content: fmt.Sprintf("chunk %d", i)})
				store.Save(c)
			}
			if w == 0 {
				store.Delete(c.ID)
			}
		})
		wg.Go(func() {
			for range 40 {
				svc.Hits("chunk")
			}
		})
	}
	wg.Go(func() {
		for range 200 {
			store.mu.Lock()
			search := store.searches
			store.mu.Unlock()
			store.forgetThreads(search)
		}
	})
	wg.Wait()
	if hits, total := svc.Hits("chunk 39"); total != 2 || len(hits) != 2 {
		t.Fatalf("want the last chunk of both assistants left, got %d", total)
	}
}

func TestHitsForgetTheThreadsFiveMinutesAfterTheLastSearch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		store := NewStore(dir)
		svc := newService(store, NewRunStore(dir), fakeCoders{}, &fakeWorkdirs{root: filepath.Join(dir, "projects")})
		c := Instance{Summary: Summary{ID: "ffffffff-ffff-4fff-8fff-ffffffffffff", Title: "Kept", CoderID: "claude"}, Messages: []Message{{ID: "a", Role: RoleUser, State: StateComplete, CreatedAt: time.Unix(1, 0), Content: "kept word"}}}
		store.Save(c)
		held := func() int {
			synctest.Wait()
			store.mu.Lock()
			defer store.mu.Unlock()
			return len(store.threads)
		}
		found := func() int {
			hits, _ := svc.Hits("word")
			return len(hits)
		}
		if found() != 1 || held() != 1 {
			t.Fatal("the first search keeps no thread")
		}
		time.Sleep(threadsKept - time.Second)
		if found() != 1 || held() != 1 {
			t.Fatal("the threads went before five minutes passed")
		}
		time.Sleep(threadsKept - time.Second)
		if held() != 1 {
			t.Fatal("a search did not start the five minutes again")
		}
		time.Sleep(time.Second)
		if held() != 0 {
			t.Fatal("the threads stay five minutes after the last search")
		}
		c.Messages[0].Content = "kept word again"
		store.Save(c)
		if hits, _ := svc.Hits("again"); len(hits) != 1 || held() != 1 {
			t.Fatalf("the search after the drop reads the threads again, got %d hits", len(hits))
		}
		time.Sleep(threadsKept)
		if held() != 0 {
			t.Fatal("the threads read again stay five minutes after that search")
		}
	})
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
	for _, query := range []string{"xylophone", "the", "e", "tmux coder"} {
		b.Run(query, func(b *testing.B) {
			for b.Loop() {
				svc.Hits(query)
			}
		})
	}
}
