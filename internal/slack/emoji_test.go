package slack

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/chatbot"
)

func rich(elements ...map[string]any) []map[string]any {
	return []map[string]any{{"type": "rich_text", "block_id": "b1", "elements": elements}}
}

func part(kind string, elements ...map[string]any) map[string]any {
	return map[string]any{"type": kind, "elements": elements}
}

func words(text string) map[string]any { return map[string]any{"type": "text", "text": text} }

func code(text string) map[string]any {
	return map[string]any{"type": "text", "text": text, "style": map[string]bool{"code": true}}
}

func emoji(name, points string) map[string]any {
	e := map[string]any{"type": "emoji", "name": name}
	if points != "" {
		e["unicode"] = points
	}
	return e
}

func user(id string) map[string]any { return map[string]any{"type": "user", "user_id": id} }

func TestEmojiOfTheBlocksStandInTheText(t *testing.T) {
	section := func(elements ...map[string]any) any { return rich(part("rich_text_section", elements...)) }
	smile := emoji("smile", "1f604")
	for name, c := range map[string]struct {
		text   string
		blocks any
		want   string
	}{
		"one":                 {"Geht gut :smile:", section(words("Geht gut "), smile), "Geht gut 😄"},
		"side by side":        {":smile::+1::smile:", section(smile, emoji("+1", "1f44d"), smile), "😄👍😄"},
		"behind a colon":      {"10:30:smile: ok::smile:", section(words("10:30"), smile, words(" ok:"), smile), "10:30😄 ok:😄"},
		"skin tone":           {":wave::skin-tone-2: hi", section(emoji("wave::skin-tone-2", "1f44b-1f3fb"), words(" hi")), "👋🏻 hi"},
		"skin tone, name":     {":wave::skin-tone-2::wave:", section(emoji("wave", "1f44b-1f3fb"), emoji("wave", "1f44b")), "👋🏻👋"},
		"two skin tones":      {":handshake::skin-tone-2-6:", section(emoji("handshake::skin-tone-2-6", "1faf1-1f3fb-200d-1faf2-1f3ff")), "🫱🏻‍🫲🏿"},
		"flag and joined":     {":flag-de: :woman-technologist::skin-tone-4:", section(emoji("flag-de", "1f1e9-1f1ea"), words(" "), emoji("woman-technologist::skin-tone-4", "1f469-1f3fd-200d-1f4bb")), "🇩🇪 👩🏽‍💻"},
		"custom":              {":party-cockpit: :smile:", section(emoji("party-cockpit", ""), words(" "), smile), ":party-cockpit: 😄"},
		"no emoji":            {"at 10:30:45 or :30:", section(words("at 10:30:45 or :30:")), "at 10:30:45 or :30:"},
		"code, then emoji":    {"`:smile:` is :smile:", section(code(":smile:"), words(" is "), smile), "`:smile:` is 😄"},
		"emoji, then code":    {":smile: is `:smile:`", section(smile, words(" is "), code(":smile:")), "😄 is `:smile:`"},
		"escaped code":        {"`&lt;:smile:&gt; &amp;` :smile:", section(code("<:smile:> &"), words(" "), smile), "`&lt;:smile:&gt; &amp;` 😄"},
		"code block":          {"```:smile:\n:wave:```\n:smile:", rich(part("rich_text_preformatted", words(":smile:\n:wave:")), part("rich_text_section", smile)), "```:smile:\n:wave:```\n😄"},
		"quote":               {"&gt; a :smile:\n:smile:", rich(part("rich_text_quote", words("a "), smile), part("rich_text_section", smile)), "&gt; a 😄\n😄"},
		"nested list":         {"• *a :smile:*\n    ◦ `:smile:`\n• :smile:", rich(part("rich_text_list", part("rich_text_section", words("a "), smile)), part("rich_text_list", part("rich_text_section", code(":smile:"))), part("rich_text_list", part("rich_text_section", smile))), "• *a 😄*\n    ◦ `:smile:`\n• 😄"},
		"mention, link":       {"<@U0BOT> <https://a.b/:smile:|x :smile:> :smile:", section(user("U0BOT"), words(" "), map[string]any{"type": "link", "url": "https://a.b/:smile:", "text": "x :smile:"}, words(" "), smile), "<@U0BOT> <https://a.b/:smile:|x :smile:> 😄"},
		"in the second":       {":smile: :smile:", append(rich(part("rich_text_section", smile, words(" "))), rich(part("rich_text_section", smile))...), "😄 😄"},
		"counts differ":       {":smile: :smile: :+1:", section(smile, words(" "), emoji("+1", "1f44d")), ":smile: :smile: 👍"},
		"other blocks":        {":smile:", []map[string]any{{"type": "section", "text": map[string]any{"type": "mrkdwn", "text": ":smile:"}}}, ":smile:"},
		"beside other":        {":smile:", append([]map[string]any{{"type": "context", "text": map[string]any{"type": "mrkdwn"}, "elements": "none"}}, rich(part("rich_text_section", smile))...), "😄"},
		"no list":             {":smile:", map[string]any{"type": "rich_text"}, ":smile:"},
		"null":                {":smile:", nil, ":smile:"},
		"invalid code points": {":smile: :a: :b: :c:", section(emoji("smile", "1f604-zz"), emoji("a", "d800"), emoji("b", "0a"), emoji("c", "ffffffff")), ":smile: :a: :b: :c:"},
		"escaped character":   {":a:", section(emoji("a", "3c")), "&lt;"},
		"strange names":       {":smile: :(a: ::", section(emoji("(a", "1f604"), emoji("", "1f604"), emoji("::", "1f604")), ":smile: 😄 ::"},
	} {
		raw, _ := json.Marshal(c.blocks)
		if got := withEmoji(c.text, raw); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
	if got := withEmoji(":smile:", nil); got != ":smile:" {
		t.Errorf("without blocks it reads %q", got)
	}
}

func TestAMentionLeavesTheShortcodeBehindIt(t *testing.T) {
	me := identity{User: "U0BOT", Name: "eax-cockpit"}
	for text, want := range map[string]string{
		"<@U0BOT> :party-cockpit: MAGIC":            ":party-cockpit: MAGIC",
		"<@U0BOT> :party-cockpit:":                  ":party-cockpit:",
		"<@U0BOT|eax-cockpit>:party-cockpit:":       ":party-cockpit:",
		"<@U0BOT>: :party-cockpit: MAGIC":           ":party-cockpit: MAGIC",
		"<@U0BOT>::party-cockpit::tada-cockpit:":    ":party-cockpit::tada-cockpit:",
		"<@U0BOT>,\n:party::skin-tone-2: hi":        ":party::skin-tone-2: hi",
		"<@U0BOT> :42: hi":                          ":42: hi",
		"<@U0BOT>: MAGIC hi":                        "MAGIC hi",
		"<@U0BOT>, : MAGIC: hi":                     "MAGIC: hi",
		"<@U0BOT>:10:30 is fine":                    "10:30 is fine",
		"<@U0BOT>: <https://a.b/:smile:|x> :party:": "<https://a.b/:smile:|x> :party:",
		"<@U0BOT> : ":                               "@eax-cockpit",
		"<@U0ANNA> :party-cockpit:":                 "<@U0ANNA> :party-cockpit:",
	} {
		if got := addressed(text, me); got != want {
			t.Errorf("%q reads %q, want %q", text, got, want)
		}
	}
}

// An emoji arrives as its character on every way in: a direct message, a
// mention in a channel, what others wrote before it in the thread and the
// request of somebody who is not a member.
func TestAnEmojiReachesTheAssistantOnEveryWayIn(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	eventually(t, "connected", func() bool { return s.Status().State == StateConnected })
	section := func(elements ...map[string]any) []map[string]any {
		return rich(part("rich_text_section", elements...))
	}
	smile := emoji("smile", "1f604")

	dm(t, ws, testOwner, "Geht gut :smile:", "1700000000.000100", "", map[string]any{"blocks": section(words("Geht gut "), smile)})
	eventually(t, "the direct message", func() bool { return promptCount(apps) == 1 })
	if p := lastPrompt(apps); p.Text != "Geht gut 😄" {
		t.Fatalf("the direct message reads %q", p.Text)
	}

	f.mu.Lock()
	f.replies = []map[string]any{
		{"ts": "1700000000.000200", "user": "U0ANNA", "text": "`:smile:` for <@U0OWNER> :smile:", "blocks": section(code(":smile:"), words(" for "), user(testOwner), words(" "), smile)},
		{"ts": "1700000000.000210", "user": "U0ANNA", "text": "old :smile:"},
		{"ts": "1700000000.000220", "bot_id": "B0CI", "subtype": "bot_message", "username": "ci-bot", "text": "red :smile:", "blocks": map[string]any{"type": "surprise"}},
	}
	f.mu.Unlock()
	send(t, ws, map[string]any{"type": "app_mention", "channel": "C0GENERAL", "user": testOwner, "text": "<@U0BOT> :smile: see <https://a.b|x> &amp; `:smile:`", "ts": "1700000000.000300", "thread_ts": "1700000000.000200",
		"blocks": section(user("U0BOT"), words(" "), smile, words(" see "), map[string]any{"type": "link", "url": "https://a.b", "text": "x"}, words(" & "), code(":smile:"))}, "")
	eventually(t, "the mention", func() bool { return promptCount(apps) == 2 })
	p := lastPrompt(apps)
	if p.Text != "😄 see [x](https://a.b) & `:smile:`" || len(p.Others) != 3 {
		t.Fatalf("the mention reads %+v", p)
	}
	for i, want := range []string{"`:smile:` for @Markus 😄", "old :smile:", "red :smile:"} {
		if p.Others[i].Text != want {
			t.Fatalf("message %d of the thread reads %q, want %q", i, p.Others[i].Text, want)
		}
	}

	send(t, ws, map[string]any{"type": "app_mention", "channel": "C0GENERAL", "user": "U0ANNA", "text": "<@U0BOT> run it :smile:", "ts": "1700000000.000400",
		"blocks": section(user("U0BOT"), words(" run it "), smile)}, "")
	var ask posted
	eventually(t, "the request", func() bool {
		var ok bool
		ask, ok = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, requestApprove) })
		return ok
	})
	if !strings.Contains(ask.Blocks, "run it 😄") {
		t.Fatalf("the request reads %s", ask.Blocks)
	}
	click(t, ws, testOwner, ask.Channel, ask.TS, "", requestApprove, buttonValue(ask))
	eventually(t, "the approved turn", func() bool { return promptCount(apps) == 3 })
	if p := lastPrompt(apps); len(p.Others) != 1 || !strings.Contains(p.Others[0].Text, "run it 😄") {
		t.Fatalf("the approved request reads %+v", p)
	}
}

