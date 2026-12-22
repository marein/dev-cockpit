package assistant

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func seedQuoteThread(t *testing.T, svc *Service, store *Store) (Instance, Instance) {
	t.Helper()
	inst, err := svc.create("claude")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	other, err := svc.create("claude")
	if err != nil {
		t.Fatalf("create other: %v", err)
	}
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	inst.Messages = []Message{
		{ID: "u1", Role: RoleUser, Content: "First question", State: StateComplete, CreatedAt: now},
		{ID: "u2", Role: RoleUser, Content: "Slack message", From: &From{Source: FromSlack, Place: "#eng", Author: "Anna"}, State: StateComplete, CreatedAt: now.Add(time.Minute)},
		{ID: "a1", Role: RoleAssistant, Content: "First answer\nwith details", State: StateComplete, CreatedAt: now.Add(2 * time.Minute)},
		{ID: "n1", Role: RoleCockpit, Content: "All checks green", Note: &Note{Source: NoteCheck, Headline: "DONE: build", Verdict: string(VerdictDone)}, State: StateComplete, CreatedAt: now.Add(3 * time.Minute)},
		{ID: "o1", Role: RoleAssistant, Auto: true, Content: "Nightly summary", Origin: &Note{Source: NoteEvent, Headline: "nightly", Verdict: "tick"}, State: StateComplete, CreatedAt: now.Add(4 * time.Minute)},
		{ID: "f1", Role: RoleUser, Content: "", Attachments: []Attachment{{Name: "diagram.png", Path: "/tmp/diagram.png", Media: "image"}, {Name: "spec.txt", Path: "/tmp/spec.txt", Media: "file"}}, State: StateComplete, CreatedAt: now.Add(5 * time.Minute)},
		{ID: "h1", Role: RoleCockpit, Content: "", Note: &Note{Source: NoteCompose, Headline: "Compose failed: api", Verdict: ComposeKindFailed}, State: StateComplete, CreatedAt: now.Add(6 * time.Minute)},
	}
	store.Save(inst)

	other.Messages = []Message{
		{ID: "other1", Role: RoleAssistant, Content: "Belongs elsewhere", State: StateComplete, CreatedAt: now},
	}
	store.Save(other)
	return inst, other
}

