package markdown

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// Mrkdwn is Markdown in Slack's mrkdwn, one entry per top level block, so a
// caller that splits a long text splits it between blocks. Slack reads &, <
// and > as its own markup, they are escaped in every piece of text, code
// included, so nothing a text holds forms a link, a mention or a broadcast.
// A heading turns bold, a table and a code block turn into a code block, a
// link only keeps its address where Slack can open it.
func Mrkdwn(src string) []string { return MrkdwnFor(src, -1, nil) }

// MrkdwnFor is Mrkdwn without the top level fenced block at index leave, as
// Fences counts them, and with every @name in the text that mention knows
// as Slack's mention of whom it names, the id mention answers. A name it
// does not know stays the text it was, and so does one in code.
func MrkdwnFor(src string, leave int, mention func(name string) (string, bool)) []string {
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
		if block := strings.TrimRight(mrkdwnBlock(n, source, mention), "\n "); strings.TrimSpace(block) != "" {
			out = append(out, block)
		}
	}
	return out
}

var atName = regexp.MustCompile(`(^|[^A-Za-z0-9_@./-])@([A-Za-z0-9][A-Za-z0-9._-]*)`)

// mentions writes every @name of an escaped text that mention knows as
// Slack's mention. A dot or a dash that ends the name ends the sentence.
func mentions(escaped string, mention func(string) (string, bool)) string {
	if mention == nil || !strings.Contains(escaped, "@") {
		return escaped
	}
	return atName.ReplaceAllStringFunc(escaped, func(m string) string {
		parts := atName.FindStringSubmatch(m)
		name := strings.TrimRight(parts[2], ".-_")
		id, ok := mention(name)
		if !ok {
			return m
		}
		return parts[1] + "<@" + id + ">" + parts[2][len(name):]
	})
}

func MrkdwnEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func mrkdwnBlock(n ast.Node, source []byte, mention func(string) (string, bool)) string {
	switch node := n.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		return mrkdwnInline(n, source, false, mention)
	case *ast.Heading:
		return "*" + strings.TrimSpace(mrkdwnInline(n, source, true, mention)) + "*"
	case *ast.ThematicBreak:
		return "———"
	case *ast.FencedCodeBlock, *ast.CodeBlock, *ast.HTMLBlock:
		var b strings.Builder
		lines := n.Lines()
		for i := 0; i < lines.Len(); i++ {
			line := lines.At(i)
			b.Write(line.Value(source))
		}
		if html, ok := node.(*ast.HTMLBlock); ok && html.HasClosure() {
			b.Write(html.ClosureLine.Value(source))
		}
		if _, ok := node.(*ast.HTMLBlock); ok {
			return MrkdwnEscape(strings.TrimRight(b.String(), "\n"))
		}
		return mrkdwnFence(b.String())
	case *ast.Blockquote:
		lines := strings.Split(mrkdwnChildren(n, source, "\n", mention), "\n")
		for i, line := range lines {
			lines[i] = "> " + line
		}
		return strings.Join(lines, "\n")
	case *ast.List:
		return mrkdwnList(node, source, mention)
	case *east.Table:
		return mrkdwnTable(node, source)
	}
	return mrkdwnChildren(n, source, "\n", mention)
}

func mrkdwnChildren(n ast.Node, source []byte, sep string, mention func(string) (string, bool)) string {
	var parts []string
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		parts = append(parts, strings.TrimRight(mrkdwnBlock(c, source, mention), "\n"))
	}
	return strings.Join(parts, sep)
}

func mrkdwnFence(code string) string {
	if !strings.HasSuffix(code, "\n") {
		code += "\n"
	}
	return "```\n" + MrkdwnEscape(code) + "```"
}

func mrkdwnList(list *ast.List, source []byte, mention func(string) (string, bool)) string {
	var lines []string
	number := list.Start
	for item := list.FirstChild(); item != nil; item = item.NextSibling() {
		marker := "•"
		if list.IsOrdered() {
			marker = strconv.Itoa(number) + "."
			number++
		}
		pad := strings.Repeat(" ", utf8.RuneCountInString(marker)+1)
		for i, line := range strings.Split(mrkdwnChildren(item, source, "\n", mention), "\n") {
			if i == 0 {
				lines = append(lines, marker+" "+line)
			} else {
				lines = append(lines, pad+line)
			}
		}
	}
	return strings.Join(lines, "\n")
}

// mrkdwnTable lines the cells up in a code block: Slack draws no table, a
// monospaced grid is the one way its columns stay readable.
func mrkdwnTable(table *east.Table, source []byte) string {
	return mrkdwnFence(tableGrid(table, source))
}

