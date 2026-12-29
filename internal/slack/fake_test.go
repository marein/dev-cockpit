package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/chatbot"
	"golang.org/x/net/websocket"
)

const (
	approvalApprove = string(chatbot.ActApprove)
	approvalDecline = string(chatbot.ActDecline)
	requestApprove  = string(chatbot.ActGrant)
	requestDecline  = string(chatbot.ActRefuse)
)

const (
	testBot   = "xoxb-test-bot"
	testApp   = "xapp-test-app"
	testTeam  = "T0TEAM"
	testOwner = "U0OWNER"
	testGroup = "G0GROUP"
	// allScopes are what a bot token made from the manifest holds.
	allScopes = "app_mentions:read,channels:history,channels:read,chat:write,commands,files:read,files:write,groups:history,groups:read,im:history,im:write,mpim:history,mpim:read,reactions:write,users:read"
)

type posted struct {
	Channel, Thread, Text, Blocks, Mrkdwn, TS string
}

// fakeSlack answers the Web API calls of the bot and holds its Socket Mode
// connections, so a test sends events and reads what the bot posted.
type fakeSlack struct {
	t            *testing.T
	srv          *httptest.Server
	mu           sync.Mutex
	posts        []posted
	marks        map[string]bool
	marked       []string
	calls        map[string]int
	refuseBlocks bool
	badBot       bool
	appID        string
	clock        int
	conns        []*websocket.Conn
	acks         []string
	pings        int
	connected    chan *websocket.Conn
	// replies is what conversations.replies reads, history the top of the
	// group DM testGroup as conversations.history reads it, scopes what the
	// bot token holds, looked as the users name them, files what a download
	// serves, uploads what the bot sent and shared the files it shared, by
	// name.
	replies []map[string]any
	history []map[string]any
	scopes  string
	looked  map[string]int
	files   map[string]string
	uploads map[string][]byte
	shared  []posted
	// updates are the messages the bot put in place by ts, ephemerals the
	// notes only one person saw, views the forms it opened, members what
	// users.list answers, page by page, and users.info by id, limited how
	// many calls of users.list Slack answers with 429 first.
	updates    map[string]posted
	ephemerals []posted
	views      []string
	members    []map[string]any
	limited    int
	// stall answers 429 to the next call of a method whose fields hold the
	// text, refuseFile is the name of a file whose upload is refused.
	stall      map[string]string
	refuseFile string
	// nudge runs before a 429 of stall goes out, tries are all calls,
	// slowUploads how many uploads Slack answers with 429 first. asks writes the
	// request to wait of stall in a shape of its own.
	nudge       func()
	asks        http.HandlerFunc
	tries       []try
	slowUploads int
	// late is a part of the next post whose answer waits for held, so the
	// post shows before the bot hears of it.
	late string
	held chan struct{}
}

// try is a call of the bot, refused where the fake asked it to wait.
type try struct {
	method, body string
	at           time.Time
	refused      bool
}

func newFakeSlack(t *testing.T) *fakeSlack {
	f := &fakeSlack{t: t, marks: map[string]bool{}, calls: map[string]int{}, appID: "A0APP", connected: make(chan *websocket.Conn, 8), scopes: allScopes,
		looked: map[string]int{}, files: map[string]string{}, uploads: map[string][]byte{}, updates: map[string]posted{},
		members: []map[string]any{{"id": "U0ANNA", "name": "anna", "profile": map[string]any{"display_name": "Anna"}}, {"id": "U0BOT2", "name": "anna-cockpit", "is_bot": true}, {"id": "U0TWIN1", "name": "twin1", "profile": map[string]any{"display_name": "twin"}}, {"id": "U0TWIN2", "name": "twin2", "profile": map[string]any{"display_name": "twin"}}}}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/", f.api)
	mux.HandleFunc("/files/", f.download)
	mux.HandleFunc("/upload/", f.upload)
	mux.Handle("/link", websocket.Handler(f.socket))
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeSlack) root() string { return f.srv.URL + "/api" }

