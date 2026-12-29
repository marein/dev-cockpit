package slack

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/markdown"
)

const workingMark = "hourglass_flowing_sand"

func (r *session) Judge(err error) (chatbot.Fault, time.Duration) {
	code := codeOf(err)
	var slow *limited
	switch {
	case refusedToken(err):
		return chatbot.FaultStop, 0
	case code == "channel_not_found", code == "not_in_channel", code == "is_archived", code == "restricted_action", code == "cannot_reply_to_message":
		return chatbot.FaultLost, 0
	case code != "" && !strings.HasPrefix(code, "status 5") && code != "internal_error" && code != "fatal_error" &&
		code != "service_unavailable" && code != "request_timeout":
		return chatbot.FaultRefused, 0
	case errors.As(err, &slow):
		return chatbot.FaultAgain, slow.wait
	}
	return chatbot.FaultAgain, 0
}

func (r *session) Halt() {
	wait := time.Duration(0)
	r.failed(&stopped{words: "Slack refused the bot token. Paste a new one.", at: AtBot}, &wait)
}

// formatRefused is a refusal of the blocks, which the text alone mends.
func formatRefused(code string) bool {
	switch code {
	case "invalid_blocks", "invalid_blocks_format", "msg_blocks_too_long", "too_many_blocks", "invalid_arguments", "msg_too_long", "no_text":
		return true
	}
	return false
}

// Post sends one piece into a thread and answers its ts.
func (r *session) Post(t chatbot.Tie, p chatbot.Piece) (string, error) {
	var blocks []block
	var lines []string
	add := func(text string, b func(string) block) {
		if text != "" {
			blocks, lines = append(blocks, b(text)), append(lines, text)
		}
	}
	add(p.Head, contextLine)
	for _, q := range p.Quotes {
		blocks = append(blocks, quoteBlock(q))
		lines = append(lines, markdown.MrkdwnEscape(q.Of)+":\n> "+strings.ReplaceAll(markdown.MrkdwnEscape(q.Text), "\n", "\n> "))
		add(q.Reply, section)
	}
	add(p.Text, section)
	add(p.Tail, contextLine)
	return r.send(t.Channel, t.Thread, "", strings.Join(lines, "\n"), blocks)
}

// send posts blocks into a thread, or in place of the message ts, and
// answers the message's ts. Slack refusing the blocks gets the text alone,
// plain.
func (r *session) send(channel, thread, ts, text string, blocks []block) (string, error) {
	encoded, _ := json.Marshal(blocks)
	method := "chat.postMessage"
	fields := url.Values{"channel": {channel}, "text": {text}, "blocks": {string(encoded)}, "unfurl_links": {"false"}, "unfurl_media": {"false"}}
	if ts != "" {
		method = "chat.update"
		fields.Set("ts", ts)
	} else if thread != "" {
		fields.Set("thread_ts", thread)
	}
	var answer struct {
		TS string `json:"ts"`
	}
	err := r.api.call(r.ctx, method, r.tokens.Bot, fields, &answer)
	if err != nil && formatRefused(codeOf(err)) {
		fields.Set("blocks", "[]")
		if ts == "" {
			fields.Del("blocks")
		}
		fields.Set("mrkdwn", "false")
		err = r.api.call(r.ctx, method, r.tokens.Bot, fields, &answer)
	}
	if err != nil {
		return "", err
	}
	return answer.TS, nil
}

func (r *session) Note(c chatbot.Click, words string) {
	fields := url.Values{"channel": {c.Channel}, "user": {c.User}, "text": {words}}
	if c.Thread != "" {
		fields.Set("thread_ts", c.Thread)
	}
	if err := r.api.call(r.ctx, "chat.postEphemeral", r.tokens.Bot, fields, nil); err != nil {
		log.Printf("slack: a note to one person could not be posted: %v", err)
		r.bot.Failed(c.Channel, c.Thread, err)
	}
}

// Mark adds or removes the working mark. A mark that already stands, or is
// already gone, is what was asked for.
func (r *session) Mark(t chatbot.Tie, ts string, on bool) error {
	method := "reactions.remove"
	if on {
		method = "reactions.add"
	}
	err := r.api.call(r.ctx, method, r.tokens.Bot, url.Values{"channel": {t.Channel}, "timestamp": {ts}, "name": {workingMark}}, nil)
	switch codeOf(err) {
	case "already_reacted", "no_reaction", "message_not_found":
		return nil
	}
	return err
}

type block map[string]any

func mrkdwnText(text string) block { return block{"type": "mrkdwn", "text": text} }

// plainText is a text of a button or a form, which Slack bounds by limit.
func plainText(text string, limit int) block {
	return block{"type": "plain_text", "text": chatbot.Cut(text, limit), "emoji": true}
}

func section(text string) block { return block{"type": "section", "text": mrkdwnText(text)} }

