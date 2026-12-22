package web

import (
	"html/template"
	"strings"
)

// quoteTag opens a quote in a user's words. @dc/chat-quote writes the bubble
// a sent message stands in until the server's arrives with the same tag, so
// the swap moves nothing.
const quoteTag = `<blockquote class="text-secondary my-1 py-1 ps-3 pe-2 dc-user-quote">`

// plainTextHTML renders a user message: the text is escaped and only its line
// breaks and its quotes become markup, so a prompt is always shown literally.
// A run of lines starting with ">" is a quote, the Markdown a quote taken
// from the thread is sent as, and the blank line that sets it apart in the
// text is left out, its box sets it apart on screen.
func plainTextHTML(text string) template.HTML {
	var b strings.Builder
	writeUserLines(&b, strings.Split(text, "\n"))
	return template.HTML(b.String())
}

func writeUserLines(b *strings.Builder, lines []string) {
	blocks := quoteBlocks(lines)
	for i, block := range blocks {
		if block.quote {
			b.WriteString(quoteTag)
			writeUserLines(b, block.lines)
			b.WriteString("</blockquote>")
			continue
		}
		plain := block.lines
		if i > 0 && len(plain) > 0 && plain[0] == "" {
			plain = plain[1:]
		}
		if i < len(blocks)-1 && len(plain) > 0 && plain[len(plain)-1] == "" {
			plain = plain[:len(plain)-1]
		}
		for n, line := range plain {
			if n > 0 {
				b.WriteString("<br>")
			}
			b.WriteString(template.HTMLEscapeString(line))
		}
	}
}

type userBlock struct {
	quote bool
	lines []string
}

func quoteBlocks(lines []string) []userBlock {
	var blocks []userBlock
	for _, line := range lines {
		rest, quoted := strings.CutPrefix(line, ">")
		if quoted {
			line = strings.TrimPrefix(rest, " ")
		}
		if n := len(blocks); n > 0 && blocks[n-1].quote == quoted {
			blocks[n-1].lines = append(blocks[n-1].lines, line)
			continue
		}
		blocks = append(blocks, userBlock{quote: quoted, lines: []string{line}})
	}
	return blocks
}
