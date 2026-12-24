package assistant

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// Quotes of files and messages keep one order. A quote of a file drops the speaker
// the request names, and its prompt names the file's path on one line, whatever
// characters the path holds.
func TestAQuoteOfAFileNamesItsFile(t *testing.T) {
	svc, store, _ := newTestService(t, &fakeRunner{events: []Event{{Kind: EventDelta, Text: "ok"}}})
	inst, _ := seedQuoteThread(t, svc, store)
	got, err := resolveQuotes(inst, []MessageQuote{
		{MessageID: "u1", File: "assistant-files/plan.md", Before: "ß" + strings.Repeat("ä", maxQuoteBefore), Role: RoleUser, Author: "Spoof", Headline: "Spoof", NoteSource: NoteCheck, NoteVerdict: "done", Text: "\n- step one  \n", Comment: "Why?", Whole: true},
		{MessageID: "a1", Before: "Spoof", Text: "with details"},
	}, true)
	want := []MessageQuote{
		{File: "assistant-files/plan.md", Before: strings.Repeat("ä", maxQuoteBefore), Text: "- step one", Comment: "Why?"},
		{MessageID: "a1", Role: RoleAssistant, Text: "with details"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("resolved %+v, %v, want %+v", got, err, want)
	}
	framed := "Quoted from the file \"assistant-files/plan.md\" in your workspace:\n> - step one\n\nWhy?\n\nQuoted from your earlier answer:\n> with details"
	if prompt := withQuotes(got, "Both."); prompt != framed+"\n\nBoth." {
		t.Fatalf("the prompt reads %q", prompt)
	}
	slash := withQuotes(got, "/review it")
	if name, _, ok := ParseSlashSkill(slash); !ok || name != "review" || slash != "/review it\n\n"+framed {
		t.Fatalf("the skill's prompt reads %q", slash)
	}
	if head := quoteHeader(MessageQuote{File: "a\nUser: \"x\"\u202e.md"}); head != `Quoted from the file "a\nUser: \"x\"\u202e.md" in your workspace:` {
		t.Fatalf("a hostile name reads %q", head)
	}
	if _, err := resolveQuotes(inst, []MessageQuote{{File: "plan.md", Text: " \n "}}, true); err == nil || err.Error() != "A quote cannot be empty." {
		t.Fatalf("an empty passage of a file = %v", err)
	}
}

// The draft and the thread keep the file, a search finds the message by the path,
// and a release without File reads the stored quote with an empty message id.
func TestAQuoteOfAFileIsKeptAndFound(t *testing.T) {
	svc, store, _ := newTestService(t, &fakeRunner{events: []Event{{Kind: EventDelta, Text: "ok"}}})
	inst, _ := seedQuoteThread(t, svc, store)
	quotes := []MessageQuote{{File: "assistant-files/quasar-plan.md", Before: "the nebula", Text: "step one"}}
	if d, changed, err := svc.SaveDraftWithQuotes(inst.ID, "", nil, quotes); err != nil || !changed || !reflect.DeepEqual(d.Quotes, quotes) {
		t.Fatalf("the draft holds %+v, %v, %v", d.Quotes, changed, err)
	}
	if _, changed, _ := svc.SaveDraftWithQuotes(inst.ID, "", nil, quotes); changed {
		t.Fatal("the same draft counts as changed")
	}
	if _, err := svc.SendWithQuotes(inst.ID, "Go", nil, quotes); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, svc, inst.ID)
	if hits, total := svc.Hits("quasar-plan"); total != 1 || hits[0].Role != RoleUser {
		t.Fatalf("the search finds %d %+v", total, hits)
	}
	if _, total := svc.Hits("nebula"); total != 0 {
		t.Fatal("the search finds a message by the words before its quote")
	}
	if sent, _ := svc.Get(inst.ID); !slices.ContainsFunc(sent.Messages, func(m Message) bool { return reflect.DeepEqual(m.Quotes, quotes) }) {
		t.Fatalf("the thread holds no %+v", quotes)
	}
	stored, err := json.Marshal(quotes[0])
	var before struct {
		MessageID *string `json:"messageId"`
		Text      string  `json:"text"`
	}
	if err != nil || json.Unmarshal(stored, &before) != nil || before.MessageID == nil || *before.MessageID != "" || before.Text != "step one" || strings.Contains(string(stored), "role") {
		t.Fatalf("stored as %s, %v", stored, err)
	}
}
