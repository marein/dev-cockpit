package markdown

import (
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// Telegram is Markdown in the HTML Telegram's Bot API parses, one entry per
// top level block, so a caller that splits a long text splits it between
// blocks, without the top level fenced block at index leave, as Fences
// counts them. Telegram reads &, < and > as markup, they are escaped in
// every piece of text. A heading turns bold, a table and a code block turn
// into a pre block, a list into lines with bullets, and a link keeps its
// address only where Telegram opens it.
func Telegram(src string, leave int) []string {
	source := []byte(src)
	var out []string
	fence := 0
	for n := gfm.Parser().Parse(text.NewReader(source)).FirstChild(); n != nil; n = n.NextSibling() {
		if n.Kind() == ast.KindFencedCodeBlock {
			fence++
			if fence-1 == leave {
				continue
			}
		}
		if block := strings.TrimRight(telegramBlock(n, source, false), "\n "); strings.TrimSpace(block) != "" {
			out = append(out, block)
		}
	}
	return out
}

// TelegramEscape is text as Telegram's HTML reads it, inside an attribute
// too.
func TelegramEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// TelegramFence is how Telegram's HTML holds a code block.
const (
	TelegramFenceOpen  = "<pre>"
	TelegramFenceClose = "</pre>"
)

var (
	telegramLink = regexp.MustCompile(`<a href="([^"]*)">(.*?)</a>`)
	telegramTag  = regexp.MustCompile(`<[^>]*>`)
)

// TelegramPlain is Telegram's HTML s as plain text: the tags gone, a link's
// address beside its words and the entities as the characters they stand
// for.
func TelegramPlain(s string) string {
	s = telegramLink.ReplaceAllStringFunc(s, func(m string) string {
		parts := telegramLink.FindStringSubmatch(m)
		if label := telegramTag.ReplaceAllString(parts[2], ""); label != parts[1] {
			return parts[2] + " (" + parts[1] + ")"
		}
		return parts[1]
	})
	return html.UnescapeString(telegramTag.ReplaceAllString(s, ""))
}

// telegramBlock writes a block, quoted where it stands in a quote already,
// whose blockquote Telegram does not nest.
func telegramBlock(n ast.Node, source []byte, quoted bool) string {
	switch node := n.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		return telegramInline(n, source, false)
	case *ast.Heading:
		return "<b>" + strings.TrimSpace(telegramInline(n, source, true)) + "</b>"
	case *ast.ThematicBreak:
		return "———"
	case *ast.FencedCodeBlock, *ast.CodeBlock, *ast.HTMLBlock:
		var b strings.Builder
		lines := n.Lines()
		for i := 0; i < lines.Len(); i++ {
			line := lines.At(i)
			b.Write(line.Value(source))
		}
		if block, ok := node.(*ast.HTMLBlock); ok {
			if block.HasClosure() {
				b.Write(block.ClosureLine.Value(source))
			}
			return TelegramEscape(strings.TrimRight(b.String(), "\n"))
		}
		return telegramPre(b.String())
	case *ast.Blockquote:
		inner := telegramChildren(n, source, "\n", true)
		if quoted {
			lines := strings.Split(inner, "\n")
			for i, line := range lines {
				lines[i] = "&gt; " + line
			}
			return strings.Join(lines, "\n")
		}
		return "<blockquote>" + inner + "</blockquote>"
	case *ast.List:
		return telegramList(node, source, quoted)
	case *east.Table:
		return telegramPre(tableGrid(node, source))
	}
	return telegramChildren(n, source, "\n", quoted)
}

func telegramChildren(n ast.Node, source []byte, sep string, quoted bool) string {
	var parts []string
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		parts = append(parts, strings.TrimRight(telegramBlock(c, source, quoted), "\n"))
	}
	return strings.Join(parts, sep)
}

func telegramPre(code string) string {
	return TelegramFenceOpen + TelegramEscape(strings.TrimRight(code, "\n")) + TelegramFenceClose
}

func telegramList(list *ast.List, source []byte, quoted bool) string {
	var lines []string
	number := list.Start
	for item := list.FirstChild(); item != nil; item = item.NextSibling() {
		marker := "•"
		if list.IsOrdered() {
			marker = strconv.Itoa(number) + "."
			number++
		}
		pad := strings.Repeat(" ", utf8.RuneCountInString(marker)+1)
		for i, line := range strings.Split(telegramChildren(item, source, "\n", quoted), "\n") {
			if i == 0 {
				lines = append(lines, marker+" "+line)
			} else {
				lines = append(lines, pad+line)
			}
		}
	}
	return strings.Join(lines, "\n")
}

// telegramInline writes an inline run. bold says the run stands bold
// already, a heading's.
func telegramInline(parent ast.Node, source []byte, bold bool) string {
	var b strings.Builder
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		switch node := n.(type) {
		case *ast.Text:
			b.WriteString(TelegramEscape(string(words(node, source))))
			if node.HardLineBreak() {
				b.WriteByte('\n')
			} else if node.SoftLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.WriteString(TelegramEscape(string(node.Value)))
		case *ast.CodeSpan:
			b.WriteString("<code>" + TelegramEscape(plainInline(node, source)) + "</code>")
		case *ast.Emphasis:
			strong := node.Level >= 2
			inner := telegramInline(node, source, bold || strong)
			switch {
			case strong && bold:
				b.WriteString(inner)
			case strong:
				b.WriteString("<b>" + inner + "</b>")
			default:
				b.WriteString("<i>" + inner + "</i>")
			}
		case *east.Strikethrough:
			b.WriteString("<s>" + telegramInline(node, source, bold) + "</s>")
		case *ast.Link:
			b.WriteString(telegramAnchor(string(node.Destination), telegramInline(node, source, bold)))
		case *ast.Image:
			b.WriteString(telegramAnchor(string(node.Destination), TelegramEscape(plainInline(node, source))))
		case *ast.AutoLink:
			b.WriteString(telegramAnchor(string(node.URL(source)), TelegramEscape(string(node.Label(source)))))
		case *ast.RawHTML:
			for i := 0; i < node.Segments.Len(); i++ {
				segment := node.Segments.At(i)
				b.WriteString(TelegramEscape(string(segment.Value(source))))
			}
		case *east.TaskCheckBox:
			if node.IsChecked {
				b.WriteString("☑ ")
			} else {
				b.WriteString("☐ ")
			}
		default:
			b.WriteString(telegramInline(n, source, bold))
		}
	}
	return b.String()
}

// telegramAnchor is a link Telegram opens where the address is an http or
// https one, and the words with the address beside them otherwise, a path
// in the workspace say.
func telegramAnchor(address, label string) string {
	scheme, _, _ := strings.Cut(strings.ToLower(address), ":")
	escaped := TelegramEscape(address)
	if scheme != "http" && scheme != "https" {
		if label == "" || label == escaped {
			return escaped
		}
		return label + " (" + escaped + ")"
	}
	if label == "" {
		label = escaped
	}
	return `<a href="` + escaped + `">` + label + "</a>"
}