func (f *fakeSlack) api(w http.ResponseWriter, r *http.Request) {
	method := strings.TrimPrefix(r.URL.Path, "/api/")
	_ = r.ParseForm()
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[method]++
	w.Header().Set("X-OAuth-Scopes", f.scopes)
	answer := map[string]any{"ok": true}
	missing := map[string]any{"ok": false, "error": "missing_scope"}
	group := r.PostForm.Get("channel") == testGroup
	wantToken := testBot
	if method == "apps.connections.open" {
		wantToken = testApp
	}
	if token != wantToken || (f.badBot && wantToken == testBot) {
		answer = map[string]any{"ok": false, "error": "invalid_auth"}
		_ = json.NewEncoder(w).Encode(answer)
		return
	}
	f.tries = append(f.tries, try{method: method, body: r.PostForm.Encode(), at: time.Now()})
	if part, ok := f.stall[method]; ok && strings.Contains(r.PostForm.Encode(), url.QueryEscape(part)) {
		delete(f.stall, method)
		f.tries[len(f.tries)-1].refused = true
		if f.nudge != nil {
			f.nudge()
		}
		if f.asks != nil {
			f.asks(w, r)
			return
		}
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	switch method {
	case "auth.test":
		answer["team_id"], answer["team"], answer["user_id"], answer["user"], answer["bot_id"], answer["url"] = testTeam, "Acme", "U0BOT", "eax-cockpit", "B0BOT", "https://acme.slack.com/"
	case "bots.info":
		answer["bot"] = map[string]any{"app_id": f.appID}
	case "users.info":
		user := r.PostForm.Get("user")
		f.looked[user]++
		if i := slices.IndexFunc(f.members, func(m map[string]any) bool { return m["id"] == user }); i >= 0 {
			answer["user"] = f.members[i]
			break
		}
		names := map[string]string{testOwner: "Markus", "U0ANNA": "Anna", "U0BEN": "Ben", "U0CLARA": "Clara", "U0BOT2": "anna-cockpit", "U0BOT": "eax-cockpit"}
		if names[user] == "" {
			answer = map[string]any{"ok": false, "error": "user_not_found"}
			break
		}
		answer["user"] = map[string]any{"id": user, "team_id": testTeam, "name": strings.ToLower(names[user]), "is_bot": user == "U0BOT2" || user == "U0BOT", "profile": map[string]any{"display_name": names[user]}}
	case "conversations.replies", "conversations.history":
		if group && !strings.Contains(f.scopes, "mpim:history") {
			answer = missing
			break
		}
		source := f.replies
		if method == "conversations.history" {
			source = f.history
		}
		var out []map[string]any
		for _, m := range source {
			ts := m["ts"].(string)
			if r.PostForm.Get("latest") == "" {
				if ts == r.PostForm.Get("ts") || m["thread_ts"] == r.PostForm.Get("ts") {
					out = append(out, m)
					break
				}
				continue
			}
			if (r.PostForm.Get("oldest") == "" || ts > r.PostForm.Get("oldest")) && ts < r.PostForm.Get("latest") {
				out = append(out, m)
			}
		}
		if method == "conversations.history" {
			slices.Reverse(out)
		}
		answer["messages"] = out
	case "conversations.info":
		switch {
		case r.PostForm.Get("channel") == "C0GENERAL" && strings.Contains(f.scopes, "channels:read"):
			answer["channel"] = map[string]any{"id": "C0GENERAL", "name": "general", "is_member": true}
		case r.PostForm.Get("channel") == "C0RANDOM":
			answer["channel"] = map[string]any{"id": "C0RANDOM", "name": "random", "is_member": false}
		case strings.HasPrefix(r.PostForm.Get("channel"), "D0"):
			answer["channel"] = map[string]any{"id": r.PostForm.Get("channel"), "is_im": true, "user": strings.TrimPrefix(r.PostForm.Get("channel"), "D0")}
		case !group || !strings.Contains(f.scopes, "mpim:read"):
			answer = missing
		default:
			answer["channel"] = map[string]any{"id": testGroup, "is_mpim": true}
		}
	case "files.getUploadURLExternal":
		if f.refuseFile != "" && r.PostForm.Get("filename") == f.refuseFile {
			answer = map[string]any{"ok": false, "error": "blocked_file_type"}
			break
		}
		f.clock++
		id := fmt.Sprintf("F%d", f.clock)
		answer["file_id"], answer["upload_url"] = id, f.srv.URL+"/upload/"+id
		f.uploads[id+"/name"] = []byte(r.PostForm.Get("filename"))
	case "files.completeUploadExternal":
		var files []map[string]string
		_ = json.Unmarshal([]byte(r.PostForm.Get("files")), &files)
		for _, file := range files {
			f.shared = append(f.shared, posted{Channel: r.PostForm.Get("channel_id"), Thread: r.PostForm.Get("thread_ts"), Text: string(f.uploads[file["id"]+"/name"]), Blocks: string(f.uploads[file["id"]])})
		}
	case "apps.connections.open":
		answer["url"] = "ws" + strings.TrimPrefix(f.srv.URL, "http") + "/link?ticket=1"
	case "chat.postMessage":
		if f.refuseBlocks && r.PostForm.Get("blocks") != "" {
			answer = map[string]any{"ok": false, "error": "invalid_blocks"}
			break
		}
		f.clock++
		ts := fmt.Sprintf("1800000000.%06d", f.clock)
		f.posts = append(f.posts, posted{Channel: r.PostForm.Get("channel"), Thread: r.PostForm.Get("thread_ts"), Text: r.PostForm.Get("text"), Blocks: r.PostForm.Get("blocks"), Mrkdwn: r.PostForm.Get("mrkdwn"), TS: ts})
		answer["ts"] = ts
		if part := f.late; part != "" && strings.Contains(r.PostForm.Get("text")+r.PostForm.Get("blocks"), part) {
			held := f.held
			f.late = ""
			f.mu.Unlock()
			<-held
			f.mu.Lock()
		}
	case "chat.update":
		if f.refuseBlocks && r.PostForm.Get("blocks") != "[]" {
			answer = map[string]any{"ok": false, "error": "invalid_blocks"}
			break
		}
		f.updates[r.PostForm.Get("ts")] = posted{Channel: r.PostForm.Get("channel"), Text: r.PostForm.Get("text"), Blocks: r.PostForm.Get("blocks"), TS: r.PostForm.Get("ts")}
		answer["ts"] = r.PostForm.Get("ts")
	case "chat.postEphemeral":
		f.ephemerals = append(f.ephemerals, posted{Channel: r.PostForm.Get("channel"), Thread: r.PostForm.Get("thread_ts"), Text: r.PostForm.Get("user") + ": " + r.PostForm.Get("text")})
	case "conversations.open":
		answer["channel"] = map[string]any{"id": "D0" + r.PostForm.Get("users")}
	case "views.open":
		f.views = append(f.views, r.PostForm.Get("trigger_id")+" "+r.PostForm.Get("view"))
	case "users.list":
		if f.limited > 0 {
			f.limited--
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		from, _ := strconv.Atoi(r.PostForm.Get("cursor"))
		limit, _ := strconv.Atoi(r.PostForm.Get("limit"))
		if limit <= 0 {
			limit = 1000
		}
		end := min(from+limit, len(f.members))
		next := ""
		if end < len(f.members) {
			next = strconv.Itoa(end)
		}
		answer["members"], answer["response_metadata"] = f.members[min(from, end):end], map[string]any{"next_cursor": next}
	case "reactions.add":
		f.marks[r.PostForm.Get("timestamp")] = true
		f.marked = append(f.marked, r.PostForm.Get("timestamp"))
	case "reactions.remove":
		delete(f.marks, r.PostForm.Get("timestamp"))
	}
	_ = json.NewEncoder(w).Encode(answer)
}

func (f *fakeSlack) download(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, ok := f.files[strings.TrimPrefix(r.URL.Path, "/files/")]
	if !ok || r.Header.Get("Authorization") != "Bearer "+testBot {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	_, _ = io.WriteString(w, body)
}

func (f *fakeSlack) upload(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "" {
		http.Error(w, "no token here", http.StatusBadRequest)
		return
	}
	if f.slowUploads > 0 {
		f.slowUploads--
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	f.uploads[strings.TrimPrefix(r.URL.Path, "/upload/")] = data
	_, _ = io.WriteString(w, "OK")
}

const fakePingEvery = 5 * time.Second

func (f *fakeSlack) socket(ws *websocket.Conn) {
	_ = websocket.JSON.Send(ws, map[string]any{"type": "hello", "connection_info": map[string]string{"app_id": f.appID}})
	f.mu.Lock()
	f.conns = append(f.conns, ws)
	f.mu.Unlock()
	f.connected <- ws
	done := make(chan struct{})
	defer close(done)
	go func() {
		tick := time.NewTicker(fakePingEvery)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				if pingCodec.Send(ws, nil) != nil {
					return
				}
				f.mu.Lock()
				f.pings++
				f.mu.Unlock()
			}
		}
	}()
	for {
		var ack map[string]string
		if err := websocket.JSON.Receive(ws, &ack); err != nil {
			return
		}
		f.mu.Lock()
		f.acks = append(f.acks, ack["envelope_id"])
		f.mu.Unlock()
	}
}

func (f *fakeSlack) waitConnected(t *testing.T) *websocket.Conn {
	t.Helper()
	select {
	case ws := <-f.connected:
		return ws
	case <-time.After(5 * time.Second):
		t.Fatal("the bot never connected")
	}
	return nil
}

var envelopes atomic.Int64

// dm sends a direct message event over ws and answers its ts.
func dm(t *testing.T, ws *websocket.Conn, user, text, ts, thread string, extra map[string]any) {
	t.Helper()
	envelope := envelopes.Add(1)
	ev := map[string]any{"type": "message", "channel": "D0" + user, "channel_type": "im", "user": user, "text": text, "ts": ts}
	if thread != "" {
		ev["thread_ts"] = thread
	}
	for k, v := range extra {
		ev[k] = v
	}
	payload := map[string]any{"type": "event_callback", "team_id": testTeam, "event_id": fmt.Sprintf("Ev%d", envelope), "event": ev}
	if id, ok := extra["event_id"]; ok {
		payload["event_id"] = id
		delete(ev, "event_id")
	}
	if err := websocket.JSON.Send(ws, map[string]any{"type": "events_api", "envelope_id": fmt.Sprintf("env%d", envelope), "payload": payload}); err != nil {
		t.Fatalf("send: %v", err)
	}
}

// click sends a click of user on the button action of the message ts in a
// channel's thread over ws.
func click(t *testing.T, ws *websocket.Conn, user, channel, ts, thread, action, value string) {
	t.Helper()
	envelope := envelopes.Add(1)
	payload := map[string]any{"type": "block_actions", "team": map[string]string{"id": testTeam}, "user": map[string]string{"id": user}, "trigger_id": fmt.Sprintf("trig%d", envelope),
		"container": map[string]any{"type": "message", "channel_id": channel, "message_ts": ts, "thread_ts": thread},
		"message":   map[string]any{"ts": ts, "thread_ts": thread},
		"actions":   []map[string]string{{"action_id": action, "value": value}}}
	if err := websocket.JSON.Send(ws, map[string]any{"type": "interactive", "envelope_id": fmt.Sprintf("env%d", envelope), "payload": payload}); err != nil {
		t.Fatalf("send: %v", err)
	}
}

// submit sends a form of user over ws: its place and the words per block.
func submit(t *testing.T, ws *websocket.Conn, user, place string, words map[string]string) {
	t.Helper()
	envelope := envelopes.Add(1)
	values := map[string]any{}
	for id, text := range words {
		values[id] = map[string]any{"words": map[string]string{"type": "plain_text_input", "value": text}}
	}
	payload := map[string]any{"type": "view_submission", "team": map[string]string{"id": testTeam}, "user": map[string]string{"id": user},
		"view": map[string]any{"callback_id": "ask-form", "private_metadata": place, "state": map[string]any{"values": values}}}
	if err := websocket.JSON.Send(ws, map[string]any{"type": "interactive", "envelope_id": fmt.Sprintf("env%d", envelope), "payload": payload}); err != nil {
		t.Fatalf("send: %v", err)
	}
}

// inGroup sends a message of user in the group DM testGroup over ws, as the
// message event Slack hands for every message there, or as a mention event,
// under an event id of its own.
func inGroup(t *testing.T, ws *websocket.Conn, kind, user, text, ts, thread string) {
	t.Helper()
	ev := map[string]any{"type": "message", "channel": testGroup, "channel_type": "mpim", "user": user, "text": text, "ts": ts}
	if kind == "app_mention" {
		ev = map[string]any{"type": "app_mention", "channel": testGroup, "user": user, "text": text, "ts": ts}
	}
	if thread != "" {
		ev["thread_ts"] = thread
	}
	send(t, ws, ev, "")
}

// mention sends a mention of the bot in a channel over ws.
func mention(t *testing.T, ws *websocket.Conn, user, text, ts, thread string) {
	t.Helper()
	envelope := envelopes.Add(1)
	ev := map[string]any{"type": "app_mention", "channel": "C0GENERAL", "user": user, "text": text, "ts": ts}
	if thread != "" {
		ev["thread_ts"] = thread
	}
	payload := map[string]any{"type": "event_callback", "team_id": testTeam, "event_id": fmt.Sprintf("Ev%d", envelope), "event": ev}
	if err := websocket.JSON.Send(ws, map[string]any{"type": "events_api", "envelope_id": fmt.Sprintf("env%d", envelope), "payload": payload}); err != nil {
		t.Fatalf("send: %v", err)
	}
}

func (f *fakeSlack) sharedNames() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return texts(f.shared)
}

func (f *fakeSlack) snapshot() ([]posted, map[string]bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	marks := map[string]bool{}
	for k, v := range f.marks {
		marks[k] = v
	}
	return append([]posted(nil), f.posts...), marks
}

// fakeApps is the assistants side: each New makes one, every message is
// written as the adapter would hand it over. The first message of an
// assistant counts as its start.
type fakeApps struct {
	mu        sync.Mutex
	threads   map[string]*chatbot.Thread
	stamps    map[string]int
	starts    []string
	sends     []string
	prompts   []chatbot.Prompt
	files     map[string]string
	workspace *assistant.Workspace
	next      int
	kick      func()
	// waiting are the approvals that wait, decided how each was decided.
	waiting []chatbot.Approval
	decided []string
	// coders are the coders installed, one unless a test says more, and
	// coderOf the coder each assistant was made on.
	coders  []chatbot.Coder
	coderOf map[string]string
	// starting holds New back until it hands over how the start ends.
	starting chan error
}

func newFakeApps() *fakeApps {
	return &fakeApps{threads: map[string]*chatbot.Thread{}, stamps: map[string]int{}, files: map[string]string{},
		coders: []chatbot.Coder{{ID: "claude", Name: "Claude"}}, coderOf: map[string]string{}}
}

func (a *fakeApps) New(coder string) (string, error) {
	a.mu.Lock()
	a.next++
	id := fmt.Sprintf("a%d", a.next)
	a.threads[id] = &chatbot.Thread{}
	a.coderOf[id] = coder
	starting := a.starting
	a.mu.Unlock()
	if starting == nil {
		return id, nil
	}
	return id, <-starting
}

// holdStart lets every start wait until end says how it ends.
func (a *fakeApps) holdStart(t *testing.T) (end func(error)) {
	starting := make(chan error, 1)
	a.mu.Lock()
	a.starting = starting
	a.mu.Unlock()
	end = func(err error) {
		select {
		case starting <- err:
		default:
		}
	}
	t.Cleanup(func() { end(nil) })
	return end
}

func (a *fakeApps) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.threads)
}