func TestResolveQuotesStampsAuthoritativeMetadataAndNormalizesText(t *testing.T) {
	svc, store, _ := newTestService(t, &fakeRunner{events: []Event{{Kind: EventDelta, Text: "ok"}}})
	inst, _ := seedQuoteThread(t, svc, store)

	inputs := []MessageQuote{
		{
			MessageID:   " u1 ",
			Role:        RoleCockpit,
			Author:      "Spoofed",
			Headline:    "Spoofed headline",
			NoteSource:  NoteCheck,
			NoteVerdict: string(VerdictDone),
			Text:        "\n  \r\n    indented code   \r\n        line two\t\n\n  ",
		},
		{
			MessageID: "u2",
			Role:      RoleAssistant,
			Author:    "Wrong",
			Text:      "Slack message",
		},
		{
			MessageID: "a1",
			Role:      RoleUser,
			Headline:  "Wrong",
			Text:      "with details",
		},
		{
			MessageID:   "n1",
			Role:        RoleUser,
			Headline:    "Wrong",
			NoteSource:  NoteEvent,
			NoteVerdict: "wrong",
			Text:        "All checks green",
			Whole:       true,
		},
		{
			MessageID: "o1",
			Role:      RoleUser,
			Text:      "Nightly summary",
		},
		{
			MessageID: "f1",
			Whole:     true,
		},
		{
			MessageID: "h1",
			Whole:     true,
		},
	}

	got, err := resolveQuotes(inst, inputs, true)
	if err != nil {
		t.Fatalf("resolveQuotes: %v", err)
	}
	want := []MessageQuote{
		{MessageID: "u1", Role: RoleUser, Text: "    indented code\n        line two"},
		{MessageID: "u2", Role: RoleUser, Author: "Anna", Text: "Slack message"},
		{MessageID: "a1", Role: RoleAssistant, Text: "with details"},
		{MessageID: "n1", Role: RoleCockpit, Headline: "DONE: build", NoteSource: NoteCheck, NoteVerdict: string(VerdictDone), Text: "All checks green", Whole: true},
		{MessageID: "o1", Role: RoleAssistant, Headline: "nightly", NoteSource: NoteEvent, NoteVerdict: "tick", Text: "Nightly summary"},
		{MessageID: "f1", Role: RoleUser, Text: "diagram.png, spec.txt", Whole: true},
		{MessageID: "h1", Role: RoleCockpit, Headline: "Compose failed: api", NoteSource: NoteCompose, NoteVerdict: ComposeKindFailed, Text: "Compose failed: api", Whole: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("resolved quotes mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
}

func TestSendWithQuotesValidationAndBounds(t *testing.T) {
	runner := &fakeRunner{events: []Event{{Kind: EventDelta, Text: "ok"}}}
	svc, store, _ := newTestService(t, runner)
	inst, other := seedQuoteThread(t, svc, store)

	tooMany := make([]MessageQuote, MaxQuotes+1)
	for i := range tooMany {
		tooMany[i] = MessageQuote{MessageID: "u1", Text: "x"}
	}

	nineBig := make([]MessageQuote, 9)
	for i := range nineBig {
		nineBig[i] = MessageQuote{MessageID: "a1", Text: strings.Repeat("a", MaxQuoteRunes)}
	}

	cases := []struct {
		name    string
		prompt  string
		quotes  []MessageQuote
		wantErr string
	}{
		{
			name:    "empty prompt with quotes",
			prompt:  "   ",
			quotes:  []MessageQuote{{MessageID: "u1", Text: "First question"}},
			wantErr: "Type a message first.",
		},
		{
			name:    "missing message id",
			prompt:  "reply",
			quotes:  []MessageQuote{{MessageID: "missing", Text: "x"}},
			wantErr: "A quoted message is no longer in this conversation.",
		},
		{
			name:    "cross assistant message id",
			prompt:  "reply",
			quotes:  []MessageQuote{{MessageID: other.Messages[0].ID, Text: "Belongs elsewhere"}},
			wantErr: "A quoted message is no longer in this conversation.",
		},
		{
			name:    "empty quote text",
			prompt:  "reply",
			quotes:  []MessageQuote{{MessageID: "u1", Text: " \r\n\t "}},
			wantErr: "A quote cannot be empty.",
		},
		{
			name:    "too many quotes",
			prompt:  "reply",
			quotes:  tooMany,
			wantErr: "At most 10 quotes per message.",
		},
		{
			name:    "quote rune limit",
			prompt:  "reply",
			quotes:  []MessageQuote{{MessageID: "u1", Text: strings.Repeat("ü", MaxQuoteRunes+1)}},
			wantErr: "A quote is too long. Keep it under 4000 characters.",
		},
		{
			name:    "combined prompt exceeds 32 KB",
			prompt:  "reply",
			quotes:  nineBig,
			wantErr: "That message with its quotes is too long. Keep it under 32 KB.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.SendWithQuotes(inst.ID, tc.prompt, nil, tc.quotes); err == nil || err.Error() != tc.wantErr {
				t.Fatalf("got err %v, want %q", err, tc.wantErr)
			}
		})
	}
	if len(runner.turns()) != 0 {
		t.Fatalf("refused sends started %d turns", len(runner.turns()))
	}
}

func TestWithQuotesPromptFramingAndSlashSkills(t *testing.T) {
	quotes := []MessageQuote{
		{MessageID: "u1", Role: RoleUser, Text: "Line one\u2028Break attempt\u2029Next\r\nLast"},
		{MessageID: "u2", Role: RoleUser, Author: "Anna", Text: "From Slack"},
		{MessageID: "a1", Role: RoleAssistant, Text: "My plan:\n\nStep 1"},
		{MessageID: "n1", Role: RoleCockpit, Headline: "DONE: \"build\"", NoteSource: NoteCheck, NoteVerdict: string(VerdictDone), Text: "Passed"},
	}

	got := withQuotes(quotes, "Please adjust step 1.")
	want := strings.Join([]string{
		"Quoted from the user's earlier message:",
		"> Line one",
		"> Break attempt",
		"> Next",
		"> Last",
		"",
		"Quoted from Anna:",
		"> From Slack",
		"",
		"Quoted from your earlier answer:",
		"> My plan:",
		"> ",
		"> Step 1",
		"",
		`Quoted from Cockpit note "DONE: \"build\"":`,
		"> Passed",
		"",
		"Please adjust step 1.",
	}, "\n")
	if got != want {
		t.Fatalf("framed prompt mismatch:\ngot:\n%s\n\nwant:\n%s", got, want)
	}

	slash := withQuotes(quotes[:1], "/review focus here")
	if name, _, ok := ParseSlashSkill(slash); !ok || name != "review" {
		t.Fatalf("slash skill lost at byte 0:\n%s", slash)
	}
	wantSlash := "/review focus here\n\nQuoted from the user's earlier message:\n> Line one\n> Break attempt\n> Next\n> Last"
	if slash != wantSlash {
		t.Fatalf("slash framed prompt:\ngot:\n%s\n\nwant:\n%s", slash, wantSlash)
	}

	withNote := withNotes([]noteLine{{headline: "DONE: build", count: 1}}, slash)
	if name, _, ok := ParseSlashSkill(withNote); !ok || name != "review" {
		t.Fatalf("slash skill lost after withNotes:\n%s", withNote)
	}
}

func TestQuotesSearchIndexingAndDeriveTitle(t *testing.T) {
	runner := &fakeRunner{events: []Event{{Kind: EventDelta, Text: "noted"}}}
	svc, store, _ := newTestService(t, runner)
	inst, err := svc.create("claude")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	inst.Messages = []Message{
		{ID: "n1", Role: RoleCockpit, Content: "Body", Note: &Note{Source: NoteCheck, Headline: "DONE: nebula-task"}, State: StateComplete, CreatedAt: now},
	}
	store.Save(inst)

	if _, err := svc.SendWithQuotes(inst.ID, "Keep this short title", nil, []MessageQuote{
		{MessageID: "n1", Text: "Quasar token inside quoted snippet"},
	}); err != nil {
		t.Fatalf("SendWithQuotes: %v", err)
	}
	waitIdle(t, svc, inst.ID)

	loaded, err := svc.Get(inst.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Title != "Keep this short title" {
		t.Fatalf("deriveTitle used quote text: got %q", loaded.Title)
	}
	turns := runner.turns()
	if len(turns) != 1 || !strings.Contains(turns[0].Prompt, `Quoted from Cockpit note "DONE: nebula-task":`) || !strings.Contains(turns[0].Prompt, "> Quasar token inside quoted snippet") {
		t.Fatalf("turn prompt missing quote: %+v", turns)
	}

	if found := svc.Search("quasar"); len(found) != 1 || found[0].ID != inst.ID {
		t.Fatalf("Service.Search missed quote text: %+v", found)
	}
	hits, total := svc.Hits("quasar")
	if total != 1 || len(hits) != 1 || hits[0].MessageID != loaded.Messages[1].ID {
		t.Fatalf("Service.Hits missed quote text: total=%d hits=%+v", total, hits)
	}

	onlyHeadline := Message{
		ID:      "u-q",
		Role:    RoleUser,
		Content: "plain reply",
		Quotes:  []MessageQuote{{MessageID: "n1", Headline: "DONE: zenith-check", Text: "short"}},
	}
	if !onlyHeadline.carries("zenith") {
		t.Fatal("Message.carries missed quote headline")
	}
	if title := deriveTitle(onlyHeadline); title != "plain reply" {
		t.Fatalf("deriveTitle = %q, want %q", title, "plain reply")
	}
}

func TestDraftQuotesPersistenceDropStaleTruncateSpendAndLegacyCompat(t *testing.T) {
	runner := &fakeRunner{events: []Event{{Kind: EventDelta, Text: "done"}}}
	svc, store, _ := newTestService(t, runner)
	inst, other := seedQuoteThread(t, svc, store)

	draftPath := filepath.Join(store.InstanceDir(inst.ID), draftFileName)
	if err := os.WriteFile(draftPath, []byte(`{"text":"legacy text"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy, err := svc.Draft(inst.ID)
	if err != nil || legacy.Text != "legacy text" || len(legacy.Quotes) != 0 {
		t.Fatalf("legacy draft = %+v, err=%v", legacy, err)
	}
	if _, changed, err := svc.SaveDraft(inst.ID, "legacy text", nil); err != nil || changed {
		t.Fatalf("unchanged legacy save: changed=%v err=%v", changed, err)
	}

	longText := strings.Repeat("ä", MaxQuoteRunes+50)
	inputs := []MessageQuote{
		{MessageID: "missing", Text: "drop"},
		{MessageID: other.Messages[0].ID, Text: "drop cross"},
		{MessageID: "u1", Text: "   "},
		{MessageID: "a1", Role: RoleUser, Author: "spoof", Text: longText},
	}
	d, changed, err := svc.SaveDraftWithQuotes(inst.ID, "draft words", nil, inputs)
	if err != nil || !changed {
		t.Fatalf("SaveDraftWithQuotes: changed=%v err=%v", changed, err)
	}
	if len(d.Quotes) != 1 || d.Quotes[0].MessageID != "a1" || d.Quotes[0].Role != RoleAssistant || d.Quotes[0].Author != "" {
		t.Fatalf("unexpected draft quotes: %+v", d.Quotes)
	}
	if n := utf8.RuneCountInString(d.Quotes[0].Text); n > MaxQuoteRunes {
		t.Fatalf("truncated draft quote has %d runes, want <= %d", n, MaxQuoteRunes)
	}

	if _, changed, err := svc.SaveDraftWithQuotes(inst.ID, "draft words", nil, d.Quotes); err != nil || changed {
		t.Fatalf("repeated quote draft save: changed=%v err=%v", changed, err)
	}

	many := make([]MessageQuote, MaxQuotes+3)
	for i := range many {
		many[i] = MessageQuote{MessageID: "u1", Text: "item"}
	}
	capped, changed, err := svc.SaveDraftWithQuotes(inst.ID, "draft words", nil, many)
	if err != nil || !changed || len(capped.Quotes) != MaxQuotes {
		t.Fatalf("capped draft: changed=%v len=%d err=%v", changed, len(capped.Quotes), err)
	}

	if _, err := svc.SendWithQuotes(inst.ID, "final reply", nil, d.Quotes); err != nil {
		t.Fatalf("sending truncated draft quote failed: %v", err)
	}
	waitIdle(t, svc, inst.ID)
	after, err := svc.Draft(inst.ID)
	if err != nil || after.Text != "" || len(after.Quotes) != 0 {
		t.Fatalf("draft not cleared after send: %+v", after)
	}

	raw, err := os.ReadFile(store.transcriptPath(inst.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"quotes": [`) {
		t.Fatalf("saved transcript missing quotes field:\n%s", string(raw))
	}
	reloaded, err := svc.Get(inst.ID)
	if err != nil {
		t.Fatal(err)
	}
	sent := reloaded.Messages[len(reloaded.Messages)-2]
	if len(sent.Quotes) != 1 || sent.Quotes[0].MessageID != "a1" || sent.Quotes[0].Role != RoleAssistant {
		t.Fatalf("reloaded sent message quotes = %+v", sent.Quotes)
	}

	legacyInst, err := svc.create("claude")
	if err != nil {
		t.Fatal(err)
	}
	legacyJSON := `{"id":"` + legacyInst.ID + `","title":"Old","coderId":"claude","nativeSessionId":"` + legacyInst.ID + `","messages":[{"id":"m1","role":"user","content":"hello","state":"complete"}]}`
	if err := os.WriteFile(store.transcriptPath(legacyInst.ID), []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	loadedLegacy, err := svc.Get(legacyInst.ID)
	if err != nil || len(loadedLegacy.Messages) != 1 || loadedLegacy.Messages[0].Content != "hello" || len(loadedLegacy.Messages[0].Quotes) != 0 {
		t.Fatalf("legacy transcript load failed: %+v, err=%v", loadedLegacy, err)
	}
}

func TestQuoteCommentsValidationFramingSearchTitleAndDraftSync(t *testing.T) {
	runner := &fakeRunner{events: []Event{{Kind: EventDelta, Text: "ok"}}}
	svc, store, _ := newTestService(t, runner)
	inst, _ := seedQuoteThread(t, svc, store)

	longComment := strings.Repeat("ü", MaxPromptBytes)
	if _, err := svc.SendWithQuotes(inst.ID, "", nil, []MessageQuote{
		{MessageID: "a1", Text: "with details", Comment: longComment},
	}); err == nil || err.Error() != "A quote reply is too long. Keep it under 32 KB." {
		t.Fatalf("oversized comment err = %v", err)
	}

	draft, changed, err := svc.SaveDraftWithQuotes(inst.ID, "", nil, []MessageQuote{
		{MessageID: "a1", Text: "with details", Comment: "\r\n  " + longComment + "  \n"},
	})
	if err != nil || !changed || len(draft.Quotes) != 1 {
		t.Fatalf("draft long comment: changed=%v len=%d err=%v", changed, len(draft.Quotes), err)
	}
	if len(draft.Quotes[0].Comment) > MaxPromptBytes || !utf8.ValidString(draft.Quotes[0].Comment) || draft.Quotes[0].Comment == "" {
		t.Fatalf("draft comment truncation invalid: bytes=%d valid=%v", len(draft.Quotes[0].Comment), utf8.ValidString(draft.Quotes[0].Comment))
	}

	d1, changed, err := svc.SaveDraftWithQuotes(inst.ID, "", nil, []MessageQuote{
		{MessageID: "a1", Text: "with details", Comment: "\r\n  First point  \r\n  "},
	})
	if err != nil || !changed || d1.Quotes[0].Comment != "  First point" {
		t.Fatalf("draft comment save: changed=%v quotes=%+v err=%v", changed, d1.Quotes, err)
	}
	if _, changed, err := svc.SaveDraftWithQuotes(inst.ID, "", nil, d1.Quotes); err != nil || changed {
		t.Fatalf("unchanged draft comment reported changed=%v err=%v", changed, err)
	}
	if _, changed, err := svc.SaveDraftWithQuotes(inst.ID, "", nil, []MessageQuote{
		{MessageID: "a1", Text: "with details", Comment: "Edited point"},
	}); err != nil || !changed {
		t.Fatalf("edited draft comment reported changed=%v err=%v", changed, err)
	}

	pairedQuotes := []MessageQuote{
		{MessageID: "u1", Role: RoleUser, Text: "Point A", Comment: "Reply A\u2028Line two"},
		{MessageID: "a1", Role: RoleAssistant, Text: "Point B"},
		{MessageID: "n1", Role: RoleCockpit, Headline: "DONE: build", Text: "Point C", Comment: "Reply C"},
	}

	onlyComments := withQuotes(pairedQuotes, "")
	wantOnlyComments := strings.Join([]string{
		"Quoted from the user's earlier message:",
		"> Point A",
		"",
		"Reply A",
		"Line two",
		"",
		"Quoted from your earlier answer:",
		"> Point B",
		"",
		`Quoted from Cockpit note "DONE: build":`,
		"> Point C",
		"",
		"Reply C",
	}, "\n")
	if onlyComments != wantOnlyComments {
		t.Fatalf("paired comments without prompt:\ngot:\n%q\nwant:\n%q", onlyComments, wantOnlyComments)
	}

	withOverall := withQuotes(pairedQuotes, "Overall summary.")
	wantWithOverall := wantOnlyComments + "\n\nOverall summary."
	if withOverall != wantWithOverall {
		t.Fatalf("paired comments with overall prompt:\ngot:\n%q\nwant:\n%q", withOverall, wantWithOverall)
	}

	slashWithComment := withQuotes(pairedQuotes[:1], "/review check this")
	if name, _, ok := ParseSlashSkill(slashWithComment); !ok || name != "review" {
		t.Fatalf("slash skill lost with comment:\n%s", slashWithComment)
	}
	wantSlash := "/review check this\n\nQuoted from the user's earlier message:\n> Point A\n\nReply A\nLine two"
	if slashWithComment != wantSlash {
		t.Fatalf("slash with comment:\ngot:\n%q\nwant:\n%q", slashWithComment, wantSlash)
	}

	if _, err := svc.SendWithQuotes(inst.ID, "   ", nil, []MessageQuote{
		{MessageID: "u1", Text: "First question", Comment: "   \n  "},
	}); err == nil || err.Error() != "Type a message first." {
		t.Fatalf("bare quote with whitespace comment err = %v", err)
	}

	if _, err := svc.SendWithQuotes(inst.ID, "", nil, []MessageQuote{
		{MessageID: "u1", Text: "First question", Comment: ""},
		{MessageID: "a1", Text: "with details", Comment: "  Clarify zenithreply token  "},
	}); err != nil {
		t.Fatalf("send with quote comment only failed: %v", err)
	}
	waitIdle(t, svc, inst.ID)

	loaded, err := svc.Get(inst.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Title != "Clarify zenithreply token" {
		t.Fatalf("deriveTitle from quote comment = %q, want %q", loaded.Title, "Clarify zenithreply token")
	}
	if found := svc.Search("zenithreply"); len(found) != 1 || found[0].ID != inst.ID {
		t.Fatalf("Service.Search missed quote comment: %+v", found)
	}

	sentMsg := loaded.Messages[len(loaded.Messages)-2]
	if got := wholeQuoteFallback(sentMsg); got != "  Clarify zenithreply token" {
		t.Fatalf("wholeQuoteFallback from comment = %q", got)
	}

	if title := deriveTitle(Message{
		Attachments: []Attachment{{Name: "report.pdf"}},
		Quotes:      []MessageQuote{{MessageID: "u1", Text: "x", Comment: "Secondary"}},
	}); title != "report.pdf" {
		t.Fatalf("deriveTitle attachment priority = %q, want report.pdf", title)
	}
	if title := deriveTitle(Message{
		Quotes: []MessageQuote{{MessageID: "u1", Text: "only quote"}},
	}); title != DefaultTitle {
		t.Fatalf("deriveTitle without comment = %q, want %q", title, DefaultTitle)
	}
}