// quoteBlock is a quoted passage under the name of its author or file. mrkdwn
// has no escape for * _ ~ and `, a rich text block shows them as typed.
func quoteBlock(q chatbot.Quote) block {
	words := func(kind, text string) block {
		return block{"type": kind, "elements": []block{{"type": "text", "text": text}}}
	}
	return block{"type": "rich_text", "elements": []block{words("rich_text_section", q.Of+":"), words("rich_text_quote", q.Text)}}
}

func contextLine(text string) block {
	return block{"type": "context", "elements": []block{mrkdwnText(text)}}
}

func button(label string, action chatbot.Act, value, style string) block {
	b := block{"type": "button", "text": plainText(label, 75), "action_id": action, "value": value}
	if style != "" {
		b["style"] = style
	}
	return b
}

func actions(id string, elements ...block) block {
	return block{"type": "actions", "block_id": id, "elements": elements}
}

const maxBlocks = 50

// sections lays mrkdwn texts out in sections, split the way a long answer
// is, at most room of them, and says whether all of it fits.
func sections(texts []string, room int) ([]block, bool) {
	var out []block
	for _, text := range chatbot.Split(texts, sectionLimit, mrkdwnFence) {
		out = append(out, section(text))
	}
	if len(out) > room {
		return out[:room], false
	}
	return out, true
}

// shape is a short fingerprint of blocks, so a message is put in place again
// only where what it shows changed.
func shape(blocks []block) string {
	encoded, _ := json.Marshal(blocks)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:8])
}

const sectionLimit = 3000

const fence = "```"

var mrkdwnFence = chatbot.Fence{Open: fence + "\n", Close: "\n" + fence}

// Compose turns a message into mrkdwn posts. What the owner typed stays as
// typed, the page shows it as plain text too, and what it quotes stands above
// it. An answer leaves out its ask block, and an @name it writes that a member
// goes by reaches them.
func (r *session) Compose(m chatbot.Message) []chatbot.Piece {
	var blocks []string
	if m.Kind == chatbot.KindAnswer {
		leave := -1
		if m.Ask != nil {
			leave = m.Ask.Fence
		}
		blocks = markdown.MrkdwnFor(m.Text, leave, r.mention)
	} else {
		blocks = markdown.Mrkdwn(m.Text)
	}
	head, tail := "", ""
	switch m.Kind {
	case chatbot.KindTyped:
		blocks = nil
		if text := strings.TrimSpace(m.Text); text != "" {
			blocks = []string{markdown.MrkdwnEscape(text)}
		}
		head = markdown.MrkdwnEscape(chatbot.Written(m))
	case chatbot.KindNote:
		if line := chatbot.OneLine(m.Headline, chatbot.HeadlineRunes); line != "" {
			blocks = append([]string{"*" + markdown.MrkdwnEscape(line) + "*"}, blocks...)
		}
	case chatbot.KindAnswer:
		head = markdown.MrkdwnEscape(chatbot.OneLine(m.Headline, chatbot.HeadlineRunes))
		tail = markdown.MrkdwnEscape(chatbot.OneLine(m.Ending, chatbot.HeadlineRunes))
	}
	texts := chatbot.Split(blocks, sectionLimit, mrkdwnFence)
	if len(texts) == 0 && head == "" && tail == "" {
		return nil
	}
	pieces := pack(m.Quotes, texts)
	pieces[0].Head = head
	pieces[len(pieces)-1].Tail = tail
	if len(m.Files) > 0 {
		pieces = append(pieces, chatbot.Piece{Files: m.Files})
	}
	return pieces
}

func (r *session) Escape(text string) string { return markdown.MrkdwnEscape(text) }

// pack puts quotes with their replies, then texts, into pieces, in their order.
// A piece holds the quotes that fit into sectionLimit and at most one text
// after them. The rest of a reply above sectionLimit goes on as such a text.
func pack(quotes []chatbot.Quote, texts []string) []chatbot.Piece {
	pieces := []chatbot.Piece{{}}
	room := sectionLimit
	next := func(words string) *chatbot.Piece {
		size := utf8.RuneCountInString(words)
		last := pieces[len(pieces)-1]
		if last.Text != "" || len(last.Quotes) > 0 && size > room {
			pieces = append(pieces, chatbot.Piece{})
			room = sectionLimit
		}
		room -= size
		return &pieces[len(pieces)-1]
	}
	for _, q := range quotes {
		replies := chatbot.Split([]string{markdown.MrkdwnEscape(q.Reply)}, sectionLimit, mrkdwnFence)
		q.Reply = ""
		if len(replies) > 0 {
			q.Reply, replies = replies[0], replies[1:]
		}
		p := next(q.Of + q.Text + q.Reply)
		p.Quotes = append(p.Quotes, q)
		for _, rest := range replies {
			next(rest).Text = rest
		}
	}
	for _, text := range texts {
		next(text).Text = text
	}
	return pieces
}