func (a *fakeApps) Coders() []chatbot.Coder {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.coders)
}

func (a *fakeApps) Attach(id, name string, size int64, src io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(src, 1<<20))
	if err != nil {
		return "", err
	}
	if size > 1<<10 {
		return "", errors.New("That file is too large.")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.files[id+"/"+name] = string(data)
	return name, nil
}

func (a *fakeApps) Send(id string, p chatbot.Prompt) (string, error) {
	a.mu.Lock()
	a.prompts = append(a.prompts, p)
	if th, ok := a.threads[id]; ok && len(th.Messages) == 0 {
		a.starts = append(a.starts, p.Text)
	} else {
		a.sends = append(a.sends, id+":"+p.Text)
	}
	a.mu.Unlock()
	return a.write(id, chatbot.Message{Kind: chatbot.KindTyped, Text: p.Text, Files: attached(p.Files), Settled: true}, true)
}

// attached are files of a message, by the names the page stored them under.
func attached(names []string) []chatbot.File {
	var out []chatbot.File
	for _, name := range names {
		out = append(out, chatbot.File{Name: name, Path: "user-upload/" + name})
	}
	return out
}

const fileAssistant = "11111111-1111-4111-8111-111111111111"

func (a *fakeApps) fileDir(t *testing.T) string {
	t.Helper()
	_, workspace, err := assistant.New(t.TempDir(), nil, assistant.Cockpit{})
	if err != nil {
		t.Fatal(err)
	}
	a.workspace = workspace
	return workspace.Dir(fileAssistant)
}

