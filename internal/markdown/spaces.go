package markdown

import (
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// maxDestination is the longest path Linux takes.
const maxDestination = 4096

var destinationTitle = regexp.MustCompile(`^(.*?)[ \t]+(?:"[^"]*"|'[^']*'|\([^()]*\))$`)

// spacedLink is a possible link to a file with spaces in its path: mark is the
// offset of its "](", from and to bound the destination.
type spacedLink struct{ mark, from, to int }

// LinkSpaces puts the destination of a link or an image between < and > where
// it holds spaces and isFile knows it. Without them Markdown reads no link
// there. Everything else stays as written, code too.
func LinkSpaces(src string, isFile func(destination string) bool) string {
	links := spacedLinks(src, isFile)
	if len(links) == 0 {
		return src
	}
	marks := make([]int, len(links))
	for i, link := range links {
		marks[i] = link.mark
	}
	links = only(links, inText(src, marks), true)
	// A mark that is still text after its destination got its brackets belongs to
	// no link, its "[" is missing or escaped.
	out, marks := bracketed(src, links)
	links = only(links, inText(out, marks), false)
	out, _ = bracketed(src, links)
	return out
}

func spacedLinks(src string, isFile func(string) bool) []spacedLink {
	var out []spacedLink
	for at := 0; ; {
		i := strings.Index(src[at:], "](")
		if i < 0 {
			return out
		}
		mark := at + i
		at = mark + len("](")
		rest := src[at:min(len(src), at+maxDestination)]
		if end := strings.IndexAny(rest, "\r\n"); end >= 0 {
			rest = rest[:end]
		}
		if end := strings.Index(rest, "]("); end >= 0 {
			rest = rest[:end]
		}
		for end := range len(rest) {
			if rest[end] != ')' {
				continue
			}
			if from, to, ok := spacedDestination(rest[:end], isFile); ok {
				out = append(out, spacedLink{mark: mark, from: at + from, to: at + to})
				break
			}
		}
	}
}

// spacedDestination finds the path of a file between a link's parentheses,
// without the title after it.
func spacedDestination(inside string, isFile func(string) bool) (from, to int, ok bool) {
	path := strings.Trim(inside, " \t")
	from = strings.Index(inside, path)
	paths := []string{path}
	if m := destinationTitle.FindStringSubmatch(path); m != nil {
		paths = append(paths, m[1])
	}
	for _, path := range paths {
		if strings.ContainsAny(path, " \t") && !strings.ContainsAny(path, `<>\`) && isFile(path) {
			return from, from + len(path), true
		}
	}
	return 0, 0, false
}

// inText says for each offset in src, in rising order, whether it stands in
// text, outside code and outside the syntax of a link.
func inText(src string, offsets []int) []bool {
	out := make([]bool, len(offsets))
	_ = ast.Walk(gfm.Parser().Parse(text.NewReader([]byte(src))), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if n.Kind() == ast.KindCodeSpan {
			return ast.WalkSkipChildren, nil
		}
		if words, ok := n.(*ast.Text); ok && entering {
			i, _ := slices.BinarySearch(offsets, words.Segment.Start)
			for ; i < len(offsets) && offsets[i] < words.Segment.Stop; i++ {
				out[i] = true
			}
		}
		return ast.WalkContinue, nil
	})
	return out
}

func only(links []spacedLink, is []bool, want bool) []spacedLink {
	var out []spacedLink
	for i, link := range links {
		if is[i] == want {
			out = append(out, link)
		}
	}
	return out
}

// bracketed returns src with the destination of every link in brackets, and the
// offsets of the links' marks in it.
func bracketed(src string, links []spacedLink) (string, []int) {
	var b strings.Builder
	var marks []int
	at := 0
	for _, link := range links {
		marks = append(marks, b.Len()+link.mark-at)
		b.WriteString(src[at:link.from] + "<" + src[link.from:link.to] + ">")
		at = link.to
	}
	b.WriteString(src[at:])
	return b.String(), marks
}
