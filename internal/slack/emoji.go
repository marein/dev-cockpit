package slack

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/markdown"
)

// richElement is a block of a message or an element in it, with the fields
// withEmoji reads.
type richElement struct {
	Type     string        `json:"type"`
	Name     string        `json:"name"`
	Unicode  string        `json:"unicode"`
	Text     string        `json:"text"`
	Elements []richElement `json:"elements"`
}

// withEmoji is a message's text with its emoji as characters. The text holds
// an emoji as its shortcode, which reads the same when typed in code, only the
// rich text blocks tell them apart. The text also holds marks the blocks lack,
// so shortcodes are matched by name and order, never by offset. A name that
// does not occur equally often in both keeps its shortcodes, and so does an
// emoji without a character.
func withEmoji(text string, blocks json.RawMessage) string {
	if len(blocks) == 0 || !strings.Contains(text, ":") {
		return text
	}
	var message []richElement
	// Blocks of an unknown shape decode as far as they fit.
	_ = json.Unmarshal(blocks, &message)
	var leaves []richElement
	for _, b := range message {
		if b.Type == "rich_text" {
			leaves = richLeaves(leaves, b.Elements)
		}
	}
	var names []string
	known := map[string]bool{}
	for _, l := range leaves {
		if name := emojiName(l); name != "" && !known[name] {
			known[name] = true
			names = append(names, regexp.QuoteMeta(name))
		}
	}
	if len(names) == 0 {
		return text
	}
	// A link or a mention is matched whole, so a shortcode in it does not count.
	shortcode, err := regexp.Compile(`<[^<>]*>|:(` + strings.Join(names, "|") + `)(?:::skin-tone-[2-6](?:-[2-6])?)?:`)
	if err != nil {
		return text
	}
	// drawn holds per name the character of each shortcode in order, empty for
	// one that stays.
	drawn := map[string][]string{}
	for _, l := range leaves {
		if name := emojiName(l); name != "" {
			drawn[name] = append(drawn[name], emojiCharacter(l.Unicode))
			continue
		}
		for _, m := range shortcode.FindAllStringSubmatch(markdown.MrkdwnEscape(l.Text), -1) {
			drawn[m[1]] = append(drawn[m[1]], "")
		}
	}
	count := map[string]int{}
	for _, m := range shortcode.FindAllStringSubmatch(text, -1) {
		count[m[1]]++
	}
	seen := map[string]int{}
	return shortcode.ReplaceAllStringFunc(text, func(code string) string {
		name := shortcode.FindStringSubmatch(code)[1]
		if name == "" || count[name] != len(drawn[name]) {
			return code
		}
		seen[name]++
		if character := drawn[name][seen[name]-1]; character != "" {
			return markdown.MrkdwnEscape(character)
		}
		return code
	})
}

// richLeaves appends the emoji and texts under elements in their order.
func richLeaves(leaves, elements []richElement) []richElement {
	for _, e := range elements {
		if e.Type == "emoji" || e.Type == "text" {
			leaves = append(leaves, e)
		}
		leaves = richLeaves(leaves, e.Elements)
	}
	return leaves
}

// emojiName is an emoji's name without its skin tone, wave for
// wave::skin-tone-2, and empty for any other element.
func emojiName(e richElement) string {
	if e.Type != "emoji" {
		return ""
	}
	name, _, _ := strings.Cut(e.Name, "::")
	return name
}

// emojiCharacter decodes an emoji's code points, in hex and joined by
// hyphens. It is empty for invalid ones and for a custom emoji, which has none.
func emojiCharacter(points string) string {
	var out strings.Builder
	for _, point := range strings.Split(points, "-") {
		n, err := strconv.ParseUint(point, 16, 32)
		if err != nil || !utf8.ValidRune(rune(n)) || unicode.IsControl(rune(n)) {
			return ""
		}
		out.WriteRune(rune(n))
	}
	return out.String()
}
