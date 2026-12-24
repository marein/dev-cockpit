package slack

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/chatbot"
)

// A quote stands as typed in a rich text block, its reply and the message's text
// below it as mrkdwn. A message of quotes alone shows them under its head line.
func TestQuotesStandAboveTheTextAsTyped(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	dm(t, ws, testOwner, "start", "1700000000.000100", "", nil)
	eventually(t, "started", func() bool { apps.mu.Lock(); defer apps.mu.Unlock(); return len(apps.starts) == 1 })
	first := chatbot.Quote{Of: "Assistant", Text: "a < b & *c* `d`\n```", Reply: "x & y"}
	_, _ = apps.write("a1", chatbot.Message{Kind: chatbot.KindTyped, Text: "Go on.", Quotes: []chatbot.Quote{first, {Of: "From a.md", Text: "two"}}, Settled: true}, false)
	_, _ = apps.write("a1", chatbot.Message{Kind: chatbot.KindTyped, Quotes: []chatbot.Quote{{Of: "Owner", Text: "alone"}}, Source: "a shared link", Guest: "Rita", Settled: true}, false)
	eventually(t, "both messages", func() bool { posts, _ := f.snapshot(); return len(posts) == 2 })
	posts, _ := f.snapshot()
	quote := func(of, text string) string {
		b, _ := json.Marshal(quoteBlock(chatbot.Quote{Of: of, Text: text}))
		return string(b)
	}
	line := func(b block) string { out, _ := json.Marshal(b); return string(out) }
	want := "[" + strings.Join([]string{line(contextLine("Written in the cockpit")), quote("Assistant", first.Text), line(section("x &amp; y")), quote("From a.md", "two"), line(section("Go on."))}, ",") + "]"
	if posts[0].Blocks != want || !strings.Contains(quote("Assistant", first.Text), `{"text":"a \u003c b \u0026 *c* `+"`d`\\n```"+`","type":"text"}`) {
		t.Fatalf("the blocks are %s, want %s", posts[0].Blocks, want)
	}
	if want := "Written in the cockpit\nAssistant:\n> a &lt; b &amp; *c* `d`\n> ```\nx &amp; y\nFrom a.md:\n> two\nGo on."; posts[0].Text != want {
		t.Fatalf("the text is %q, want %q", posts[0].Text, want)
	}
	if want := "Written by Rita through a shared link\nOwner:\n> alone"; posts[1].Text != want {
		t.Fatalf("a message of a quote alone reads %q, want %q", posts[1].Text, want)
	}
}

// Quotes, replies and text too long for one post go on in the next, in their order
// and with nothing lost.
func TestLongRepliesToQuotesAreSplitInOrder(t *testing.T) {
	r := &session{}
	reply, text := strings.TrimSpace(strings.Repeat("reply ", 900)), strings.TrimSpace(strings.Repeat("text ", 900))
	quotes := []chatbot.Quote{{Of: "A", Text: "one", Reply: reply}, {Of: "B", Text: "two"}, {Of: "C", Text: "three", Reply: "short"}}
	got := ""
	pieces := r.Compose(chatbot.Message{Kind: chatbot.KindTyped, Text: text, Quotes: quotes})
	for _, p := range pieces {
		for _, q := range p.Quotes {
			got += q.Of + q.Text + q.Reply
			if utf8.RuneCountInString(q.Reply) > sectionLimit {
				t.Fatalf("a reply of %d characters", utf8.RuneCountInString(q.Reply))
			}
		}
		got += p.Text
		if utf8.RuneCountInString(p.Text) > sectionLimit {
			t.Fatalf("a text of %d characters", utf8.RuneCountInString(p.Text))
		}
	}
	if want := "Aone" + reply + "BtwoCthreeshort" + text; got != want || pieces[0].Head != "Written in the cockpit" || len(pieces) != 5 {
		t.Fatalf("%d pieces add up to %q", len(pieces), got)
	}
}
