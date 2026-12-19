package slack

import (
	"strings"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/markdown"
)

// sectionLimit is what one section block of Slack holds.
const sectionLimit = 3000

// headlineRunes bounds the one line over a message.
const headlineRunes = 300

// piece is one Slack message: a small line before the text, the text, and a
// small line after it, each in mrkdwn.
type piece struct {
	head string
	text string
	tail string
}

// compose turns a message of the thread into the Slack messages it becomes,
// more than one where the text is longer than a message holds. A message
// with nothing to show becomes none. What the owner typed stays as typed,
// the page shows it as plain text too. An answer leaves out the ask block
// its questions come in, and an @name it writes that mention knows reaches
// whom it names.
func compose(m Message, mention func(string) (string, bool)) []piece {
	var blocks []string
	if m.Kind == KindAnswer {
		leave := -1
		if m.Ask != nil {
			leave = m.Ask.Fence
		}
		blocks = markdown.MrkdwnFor(m.Text, leave, mention)
	} else {
		blocks = markdown.Mrkdwn(m.Text)
	}
	head, tail := "", ""
	switch m.Kind {
	case KindTyped:
		blocks = nil
		if text := strings.TrimSpace(m.Text); text != "" {
			blocks = []string{markdown.MrkdwnEscape(text)}
		}
		head = "Written in the cockpit"
		if len(m.Files) > 0 {
			tail = "Files: " + markdown.MrkdwnEscape(strings.Join(m.Files, ", "))
		}
	case KindNote:
		if line := oneLine(m.Headline, headlineRunes); line != "" {
			blocks = append([]string{"*" + markdown.MrkdwnEscape(line) + "*"}, blocks...)
		}
	case KindAnswer:
		head = markdown.MrkdwnEscape(oneLine(m.Headline, headlineRunes))
		tail = markdown.MrkdwnEscape(oneLine(m.Ending, headlineRunes))
	}
	texts := split(blocks, sectionLimit)
	if len(texts) == 0 {
		if head == "" && tail == "" {
			return nil
		}
		texts = []string{""}
	}
	pieces := make([]piece, len(texts))
	for i, text := range texts {
		pieces[i].text = text
	}
	pieces[0].head = head
	pieces[len(pieces)-1].tail = tail
	return pieces
}

// split packs blocks into texts of at most limit characters, between blocks
// where it can, so a long answer breaks at a paragraph and never loses a
// word. A block too long for one text breaks between its lines, a code
// block opening its fence again in the next text.
func split(blocks []string, limit int) []string {
	var out []string
	var cur strings.Builder
	size := 0
	for _, block := range blocks {
		for _, part := range fit(block, limit) {
			n := utf8.RuneCountInString(part)
			if size > 0 && size+2+n > limit {
				out = append(out, cur.String())
				cur.Reset()
				size = 0
			}
			if size > 0 {
				cur.WriteString("\n\n")
				size += 2
			}
			cur.WriteString(part)
			size += n
		}
	}
	if size > 0 {
		out = append(out, cur.String())
	}
	return out
}

const fence = "```"

func fit(block string, limit int) []string {
	if utf8.RuneCountInString(block) <= limit {
		return []string{block}
	}
	code := strings.HasPrefix(block, fence+"\n") && strings.HasSuffix(block, fence)
	room := limit
	body := block
	if code {
		body = strings.TrimSuffix(strings.TrimPrefix(block, fence+"\n"), fence)
		room = limit - 2*len(fence) - 2
	}
	var parts []string
	var cur strings.Builder
	size := 0
	flush := func() {
		if size == 0 {
			return
		}
		text := strings.TrimSuffix(cur.String(), "\n")
		if code {
			text = fence + "\n" + text + "\n" + fence
		}
		parts = append(parts, text)
		cur.Reset()
		size = 0
	}
	for _, line := range strings.SplitAfter(body, "\n") {
		for _, chunk := range cutLine(line, room) {
			n := utf8.RuneCountInString(chunk)
			if size+n > room {
				flush()
			}
			cur.WriteString(chunk)
			size += n
		}
	}
	flush()
	return parts
}

// cutLine breaks a line longer than room at the last space that leaves more
// than half of it, else at room characters, never inside an entity or a link
// of Slack's.
func cutLine(line string, room int) []string {
	var out []string
	for utf8.RuneCountInString(line) > room {
		runes := []rune(line)
		at := room
		if space := strings.LastIndexByte(string(runes[:room]), ' '); space > 0 && utf8.RuneCountInString(line[:space]) > room/2 {
			at = utf8.RuneCountInString(line[:space]) + 1
		}
		head := string(runes[:at])
		if open := strings.LastIndexAny(head, "&<"); open > 0 && !strings.ContainsAny(head[open:], ";>") {
			head = head[:open]
			at = utf8.RuneCountInString(head)
		}
		out = append(out, head)
		line = string(runes[at:])
	}
	return append(out, line)
}
