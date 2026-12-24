package markdown

import (
	"slices"
	"strings"
	"testing"
)

func TestLinkSpacesBracketsOnlyLinksToFiles(t *testing.T) {
	files := []string{"up/Bild von iOS.jpg", "up/a  b   c.pdf", "up/Größe für Öl.png", "up/Bild (1) neu.jpg", "up/Kopie (2).jpg", "up/half (open.txt", "up/plain.png", "up/a b.png"}
	isFile := func(d string) bool { return slices.Contains(files, d) }
	for _, c := range []struct{ name, src, want string }{
		{"image", "Here: ![Bild von iOS](up/Bild von iOS.jpg)", "Here: ![Bild von iOS](<up/Bild von iOS.jpg>)"},
		{"several spaces", "[x](up/a  b   c.pdf)", "[x](<up/a  b   c.pdf>)"},
		{"umlauts", "[x](up/Größe für Öl.png)", "[x](<up/Größe für Öl.png>)"},
		{"parentheses", "[x](up/Bild (1) neu.jpg) (see) [y](up/Kopie (2).jpg)", "[x](<up/Bild (1) neu.jpg>) (see) [y](<up/Kopie (2).jpg>)"},
		{"one parenthesis", "[x](up/half (open.txt)", "[x](<up/half (open.txt>)"},
		{"title", `[x](up/a b.png "the (title)") [y]( up/a b.png 'two' ) [z](up/a b.png (three))`, `[x](<up/a b.png> "the (title)") [y]( <up/a b.png> 'two' ) [z](<up/a b.png> (three))`},
		{"list, quote, table, emphasis", "- **[x](up/a b.png)**\n\n> ![x](up/a b.png)\n\n| a |\n| - |\n| [x](up/a b.png) |", "- **[x](<up/a b.png>)**\n\n> ![x](<up/a b.png>)\n\n| a |\n| - |\n| [x](<up/a b.png>) |"},
		{"image in a link", "[![x](up/a b.png)](up/Bild von iOS.jpg) [![x](up/a b.png)](https://example.com)", "[![x](<up/a b.png>)](<up/Bild von iOS.jpg>) [![x](<up/a b.png>)](https://example.com)"},
		{"forms that are links already", `[x](up/a%20b.png) [x](<up/a b.png>) [x](up/plain.png "a title") [x](up/plain.png)`, ""},
		{"code", "`[x](up/a b.png)` and ``a ` [x](up/a b.png)``\n\n```\n[x](up/a b.png)\n```\n\n    [x](up/a b.png)", ""},
		{"no file", "[x](up/not there.png) [x](https://example.com/a b) f[0](a, b)", ""},
		{"no link", "x](up/a b.png) \\[x](up/a b.png) [x]\\(up/a b.png) [x](up/a\nb.png) [x](up/a b.png", ""},
		{"no link beside one", "x](up/a b.png) [x](up/a b.png)", "x](up/a b.png) [x](<up/a b.png>)"},
		{"html", "<a title=\"[x](up/a b.png)\">\n\nb <i title=\"[x](up/a b.png)\">", ""},
	} {
		want := c.want
		if want == "" {
			want = c.src
		}
		if got := LinkSpaces(c.src, isFile); got != want {
			t.Errorf("%s: got %q, want %q", c.name, got, want)
		}
	}
	all := LinkTargets(LinkSpaces("["+strings.Join(files, ") [")+")", isFile))
	if len(all) != 0 {
		t.Errorf("links out of nothing: %q", all)
	}
	src := ""
	for _, f := range files {
		src += "[x](" + f + ") "
	}
	if got := LinkTargets(LinkSpaces(src, isFile)); !slices.Equal(got, files) {
		t.Errorf("the links are %q", got)
	}
}
