package markdown

import (
	"strings"
	"testing"
)

func TestMrkdwnSpeaksSlacksMarkup(t *testing.T) {
	cases := []struct {
		name, src string
		want      []string
	}{
		{"bold italic strike code", "**bold**, *italic*, ~~gone~~ and `x := 1`", []string{"*bold*, _italic_, ~gone~ and `x := 1`"}},
		{"heading turns bold, strong inside stays one run", "## A **big** step", []string{"*A big step*"}},
		{"link", "[the docs](https://example.com/a?b=1&c=2)", []string{"<https://example.com/a?b=1&amp;c=2|the docs>"}},
		{"bare address", "see https://example.com now", []string{"see <https://example.com> now"}},
		{"mail", "<a@b.example>", []string{"<mailto:a@b.example|a@b.example>"}},
		{"a workspace path keeps its address beside the words", "[the proof](assistant-files/proof.txt)", []string{"the proof (assistant-files/proof.txt)"}},
		{"absolute workspace file", "[proof](/workspace/assistant-files/proof.txt)", []string{"proof (/workspace/assistant-files/proof.txt)"}},
		{"lists", "- one\n- two\n  1. a\n  2. b", []string{"• one\n• two\n  1. a\n  2. b"}},
		{"tasks", "- [x] done\n- [ ] open", []string{"• ☑ done\n• ☐ open"}},
		{"quote", "> said\n> twice", []string{"> said twice"}},
		{"code block", "```go\nfmt.Println(\"<b>\")\n```", []string{"```\nfmt.Println(\"&lt;b&gt;\")\n```"}},
		{"blocks apart", "one\n\ntwo", []string{"one", "two"}},
		{"no mention, no broadcast", "hi <!channel> and <@U123> & co", []string{"hi &lt;!channel&gt; and &lt;@U123&gt; &amp; co"}},
		{"table", "| a | bb |\n|---|----|\n| ccc | d |", []string{"```\na   | bb\n----|---\nccc | d\n```"}},
		{"rule", "a\n\n---\n\nb", []string{"a", "———", "b"}},
	}
	for _, c := range cases {
		got := Mrkdwn(c.src)
		if strings.Join(got, "\x00") != strings.Join(c.want, "\x00") {
			t.Errorf("%s: Mrkdwn(%q) = %q, want %q", c.name, c.src, got, c.want)
		}
	}
}

func TestMrkdwnForLeavesAFenceOutAndMentionsWhomItKnows(t *testing.T) {
	known := map[string]string{"anna-cockpit": "U0BOT2", "anna": "U0ANNA"}
	mention := func(name string) (string, bool) { id, ok := known[name]; return id, ok }
	src := "@anna-cockpit, take step 2. Ask @anna. @nobody and mail@anna.example stay, so do `@anna` and [@anna](https://example.com).\n\n```ask\nWhich?\n- a\n- b\n```\n\n```\n@anna\n```"
	got := MrkdwnFor(src, 0, mention)
	want := []string{"<@U0BOT2>, take step 2. Ask <@U0ANNA>. @nobody and <mailto:mail@anna.example|mail@anna.example> stay, so do `@anna` and <https://example.com|@anna>.", "```\n@anna\n```"}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("got %q, want %q", got, want)
	}
}
