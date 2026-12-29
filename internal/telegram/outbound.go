package telegram

import (
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/markdown"
)

const (
	// maxMessage is what Telegram takes of one message's text, counted the
	// way it counts, in UTF-16 units.
	maxMessage = 4096
	// textLimit is what a piece's text holds before its head and tail join
	// it, so the whole stays below maxMessage.
	textLimit   = 3400
	workingMark = "👀"
)

var preFence = chatbot.Fence{Open: markdown.TelegramFenceOpen, Close: markdown.TelegramFenceClose}

func esc(s string) string { return markdown.TelegramEscape(s) }

func (r *session) Judge(err error) (chatbot.Fault, time.Duration) {
	e := refusal(err)
	switch {
	case refusedToken(err):
		return chatbot.FaultStop, 0
	case e == nil:
		return chatbot.FaultAgain, 0
	case e.code == http.StatusTooManyRequests:
		return chatbot.FaultAgain, e.wait
	case gone(err):
		return chatbot.FaultLost, 0
	case e.code >= 400 && e.code < 500:
		return chatbot.FaultRefused, 0
	}
	return chatbot.FaultAgain, 0
}

// gone says the place of a send is gone for good: the topic was deleted or
// Telegram no longer finds it, the chat is gone or the user blocked the bot.
func gone(err error) bool {
	e := refusal(err)
	return e != nil && (e.code == http.StatusForbidden || says(err, "thread not found") || says(err, "topic_deleted") ||
		says(err, "topic_closed") || says(err, "chat not found"))
}

func (r *session) Halt() {
	wait := time.Duration(0)
	r.failed(errToken, &wait, true)
}

// Compose turns a message into posts in Telegram's HTML. What the owner
// typed in the cockpit stays as typed, under what it quotes. An answer leaves
// out its ask block. A long text is split between blocks, each post within
// maxMessage. Its photos are one post, its other files the next: Telegram
// takes no album of both.
func (r *session) Compose(m chatbot.Message) []chatbot.Piece {
	var blocks []string
	head, tail := "", ""
	switch m.Kind {
	case chatbot.KindTyped:
		for _, q := range m.Quotes {
			blocks = append(blocks, quoteBlock(q))
		}
		if text := strings.TrimSpace(m.Text); text != "" {
			blocks = append(blocks, esc(text))
		}
		head = esc(chatbot.Written(m))
	case chatbot.KindNote:
		blocks = markdown.Telegram(m.Text, -1)
		if line := chatbot.OneLine(m.Headline, chatbot.HeadlineRunes); line != "" {
			blocks = append([]string{"<b>" + esc(line) + "</b>"}, blocks...)
		}
	case chatbot.KindAnswer:
		leave := -1
		if m.Ask != nil {
			leave = m.Ask.Fence
		}
		blocks = markdown.Telegram(m.Text, leave)
		head = esc(chatbot.OneLine(m.Headline, chatbot.HeadlineRunes))
		tail = esc(chatbot.OneLine(m.Ending, chatbot.HeadlineRunes))
	}
	if len(blocks) == 0 && head == "" && tail == "" {
		return nil
	}
	for limit := textLimit; ; limit /= 2 {
		pieces := pieces(chatbot.Split(blocks, limit, preFence), head, tail)
		fits := true
		for _, p := range pieces {
			fits = fits && size(piece(p)) <= maxMessage
		}
		if fits || limit < 200 {
			return append(pieces, albums(m.Files)...)
		}
	}
}

func albums(files []chatbot.File) []chatbot.Piece {
	var photos, others chatbot.Piece
	for _, f := range files {
		if photo(f.Name) {
			photos.Files = append(photos.Files, f)
		} else {
			others.Files = append(others.Files, f)
		}
	}
	return slices.DeleteFunc([]chatbot.Piece{photos, others}, func(p chatbot.Piece) bool { return len(p.Files) == 0 })
}

func (r *session) Escape(text string) string { return esc(text) }

// quoteBlock is a quoted passage under the name of its author or file, its
// reply below it.
func quoteBlock(q chatbot.Quote) string {
	out := esc(q.Of) + ":\n<blockquote>" + esc(q.Text) + "</blockquote>"
	if q.Reply != "" {
		out += "\n" + esc(q.Reply)
	}
	return out
}

func pieces(texts []string, head, tail string) []chatbot.Piece {
	if len(texts) == 0 {
		texts = []string{""}
	}
	out := make([]chatbot.Piece, len(texts))
	for i, text := range texts {
		out[i].Text = text
	}
	out[0].Head = head
	out[len(out)-1].Tail = tail
	return out
}

