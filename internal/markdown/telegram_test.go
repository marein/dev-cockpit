package markdown

import (
	"strings"
	"testing"
)

func TestTelegramSpeaksTelegramsHTML(t *testing.T) {
	cases := []struct {
		name, src string
		want      []string
	}{
		{"bold italic strike code", "**bold**, *italic*, ~~gone~~ and `x := <1>`", []string{"<b>bold</b>, <i>italic</i>, <s>gone</s> and <code>x := &lt;1&gt;</code>"}},
		{"heading turns bold, strong inside stays one run", "## A **big** step", []string{"<b>A big step</b>"}},
		{"link", `[the "docs"](https://example.com/a?b=1&c=2)`, []string{`<a href="https://example.com/a?b=1&amp;c=2">the &quot;docs&quot;</a>`}},
		{"bare address", "see https://example.com now", []string{`see <a href="https://example.com">https://example.com</a> now`}},
		{"mail stays text", "<a@b.example>", []string{"a@b.example"}},
		{"a workspace path keeps its address beside the words", "[the proof](assistant-files/proof.txt)", []string{"the proof (assistant-files/proof.txt)"}},
		{"absolute workspace file", "[proof](/workspace/assistant-files/proof.txt)", []string{"proof (/workspace/assistant-files/proof.txt)"}},
		{"a script address opens nothing", "[click](javascript:alert(1))", []string{"click (javascript:alert(1))"}},
		{"lists", "- one\n- two\n  1. a\n  2. b", []string{"• one\n• two\n  1. a\n  2. b"}},
		{"quote, a quote in it flat", "> said\n>\n> > before", []string{"<blockquote>said\n&gt; before</blockquote>"}},
		{"code block", "```go\nfmt.Println(\"<b>\")\n```", []string{"<pre>fmt.Println(&quot;&lt;b&gt;&quot;)</pre>"}},
		{"raw html is text", "<b>not bold</b> & co", []string{"&lt;b&gt;not bold&lt;/b&gt; &amp; co"}},
		{"table", "| a | bb |\n|---|----|\n| ccc | d |", []string{"<pre>a   | bb\n----|---\nccc | d</pre>"}},
		{"rule", "a\n\n---\n\nb", []string{"a", "———", "b"}},
	}
	for _, c := range cases {
		got := Telegram(c.src, -1)
		if strings.Join(got, "\x00") != strings.Join(c.want, "\x00") {
			t.Errorf("%s: Telegram(%q) = %q, want %q", c.name, c.src, got, c.want)
		}
	}
}

func TestTelegramLeavesTheAskBlockOutAndTelegramPlainUndoesTheMarkup(t *testing.T) {
	got := Telegram("Pick one.\n\n```ask\nWhich?\n- a\n```\n\n```\nkept\n```", 0)
	if strings.Join(got, "\x00") != "Pick one.\x00<pre>kept</pre>" {
		t.Fatalf("got %q", got)
	}
	plain := TelegramPlain(`<b>bold</b> <a href="https://example.com/?a=1&amp;b=2">the docs</a> <a href="https://example.com">https://example.com</a> &lt;b&gt; &amp; &quot;`)
	if plain != `bold the docs (https://example.com/?a=1&b=2) https://example.com <b> & "` {
		t.Fatalf("plain is %q", plain)
	}
}
