package web

import "testing"

func TestPlainTextHTMLShowsQuotesAsQuotes(t *testing.T) {
	q := func(inner string) string { return quoteTag + inner + "</blockquote>" }
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"plain words as before", "a <b>\n\nc & d", "a &lt;b&gt;<br><br>c &amp; d"},
		{"a quote and the reply under it", "> first\n> second\n\nmy reply", q("first<br>second") + "my reply"},
		{"a reply above the quote", "look\n\n> quoted", "look" + q("quoted")},
		{"a blank line inside the quote", "> one\n>\n> two", q("one<br><br>two")},
		{"two quotes in a row", "> one\n\n> two\n\nboth", q("one") + q("two") + "both"},
		{"a quote in a quote", "> > inner\n> outer", q(q("inner") + "outer")},
		{"no space after the mark", ">tight", q("tight")},
		{"the quote is escaped too", "> <script>x</script>", q("&lt;script&gt;x&lt;/script&gt;")},
		{"a mark inside a line is text", "a > b", "a &gt; b"},
		{"two blank lines keep one", "> q\n\n\nreply", q("q") + "<br>reply"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := string(plainTextHTML(tc.in)); got != tc.want {
				t.Errorf("plainTextHTML(%q)\n got %s\nwant %s", tc.in, got, tc.want)
			}
		})
	}
}
