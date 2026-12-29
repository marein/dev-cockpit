package telegram

import (
	"encoding/json"
	"log"
	"strconv"
	"strings"

	"github.com/marein/dev-cockpit/internal/chatbot"
)

// update is one update of getUpdates: a message, or a click on a button of
// the bot.
type update struct {
	ID       int64     `json:"update_id"`
	Message  *message  `json:"message"`
	Callback *callback `json:"callback_query"`
}

// message is a message as the Bot API hands it. Thread is the topic it
// stands in where Topic says it stands in one. Album is the media group of
// an album, which Telegram hands as one message per file.
type message struct {
	ID      int64  `json:"message_id"`
	Thread  int64  `json:"message_thread_id"`
	Topic   bool   `json:"is_topic_message"`
	From    *user  `json:"from"`
	Chat    chat   `json:"chat"`
	Text    string `json:"text"`
	Caption string `json:"caption"`
	Album   string `json:"media_group_id"`

	Document  *tgFile  `json:"document"`
	Photo     []tgFile `json:"photo"`
	Audio     *tgFile  `json:"audio"`
	Video     *tgFile  `json:"video"`
	Voice     *tgFile  `json:"voice"`
	VideoNote *tgFile  `json:"video_note"`
	Animation *tgFile  `json:"animation"`
	Sticker   *tgFile  `json:"sticker"`
}

type user struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
}

type chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

func id(n int64) string { return strconv.FormatInt(n, 10) }

const place = "a direct message"

// handle acts on what one update brought, an album's messages together. The
// gate stands before the core is called: a bot never starts anything, a
// Start with a binding link binds the owner, and until then nobody starts a
// turn. After that only the owner does, in the direct message with the bot.
// A message of the main chat opens a topic for a new assistant first, a
// message in a topic goes to the assistant of that topic. A voice message
// is heard before, so the assistant gets its words.
func (r *session) handle(us []update) {
	if q := us[0].Callback; q != nil {
		r.clicked(*q)
		return
	}
	m := us[0].Message
	if m == nil || m.From == nil || m.From.IsBot {
		return
	}
	me := r.identity()
	from := id(m.From.ID)
	if m.Chat.Type != "private" || m.Chat.ID != m.From.ID {
		r.bot.TellOnce("chat:"+id(m.Chat.ID), "a message in the chat "+id(m.Chat.ID)+" starts nothing, the bot answers in direct messages alone")
		return
	}
	r.remember(from, *m.From)
	text := m.Text
	if text == "" {
		text = m.Caption
	}
	if code, ok := startCode(text); ok {
		r.start(from, code)
		return
	}
	o := r.svc.core.Owner()
	if !o.In(me.ID) {
		r.bot.TellOnce(from, "a message of "+from+" starts nothing, the bot has no owner yet")
		return
	}
	if _, member := o.May(from, me.ID); !member {
		r.bot.TellOnce(from, "a message of "+from+" starts nothing, only the owner talks to the bot")
		return
	}
	chatID, ref := id(m.Chat.ID), id(us[len(us)-1].Message.ID)
	thread := ""
	if m.Topic && m.Thread > 0 {
		thread = id(m.Thread)
	}
	defer r.bot.Hearing(chatID, thread)()
	var files []incoming
	for _, u := range us {
		if text == "" {
			text = u.Message.Caption
		}
		f, ok := u.Message.attachment()
		switch {
		case !ok:
		case f.file.Size > maxFetch:
			r.Say(chatID, thread, f.label()+" was not sent to the assistant. "+errTooLarge.Error())
		default:
			files = append(files, f)
		}
	}
	voice := false
	if len(files) == 1 && files[0].kind == kindVoice {
		words, why, err := r.hear(&files[0])
		switch {
		case err != nil:
			r.Say(chatID, thread, files[0].label()+" was not sent to the assistant. "+err.Error())
			files = nil
		case why != "":
			text = joined(why, text)
		default:
			text, files, voice = joined(text, words), nil, true
		}
	}
	if strings.TrimSpace(text) == "" && len(files) == 0 {
		return
	}
	if thread == "" {
		if m.Topic || m.Thread > 0 {
			r.bot.TellOnce("topicless", "a message typed in a topic came without its topic, it opens a topic for a new assistant")
		}
		if thread = r.openTopic(chatID, ref, from, topicName(text, files)); thread == "" {
			return
		}
	}
	r.converse(waiting{Chat: chatID, Thread: thread, Ref: ref, From: from, Text: text, Voice: voice, Files: keep(files)}, "")
}