// tableGrid is a table's cells lined up in monospaced columns, a rule under
// its head, for a chat that draws no table.
func tableGrid(table *east.Table, source []byte) string {
	var rows [][]string
	var widths []int
	for row := table.FirstChild(); row != nil; row = row.NextSibling() {
		var cells []string
		for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
			value := strings.TrimSpace(plainInline(cell, source))
			if len(widths) <= len(cells) {
				widths = append(widths, 0)
			}
			widths[len(cells)] = max(widths[len(cells)], utf8.RuneCountInString(value))
			cells = append(cells, value)
		}
		rows = append(rows, cells)
	}
	var b strings.Builder
	for i, cells := range rows {
		for j, cell := range cells {
			if j > 0 {
				b.WriteString(" | ")
			}
			b.WriteString(cell)
			if j < len(cells)-1 {
				b.WriteString(strings.Repeat(" ", widths[j]-utf8.RuneCountInString(cell)))
			}
		}
		b.WriteByte('\n')
		if i == 0 {
			for j, w := range widths {
				if j > 0 {
					b.WriteString("-|-")
				}
				b.WriteString(strings.Repeat("-", w))
			}
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// plainInline is the words of an inline run without markup, for a table
// cell, whose code block shows marks as they are.
func plainInline(n ast.Node, source []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := c.(type) {
		case *ast.Text:
			b.Write(words(node, source))
		case *ast.String:
			b.Write(node.Value)
		case *ast.AutoLink:
			b.Write(node.URL(source))
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

// mrkdwnInline writes an inline run. bold says the run stands bold already,
// a heading's, where a strong emphasis inside would close it early.
func mrkdwnInline(parent ast.Node, source []byte, bold bool, mention func(string) (string, bool)) string {
	var b strings.Builder
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		switch node := n.(type) {
		case *ast.Text:
			b.WriteString(mentions(MrkdwnEscape(string(words(node, source))), mention))
			if node.HardLineBreak() {
				b.WriteByte('\n')
			} else if node.SoftLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.WriteString(MrkdwnEscape(string(node.Value)))
		case *ast.CodeSpan:
			b.WriteString("`" + MrkdwnEscape(plainInline(node, source)) + "`")
		case *ast.Emphasis:
			strong := node.Level >= 2
			inner := mrkdwnInline(node, source, bold || strong, mention)
			switch {
			case strong && bold:
				b.WriteString(inner)
			case strong:
				b.WriteString("*" + inner + "*")
			default:
				b.WriteString("_" + inner + "_")
			}
		case *east.Strikethrough:
			b.WriteString("~" + mrkdwnInline(node, source, bold, mention) + "~")
		case *ast.Link:
			b.WriteString(MrkdwnLink(string(node.Destination), mrkdwnInline(node, source, bold, nil)))
		case *ast.Image:
			b.WriteString(MrkdwnLink(string(node.Destination), MrkdwnEscape(plainInline(node, source))))
		case *ast.AutoLink:
			address := string(node.URL(source))
			if node.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(address), "mailto:") {
				address = "mailto:" + address
			}
			b.WriteString(MrkdwnLink(address, MrkdwnEscape(string(node.Label(source)))))
		case *ast.RawHTML:
			for i := 0; i < node.Segments.Len(); i++ {
				segment := node.Segments.At(i)
				b.WriteString(MrkdwnEscape(string(segment.Value(source))))
			}
		case *east.TaskCheckBox:
			if node.IsChecked {
				b.WriteString("☑ ")
			} else {
				b.WriteString("☐ ")
			}
		default:
			b.WriteString(mrkdwnInline(n, source, bold, mention))
		}
	}
	return b.String()
}

// MrkdwnLink is a link Slack opens where the address is one it can open, an
// http, https or mailto address, and the words with the address beside them
// otherwise, a path in the workspace say.
func MrkdwnLink(address, label string) string {
	scheme, _, _ := strings.Cut(strings.ToLower(address), ":")
	if scheme != "http" && scheme != "https" && scheme != "mailto" {
		if label == "" || label == MrkdwnEscape(address) {
			return MrkdwnEscape(address)
		}
		return label + " (" + MrkdwnEscape(address) + ")"
	}
	target := strings.NewReplacer("&", "&amp;", "<", "%3C", ">", "%3E", "|", "%7C", " ", "%20").Replace(address)
	if label == "" || label == MrkdwnEscape(address) {
		return "<" + target + ">"
	}
	return "<" + target + "|" + label + ">"
}
