package slack

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"unicode/utf8"
)

// block is one of Slack's layout blocks, or an element inside one.
type block map[string]any

func mrkdwnText(text string) block { return block{"type": "mrkdwn", "text": text} }

// plainText is a text of a button or a form, which Slack bounds by limit.
func plainText(text string, limit int) block {
	return block{"type": "plain_text", "text": cut(text, limit), "emoji": true}
}

func section(text string) block { return block{"type": "section", "text": mrkdwnText(text)} }

func contextLine(text string) block {
	return block{"type": "context", "elements": []block{mrkdwnText(text)}}
}

// button is a button that sends action with value when clicked, in style
// primary or danger, or the default where style is empty.
func button(label, action, value, style string) block {
	b := block{"type": "button", "text": plainText(label, 75), "action_id": action, "value": value}
	if style != "" {
		b["style"] = style
	}
	return b
}

func actions(id string, elements ...block) block {
	return block{"type": "actions", "block_id": id, "elements": elements}
}

// maxBlocks is what one message of Slack holds.
const maxBlocks = 50

// sections lays mrkdwn texts out in sections, split the way a long answer
// is, at most room of them, and says whether all of it fits.
func sections(texts []string, room int) ([]block, bool) {
	var out []block
	for _, text := range split(texts, sectionLimit) {
		out = append(out, section(text))
	}
	if len(out) > room {
		return out[:room], false
	}
	return out, true
}

// cut keeps the first limit characters of text, the last of them an
// ellipsis where text is longer.
func cut(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit-1]) + "…"
}

// shape is a short fingerprint of blocks, so a message is put in place again
// only where what it shows changed.
func shape(blocks []block) string {
	encoded, _ := json.Marshal(blocks)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:8])
}