// A message that waits for its coder keeps its emoji through a restart, but
// is stored without its blocks.
func TestAWaitingMessageKeepsItsEmojiWithoutItsBlocks(t *testing.T) {
	dir := t.TempDir()
	f, apps := newFakeSlack(t), newFakeApps()
	twoCoders(apps)
	s := started(t, dir, f, apps, true)
	ws := f.waitConnected(t)
	eventually(t, "connected", func() bool { return s.Status().State == StateConnected })
	dm(t, ws, testOwner, "Geht gut :smile:", "1700000000.000100", "", map[string]any{"blocks": rich(part("rich_text_section", words("Geht gut "), emoji("smile", "1f604")))})
	var q posted
	eventually(t, "the question", func() bool {
		var ok bool
		q, ok = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, "coder-start-codex") })
		return ok
	})
	halt(s)
	held := false
	_ = filepath.WalkDir(dir, func(path string, e os.DirEntry, _ error) error {
		if e == nil || e.IsDir() {
			return nil
		}
		data, _ := os.ReadFile(path)
		held = held || strings.Contains(string(data), "Geht gut 😄")
		if strings.Contains(string(data), "rich_text") || strings.Contains(string(data), `"blocks"`) {
			t.Errorf("%s holds the blocks", path)
		}
		return nil
	})
	if !held {
		t.Error("no state file holds the waiting message")
	}
	again := New(dir, f.root(), apps)
	apps.kick = again.Kick
	again.Start()
	t.Cleanup(func() { halt(again) })
	ws = f.waitConnected(t)
	eventually(t, "connected again", func() bool { return again.Status().State == StateConnected })
	click(t, ws, testOwner, q.Channel, q.TS, q.Thread, string(chatbot.ActStart)+"codex", "1700000000.000100")
	eventually(t, "the assistant", func() bool { return promptCount(apps) == 1 })
	if p := lastPrompt(apps); p.Text != "Geht gut 😄" {
		t.Fatalf("the message went as %q", p.Text)
	}
}
