package telegram

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testToken = "123456789:AAHfakeTokenForTheTestsOnly_0123456789"
	testOwner = int64(1001)
	testAnna  = int64(1002)
	testBot   = int64(123456789)
)

// sent is a call of the bot that put text somewhere, with the buttons
// under it.
type sent struct {
	Chat, Thread, Message int64
	Text, Mode            string
	Keys                  keyboard
}

// shared is an upload of the bot: its method, where it went, the names and
// contents of its files and the caption.
type shared struct {
	Method        string
	Chat, Thread  int64
	Names, Bodies []string
	Caption       string
}

// held is a file a user sent, as getFile and its download answer it.
type held struct {
	path string
	data string
	size int64
}

// fakeTelegram answers the Bot API calls of the bot and hands it the updates
// a test makes, so a test reads what the bot sent.
type fakeTelegram struct {
	t   *testing.T
	srv *httptest.Server
	mu  sync.Mutex

	updates  []map[string]any
	nextID   int64
	messages map[int64]int64
	sends    []sent
	edits    []sent
	topics   map[int64][]string
	marks    map[string]string
	actions  []string
	calls    map[string]int
	polls    int
	// refuseFormat refuses every text with a parse mode, limit answers the
	// next sends with 429, webhook is a webhook set by another program,
	// conflict the polls answered 409 first, lost the topics a send to
	// answers that the thread is gone, noTopics topic mode off.
	refuseFormat bool
	limit        int
	webhook      string
	conflict     int
	lost         map[int64]bool
	noTopics     bool
	// clicks are the answers to clicks, "<id> <text>", files the files users
	// sent by id, uploads what the bot sent up, refusePhotos refuses photos,
	// album the media group the next files are sent in.
	album        string
	clicks       []string
	files        map[string]held
	uploads      []shared
	refusePhotos bool
	// stall answers 429 to the next upload of a method, refuse is the name of a
	// file whose uploads are refused.
	stall  string
	refuse string
	// slow answers 429 to the next call of a method that holds the text, nudge
	// runs before any 429 goes out, tries are all calls but the polls. asks
	// writes the request to wait in a shape of its own.
	slow  map[string]string
	nudge func()
	asks  func(http.ResponseWriter)
	tries []try
}

// try is a call of the bot, refused where the fake asked it to wait.
type try struct {
	method, body string
	at           time.Time
	refused      bool
}