func (a *fakeApps) File(_, link string) (string, error) {
	_, real, ok := a.workspace.Files(fileAssistant).Link(link)
	if !ok {
		return "", errors.New("no file")
	}
	return real, nil
}

// write appends m to the thread of id, working says a turn runs after it.
func (a *fakeApps) write(id string, m chatbot.Message, working bool) (string, error) {
	a.mu.Lock()
	th, ok := a.threads[id]
	if !ok {
		a.mu.Unlock()
		return "", fmt.Errorf("gone")
	}
	a.next++
	m.ID = fmt.Sprintf("m%d", a.next)
	m.At = time.Now()
	th.Messages = append(th.Messages, m)
	th.Working = working
	a.stamps[id]++
	kick := a.kick
	a.mu.Unlock()
	if kick != nil {
		kick()
	}
	return m.ID, nil
}

func (a *fakeApps) answer(id, text string) {
	_, _ = a.write(id, chatbot.Message{Kind: chatbot.KindAnswer, Text: text, Settled: true}, false)
}

func (a *fakeApps) remove(id string) {
	a.mu.Lock()
	delete(a.threads, id)
	delete(a.stamps, id)
	kick := a.kick
	a.mu.Unlock()
	kick()
}

// Keep stores picks on the questions of message, the way a draft holds
// them.
func (a *fakeApps) Keep(id, message string, picks []chatbot.Pick) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	th, ok := a.threads[id]
	if !ok {
		return errors.New("gone")
	}
	for i := range th.Messages {
		if m := &th.Messages[i]; m.ID == message && m.Ask != nil {
			if m.Ask.Answered || m.Ask.Passed {
				return errors.New("These questions are already answered.")
			}
			ask := *m.Ask
			ask.Picks = picks
			m.Ask = &ask
			a.stamps[id]++
			return nil
		}
	}
	return errors.New("That answer asks nothing.")
}