// album is how many updates from the first on hand one album.
func album(us []update) int {
	n := 1
	first := us[0].Message
	for ; n < len(us) && n < chatbot.MaxFiles && first != nil && first.Album != ""; n++ {
		m := us[n].Message
		if m == nil || m.Album != first.Album || m.Chat.ID != first.Chat.ID || m.From == nil || first.From == nil || m.From.ID != first.From.ID {
			break
		}
	}
	return n
}

// joined is two texts with a blank line between, either alone where the
// other is empty.
func joined(a, b string) string {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return a + b
	}
	return a + "\n\n" + b
}

// topicName is what a topic is named after: the message's words, else its
// first file's name.
func topicName(text string, files []incoming) string {
	if name := chatbot.OneLine(text, 120); name != "" {
		return name
	}
	if len(files) > 0 && files[0].name != "" {
		return chatbot.OneLine(files[0].name, 120)
	}
	return "New assistant"
}

// startCode is what follows /start, the code of a binding link.
func startCode(text string) (string, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(text), "/start")
	if !ok || (rest != "" && rest[0] != ' ') {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

// start binds the owner who brings the binding link's code. Any other Start
// binds nobody and answers nothing.
func (r *session) start(from, code string) {
	if code == "" {
		return
	}
	if !r.svc.spend(code) {
		r.bot.TellOnce("start:"+from, "a start of "+from+" binds nobody, its link is wrong, spent or too old")
		return
	}
	if _, err := r.svc.core.SetOwner(from, r.Team()); err != nil {
		r.tell(from, err.Error())
		return
	}
	go r.svc.changed()
	r.bot.Kick()
	r.tell(from, "You own this bot now. A message here opens a topic with a new assistant in your cockpit. A message in a topic goes to its assistant.")
}

// openTopic opens the topic a message of the main chat starts its assistant
// in, named after the message, and answers its id.
// The topic is noted before the turn starts, so a message handled again
// opens none twice and goes to the assistant it started.
func (r *session) openTopic(chatID, ref, from, name string) string {
	if thread := r.openedFor(chatID, ref); thread != "" {
		return thread
	}
	thread, err := r.createTopic(chatID, name)
	if err != nil {
		log.Printf("telegram: a topic for a message of %s could not be opened: %v", from, err)
		words := "No topic could be opened for a new assistant. " + err.Error()
		if topicsOff(err) {
			words = "No topic could be opened for a new assistant. Turn on Threaded Mode for this bot in BotFather, then write again."
		}
		r.Say(chatID, "", words)
		return ""
	}
	r.keepOpened(chatID, ref, thread)
	log.Printf("telegram: a message of %s opened the topic %s", from, thread)
	return thread
}

// createTopic opens a topic named name in a chat and answers its id.
func (r *session) createTopic(chatID, name string) (string, error) {
	var topic struct {
		Thread int64 `json:"message_thread_id"`
	}
	err := r.api.call(r.ctx, "createForumTopic", map[string]any{"chat_id": num(chatID), "name": name}, &topic)
	if err == nil && topic.Thread <= 0 {
		err = &apiError{words: "a topic without an id"}
	}
	if err != nil {
		return "", err
	}
	return id(topic.Thread), nil
}

// topicsOff says Telegram opened no topic because the bot's topic mode is
// off.
func topicsOff(err error) bool { return says(err, "forum") || says(err, "topic") }

// waiting is a message of the owner as the core keeps it while it waits for
// its coder: its chat, topic and id, who wrote it, its text, whether that is
// the words of a voice message, its files and an approved request.
type waiting struct {
	Chat   string        `json:"chat"`
	Thread string        `json:"thread"`
	Ref    string        `json:"ref"`
	From   string        `json:"from"`
	Text   string        `json:"text"`
	Voice  bool          `json:"voice,omitempty"`
	Files  []kept        `json:"files,omitempty"`
	Asked  *chatbot.Said `json:"asked,omitempty"`
}

// kept is a file of a waiting message, read from Telegram once its assistant
// stands.
type kept struct {
	File tgFile `json:"file"`
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

func keep(files []incoming) []kept {
	var out []kept
	for _, f := range files {
		out = append(out, kept{File: f.file, Kind: f.kind, Name: f.name})
	}
	return out
}

// Resume hands a message that waited for its coder to the core again.
func (r *session) Resume(message json.RawMessage, coder string) {
	var h waiting
	if err := json.Unmarshal(message, &h); err != nil {
		log.Printf("telegram: a message that waited for its coder could not be read: %v", err)
		return
	}
	r.converse(h, coder)
}

// converse hands a message of the owner to the core, for the assistant of
// its topic, a new one on coder where the topic has none, with its files and
// whether it is the words of a voice message.
func (r *session) converse(h waiting, coder string) chatbot.Sent {
	me := r.identity()
	hold, _ := json.Marshal(h)
	var files []incoming
	for _, k := range h.Files {
		files = append(files, incoming{file: k.File, kind: k.Kind, name: k.Name})
	}
	return r.bot.Converse(chatbot.Turn{Team: me.ID, Channel: h.Chat, Thread: h.Thread, At: h.Ref, Text: h.Text, By: h.From,
		From: chatbot.From{Place: place, Name: r.Name(h.From), Voice: h.Voice}, Direct: true, Link: topicLink(me.Username, h.Thread),
		Asked: h.Asked, Coder: coder, Hold: hold,
		Read:  func(chatbot.Prior) ([]chatbot.Said, string, error) { return nil, "", nil },
		Fetch: func(assistant string) ([]string, []string) { return r.fetch(assistant, files) }})
}

// remember keeps how a user is called, as their message names them.
func (r *session) remember(key string, u user) {
	name := chatbot.OneLine(strings.TrimSpace(u.FirstName+" "+u.LastName), 80)
	if name == "" {
		name = chatbot.OneLine(u.Username, 80)
	}
	if name == "" {
		return
	}
	r.namesMu.Lock()
	if len(r.names) >= 500 {
		clear(r.names)
	}
	r.names[key] = name
	r.namesMu.Unlock()
}

func (r *session) Name(user string) string {
	r.namesMu.Lock()
	name, ok := r.names[user]
	r.namesMu.Unlock()
	if ok {
		return name
	}
	return r.person(user).Name
}

// person reads how Telegram names a user who talks to the bot, the id where
// it does not say.
func (r *session) person(user string) Person {
	who := Person{User: user, Name: user}
	var info struct {
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Username  string `json:"username"`
	}
	if err := r.api.call(r.ctx, "getChat", map[string]any{"chat_id": num(user)}, &info); err != nil {
		return who
	}
	if name := chatbot.OneLine(strings.TrimSpace(info.FirstName+" "+info.LastName), 80); name != "" {
		who.Name = name
	}
	if username(info.Username) {
		who.Handle = info.Username
	}
	return who
}

func (r *session) Place(chatbot.Tie) string { return place }

// num is an id of the Bot API as the number it is.
func num(ref string) int64 {
	n, _ := strconv.ParseInt(ref, 10, 64)
	return n
}