func newFakeTelegram(t *testing.T) *fakeTelegram {
	f := &fakeTelegram{t: t, messages: map[int64]int64{}, topics: map[int64][]string{}, marks: map[string]string{}, calls: map[string]int{}, lost: map[int64]bool{}, files: map[string]held{}, slow: map[string]string{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeTelegram) answer(w http.ResponseWriter, code int, body map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

// tooMany asks the bot to wait a second. The caller holds mu.
func (f *fakeTelegram) tooMany(w http.ResponseWriter) {
	f.tries[len(f.tries)-1].refused = true
	if f.nudge != nil {
		f.nudge()
	}
	if f.asks != nil {
		f.asks(w)
		return
	}
	f.answer(w, 429, map[string]any{"ok": false, "error_code": 429, "description": "Too Many Requests: retry after 1", "parameters": map[string]any{"retry_after": 1}})
}

func refused(code int, words string) map[string]any {
	return map[string]any{"ok": false, "error_code": code, "description": words}
}

func (f *fakeTelegram) serve(w http.ResponseWriter, r *http.Request) {
	if file, ok := strings.CutPrefix(r.URL.Path, "/file/bot"+testToken+"/"); ok {
		f.download(w, file)
		return
	}
	path, ok := strings.CutPrefix(r.URL.Path, "/bot"+testToken+"/")
	if !ok {
		f.answer(w, http.StatusUnauthorized, refused(401, "Unauthorized"))
		return
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		f.upload(w, r, path)
		return
	}
	var p map[string]any
	_ = json.NewDecoder(r.Body).Decode(&p)
	if path == "getUpdates" {
		f.poll(w, r, p)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[path]++
	body, _ := json.Marshal(p)
	f.tries = append(f.tries, try{method: path, body: string(body), at: time.Now()})
	if part, ok := f.slow[path]; ok && strings.Contains(string(body), part) {
		delete(f.slow, path)
		f.tooMany(w)
		return
	}
	chat := int64(number(p["chat_id"]))
	thread := int64(number(p["message_thread_id"]))
	switch path {
	case "getMe":
		f.answer(w, 200, map[string]any{"ok": true, "result": map[string]any{"id": testBot, "is_bot": true, "first_name": "Cockpit", "username": "test_cockpit_bot", "has_topics_enabled": !f.noTopics}})
	case "getWebhookInfo":
		f.answer(w, 200, map[string]any{"ok": true, "result": map[string]any{"url": f.webhook}})
	case "getChat":
		names := map[int64]string{testOwner: "Markus", testAnna: "Anna"}
		f.answer(w, 200, map[string]any{"ok": true, "result": map[string]any{"id": chat, "type": "private", "first_name": names[chat], "username": strings.ToLower(names[chat])}})
	case "createForumTopic":
		if f.noTopics {
			f.answer(w, 400, refused(400, "Bad Request: the chat is not a forum"))
			return
		}
		id := f.next(chat)
		f.topics[chat] = append(f.topics[chat], fmt.Sprintf("%d %s", id, p["name"]))
		f.answer(w, 200, map[string]any{"ok": true, "result": map[string]any{"message_thread_id": id, "name": p["name"]}})
	case "deleteForumTopic":
		f.lost[thread] = true
		f.answer(w, 200, map[string]any{"ok": true, "result": true})
	case "sendMessage":
		mode, _ := p["parse_mode"].(string)
		text, _ := p["text"].(string)
		switch {
		case f.limit > 0:
			f.limit--
			f.tooMany(w)
		case f.lost[thread]:
			f.answer(w, 400, refused(400, "Bad Request: message thread not found"))
		case f.refuseFormat && mode != "":
			f.answer(w, 400, refused(400, "Bad Request: can't parse entities: Unsupported start tag \"x\" at byte offset 0"))
		case len([]rune(parsed(text, mode))) > 4096:
			f.answer(w, 400, refused(400, "Bad Request: message is too long"))
		default:
			id := f.next(chat)
			f.sends = append(f.sends, sent{Chat: chat, Thread: thread, Message: id, Text: text, Mode: mode, Keys: keysOf(p)})
			f.answer(w, 200, map[string]any{"ok": true, "result": map[string]any{"message_id": id}})
		}
	case "editMessageText":
		text, _ := p["text"].(string)
		f.edits = append(f.edits, sent{Chat: chat, Message: int64(number(p["message_id"])), Text: text, Keys: keysOf(p)})
		f.answer(w, 200, map[string]any{"ok": true, "result": true})
	case "getFile":
		id, _ := p["file_id"].(string)
		file, ok := f.files[id]
		switch {
		case !ok:
			f.answer(w, 400, refused(400, "Bad Request: wrong file_id or the file is temporarily unavailable"))
		case file.size > 20<<20:
			f.answer(w, 400, refused(400, "Bad Request: file is too big"))
		default:
			f.answer(w, 200, map[string]any{"ok": true, "result": map[string]any{"file_id": id, "file_size": file.size, "file_path": file.path}})
		}
	case "setMessageReaction":
		key := fmt.Sprintf("%d/%d", chat, int64(number(p["message_id"])))
		f.marks[key] = ""
		if list, _ := p["reaction"].([]any); len(list) > 0 {
			f.marks[key] = list[0].(map[string]any)["emoji"].(string)
		}
		f.answer(w, 200, map[string]any{"ok": true, "result": true})
	case "answerCallbackQuery":
		text, _ := p["text"].(string)
		f.clicks = append(f.clicks, fmt.Sprintf("%s %s", p["callback_query_id"], text))
		f.answer(w, 200, map[string]any{"ok": true, "result": true})
	case "sendChatAction":
		f.actions = append(f.actions, fmt.Sprintf("%d/%d %s", chat, thread, p["action"]))
		f.answer(w, 200, map[string]any{"ok": true, "result": true})
	default:
		f.answer(w, 404, refused(404, "Not Found: method not found"))
	}
}

var tag = regexp.MustCompile(`<[^>]*>`)

// parsed is a text the way Telegram counts it: after its HTML is read.
func parsed(text, mode string) string {
	if mode == "" {
		return text
	}
	return html.UnescapeString(tag.ReplaceAllString(text, ""))
}

// keysOf is the buttons a call put under its message.
func keysOf(p map[string]any) keyboard {
	var keys keyboard
	raw, _ := json.Marshal(p["reply_markup"])
	_ = json.Unmarshal(raw, &keys)
	return keys
}

// download serves a file a user sent by the path getFile named.
func (f *fakeTelegram) download(w http.ResponseWriter, path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls["download"]++
	for _, file := range f.files {
		if file.path == path {
			_, _ = io.WriteString(w, file.data)
			return
		}
	}
	http.NotFound(w, nil)
}

// upload takes a file the bot sends up, one or an album.
func (f *fakeTelegram) upload(w http.ResponseWriter, r *http.Request, method string) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		f.answer(w, 400, refused(400, "Bad Request: no form"))
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[method]++
	up := shared{Method: method, Chat: int64(atoi(r.FormValue("chat_id"))), Thread: int64(atoi(r.FormValue("message_thread_id"))), Caption: r.FormValue("caption")}
	fields := []string{"document", "photo"}
	if method == "sendMediaGroup" {
		var media []map[string]string
		_ = json.Unmarshal([]byte(r.FormValue("media")), &media)
		fields = nil
		for _, m := range media {
			fields = append(fields, strings.TrimPrefix(m["media"], "attach://"))
			if m["caption"] != "" {
				up.Caption = m["caption"]
			}
			if m["type"] == "photo" && f.refusePhotos {
				f.answer(w, 400, refused(400, "Bad Request: PHOTO_INVALID_DIMENSIONS"))
				return
			}
		}
	}
	if method == "sendPhoto" && f.refusePhotos {
		f.answer(w, 400, refused(400, "Bad Request: PHOTO_INVALID_DIMENSIONS"))
		return
	}
	for _, field := range fields {
		part, header, err := r.FormFile(field)
		if err != nil {
			continue
		}
		data, _ := io.ReadAll(part)
		up.Names, up.Bodies = append(up.Names, header.Filename), append(up.Bodies, string(data))
	}
	f.tries = append(f.tries, try{method: method, body: strings.Join(up.Names, " "), at: time.Now()})
	switch {
	case f.stall == method:
		f.stall = ""
		f.tooMany(w)
		return
	case f.refuse != "" && slices.Contains(up.Names, f.refuse):
		f.answer(w, 400, refused(400, "Bad Request: file must be non-empty"))
		return
	}
	f.uploads = append(f.uploads, up)
	f.answer(w, 200, map[string]any{"ok": true, "result": map[string]any{"message_id": f.next(up.Chat)}})
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func number(v any) float64 {
	n, _ := v.(float64)
	return n
}

// next is the next message id of a chat, topics and messages counted alike.
func (f *fakeTelegram) next(chat int64) int64 {
	f.messages[chat]++
	return f.messages[chat]
}

// poll answers the updates from the offset on, at once or after a short
// wait, so a test needs no long poll.
func (f *fakeTelegram) poll(w http.ResponseWriter, r *http.Request, p map[string]any) {
	offset := int64(number(p["offset"]))
	f.mu.Lock()
	f.polls++
	conflict, webhook := f.conflict > 0, f.webhook != ""
	if conflict {
		f.conflict--
	}
	f.mu.Unlock()
	switch {
	case conflict:
		f.answer(w, 409, refused(409, "Conflict: terminated by other getUpdates request; make sure that only one bot instance is running"))
		return
	case webhook:
		f.answer(w, 409, refused(409, "Conflict: can't use getUpdates method while webhook is active; use deleteWebhook to delete the webhook first"))
		return
	}
	deadline := time.Now().Add(300 * time.Millisecond)
	for r.Context().Err() == nil {
		f.mu.Lock()
		var out []map[string]any
		for _, u := range f.updates {
			if u["update_id"].(int64) >= offset {
				out = append(out, u)
			}
		}
		f.mu.Unlock()
		if len(out) > 0 || time.Now().After(deadline) {
			f.answer(w, 200, map[string]any{"ok": true, "result": out})
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// say is a message of user to the bot, in topic thread where it is not zero,
// marked a topic message where topic says so. It answers the message's id.
func (f *fakeTelegram) say(user int64, text string, thread int64, topic bool) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	id := f.next(user)
	m := map[string]any{"message_id": id, "from": map[string]any{"id": user, "is_bot": false, "first_name": map[int64]string{testOwner: "Markus", testAnna: "Anna"}[user]},
		"chat": map[string]any{"id": user, "type": "private"}, "date": time.Now().Unix(), "text": text}
	if thread != 0 {
		m["message_thread_id"] = thread
	}
	if topic {
		m["is_topic_message"] = true
	}
	f.updates = append(f.updates, map[string]any{"update_id": f.nextID, "message": m})
	return id
}

// sayFile is a message of user with a file of kind, a document, photo or
// voice, named name where it is not empty, in topic thread. It answers the
// message's id.
func (f *fakeTelegram) sayFile(user, thread int64, kind, name, data, caption string, size int64) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	id := f.next(user)
	fileID := fmt.Sprintf("file%d", f.nextID)
	ext := map[string]string{"document": ".bin", "photo": ".jpg", "voice": ".oga"}[kind]
	f.files[fileID] = held{path: kind + "s/file_" + strconv.FormatInt(f.nextID, 10) + ext, data: data, size: size}
	file := map[string]any{"file_id": fileID, "file_unique_id": "u" + fileID, "file_size": size}
	if name != "" {
		file["file_name"] = name
	}
	m := map[string]any{"message_id": id, "from": map[string]any{"id": user, "is_bot": false, "first_name": "Markus"},
		"chat": map[string]any{"id": user, "type": "private"}, "date": time.Now().Unix(), "caption": caption}
	m[kind] = file
	if f.album != "" {
		m["media_group_id"] = f.album
	}
	if kind == "photo" {
		m[kind] = []any{map[string]any{"file_id": "small" + fileID, "file_unique_id": "s" + fileID, "file_size": 10}, file}
	}
	if thread != 0 {
		m["message_thread_id"], m["is_topic_message"] = thread, true
	}
	f.updates = append(f.updates, map[string]any{"update_id": f.nextID, "message": m})
	return id
}

// click is a click of user on a button with data under the bot's message
// in chat, answered with the click's id.
func (f *fakeTelegram) click(user, chat, message int64, data string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	thread := int64(0)
	for _, m := range f.sends {
		if m.Chat == chat && m.Message == message {
			thread = m.Thread
		}
	}
	m := map[string]any{"message_id": message, "chat": map[string]any{"id": chat, "type": "private"}, "date": time.Now().Unix()}
	if thread != 0 {
		m["message_thread_id"], m["is_topic_message"] = thread, true
	}
	query := fmt.Sprintf("q%d", f.nextID)
	f.updates = append(f.updates, map[string]any{"update_id": f.nextID, "callback_query": map[string]any{
		"id": query, "from": map[string]any{"id": user, "is_bot": false, "first_name": "Someone"}, "message": m, "data": data, "chat_instance": "1"}})
	return query
}

// shown is a message of the bot as it reads now, after its edits.
func (f *fakeTelegram) shown(chat, message int64) sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out sent
	for _, m := range f.sends {
		if m.Chat == chat && m.Message == message {
			out = m
		}
	}
	for _, m := range f.edits {
		if m.Chat == chat && m.Message == message {
			out.Text, out.Keys = m.Text, m.Keys
		}
	}
	return out
}

func (f *fakeTelegram) answered() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.clicks...)
}

func (f *fakeTelegram) sentUp() []shared {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]shared(nil), f.uploads...)
}

// again hands every update again from the start, the way Telegram does for a
// bot that never confirmed them.
func (f *fakeTelegram) again() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	for i := range f.updates {
		f.updates[i]["update_id"] = f.nextID + int64(i)
	}
	f.nextID += int64(len(f.updates))
}

func (f *fakeTelegram) snapshot() []sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sent(nil), f.sends...)
}

func (f *fakeTelegram) pollCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.polls
}

func (f *fakeTelegram) count(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[method]
}

func (f *fakeTelegram) mark(chat, message int64) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.marks[fmt.Sprintf("%d/%d", chat, message)]
}

// logged collects the log for a test and answers what it holds.
func logged(t *testing.T) func() string {
	var mu sync.Mutex
	var buf bytes.Buffer
	log.SetOutput(writer(func(p []byte) {
		mu.Lock()
		buf.Write(p)
		mu.Unlock()
	}))
	t.Cleanup(func() { log.SetOutput(io.Discard) })
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return buf.String()
	}
}

type writer func([]byte)

func (w writer) Write(p []byte) (int, error) { w(p); return len(p), nil }

// eventually polls cond for a few seconds.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("never: %s", what)
}