// Answer sends the picks as a member's message answering message.
func (a *fakeApps) Answer(id, message string, picks []chatbot.Pick, from chatbot.From) (string, error) {
	a.mu.Lock()
	th, ok := a.threads[id]
	if !ok {
		a.mu.Unlock()
		return "", errors.New("gone")
	}
	for i := range th.Messages {
		if m := &th.Messages[i]; m.ID == message && m.Ask != nil {
			for _, p := range picks {
				if len(p.Options) == 0 && p.Text == "" {
					a.mu.Unlock()
					return "", errors.New("Answer every question first.")
				}
			}
			ask := *m.Ask
			ask.Picks, ask.Answered = picks, true
			m.Ask = &ask
		}
	}
	a.sends = append(a.sends, id+":answers from "+from.Name+" in "+from.Place)
	a.mu.Unlock()
	return a.write(id, chatbot.Message{Kind: chatbot.KindTyped, Text: "the answers", Answers: message, Settled: true}, true)
}

func (a *fakeApps) Hear(context.Context, []byte) (string, error) {
	return "", errors.New("Speech to text is off in the cockpit.")
}

func (a *fakeApps) Approvals() []chatbot.Approval {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]chatbot.Approval(nil), a.waiting...)
}

func (a *fakeApps) Decide(id, approval string, approve bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	i := slices.IndexFunc(a.waiting, func(w chatbot.Approval) bool { return w.ID == approval && w.Assistant == id })
	if i < 0 {
		return errors.New("This approval is no longer open.")
	}
	a.waiting = slices.Delete(a.waiting, i, i+1)
	a.decided = append(a.decided, fmt.Sprintf("%s %t", approval, approve))
	return nil
}

func (a *fakeApps) Read(id string) (chatbot.Thread, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	th, ok := a.threads[id]
	if !ok {
		return chatbot.Thread{}, false
	}
	messages := slices.Clone(th.Messages)
	for i, m := range messages {
		if m.Kind == chatbot.KindAnswer && a.workspace != nil {
			messages[i].Text = a.workspace.Files(fileAssistant).LinkSpaces(m.Text)
		}
	}
	return chatbot.Thread{Working: th.Working, Messages: messages}, true
}

func (a *fakeApps) Title(id string) string { return "Title " + id }

func (a *fakeApps) Stamps() map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[string]string{}
	for id, n := range a.stamps {
		out[id] = fmt.Sprint(n)
	}
	for id := range a.threads {
		if _, ok := out[id]; !ok {
			out[id] = "0"
		}
	}
	return out
}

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
