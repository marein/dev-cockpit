package chatbot

import (
	"strings"
	"unicode/utf8"
)

// Fence is how a platform's markup opens and closes a code block, so a code
// block cut in two opens it again in the next text.
type Fence struct{ Open, Close string }

// Split packs blocks into texts of at most limit characters, between blocks
// where it can, so a long answer breaks at a paragraph and never loses a
// word. A block too long for one text breaks between its lines, a code
// block opening its fence again in the next text.
func Split(blocks []string, limit int, fence Fence) []string {
	var out []string
	var cur strings.Builder
	size := 0
	for _, block := range blocks {
		for _, part := range fit(block, limit, fence) {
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

func fit(block string, limit int, fence Fence) []string {
	if utf8.RuneCountInString(block) <= limit {
		return []string{block}
	}
	code := len(block) >= len(fence.Open)+len(fence.Close) && strings.HasPrefix(block, fence.Open) && strings.HasSuffix(block, fence.Close)
	room := limit
	body := block
	if code {
		body = block[len(fence.Open) : len(block)-len(fence.Close)]
		room = limit - utf8.RuneCountInString(fence.Open) - utf8.RuneCountInString(fence.Close)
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
			text = fence.Open + text + fence.Close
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
// than half of it, else at room characters, never inside an entity or a tag
// of the markup, which both open with & or < and close with ; or >.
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