// size is how long Telegram counts a text.
func size(s string) int { return len(utf16.Encode([]rune(s))) }

// piece is a piece as one message: its head and tail in italics, each on a
// line of its own.
func piece(p chatbot.Piece) string {
	var lines []string
	if p.Head != "" {
		lines = append(lines, "<i>"+p.Head+"</i>")
	}
	if p.Text != "" {
		lines = append(lines, p.Text)
	}
	if p.Tail != "" {
		lines = append(lines, "<i>"+p.Tail+"</i>")
	}
	return strings.Join(lines, "\n")
}

func (r *session) Post(t chatbot.Tie, p chatbot.Piece) (string, error) {
	return r.send(t.Channel, t.Thread, piece(p), nil)
}

// send posts text into a chat, into its topic thread where it names one,
// with buttons under it where keys holds some, and answers the message's
// id. A text Telegram refuses to parse goes again as plain text.
func (r *session) send(chatID, thread, text string, keys *keyboard) (string, error) {
	params := map[string]any{"chat_id": num(chatID), "text": text, "parse_mode": "HTML", "link_preview_options": map[string]bool{"is_disabled": true}}
	if thread != "" {
		params["message_thread_id"] = num(thread)
	}
	if keys != nil {
		params["reply_markup"] = keys
	}
	var sent struct {
		ID int64 `json:"message_id"`
	}
	err := r.api.call(r.ctx, "sendMessage", params, &sent)
	if says(err, "can't parse entities") {
		delete(params, "parse_mode")
		params["text"] = markdown.TelegramPlain(text)
		err = r.api.call(r.ctx, "sendMessage", params, &sent)
	}
	if err != nil {
		return "", err
	}
	return id(sent.ID), nil
}

// edit puts text and the buttons keys in place of the message ref, plain
// where Telegram refuses to parse it. A message that already reads so is
// what was asked for.
func (r *session) edit(chatID, ref, text string, keys keyboard) error {
	params := map[string]any{"chat_id": num(chatID), "message_id": num(ref), "text": text, "parse_mode": "HTML", "link_preview_options": map[string]bool{"is_disabled": true}, "reply_markup": keys}
	err := r.api.call(r.ctx, "editMessageText", params, nil)
	if says(err, "can't parse entities") {
		delete(params, "parse_mode")
		params["text"] = markdown.TelegramPlain(text)
		err = r.api.call(r.ctx, "editMessageText", params, nil)
	}
	if says(err, "message is not modified") {
		return nil
	}
	return err
}

func (r *session) Say(chatID, thread, words string) {
	if _, err := r.send(chatID, thread, esc(words), nil); err != nil {
		log.Printf("telegram: a reply could not be posted: %v", err)
		r.bot.Failed(chatID, thread, err)
	}
}

// tell posts one sentence to a user in their direct message with the bot.
func (r *session) tell(user, words string) {
	if r.ctx.Err() != nil {
		return
	}
	if _, err := r.send(user, "", esc(words), nil); err != nil {
		log.Printf("telegram: %s could not be told: %v", user, err)
	}
}

// Mark puts the working mark on a message, a reaction, and shows the topic
// typing while it goes on. A message the reaction cannot stand on any more
// is what was asked for.
func (r *session) Mark(t chatbot.Tie, ref string, on bool) error {
	reaction := []map[string]string{}
	if on {
		reaction = append(reaction, map[string]string{"type": "emoji", "emoji": workingMark})
	}
	err := r.api.call(r.ctx, "setMessageReaction", map[string]any{"chat_id": num(t.Channel), "message_id": num(ref), "reaction": reaction}, nil)
	if e := refusal(err); e != nil && e.code == http.StatusBadRequest {
		err = nil
	}
	if on && err == nil && t.Thread != "" {
		_ = r.api.call(r.ctx, "sendChatAction", map[string]any{"chat_id": num(t.Channel), "message_thread_id": num(t.Thread), "action": "typing"}, nil)
	}
	return err
}

// OpenDM is the direct message with a user, whose id it shares.
func (r *session) OpenDM(user string) (string, error) { return user, nil }

var errNoRequests = errors.New("Telegram shows no requests of others.")

func (r *session) ShowRequest(string, string, chatbot.Request, string, []chatbot.Coder) (string, error) {
	return "", errNoRequests
}

func (r *session) Grant(q chatbot.Request, by, words string, asked chatbot.Said, coder string) chatbot.Sent {
	return r.converse(waiting{Chat: q.Channel, Thread: q.Thread, Ref: q.TS, From: by, Text: words, Asked: &asked}, coder)
}
