package telegram

import (
	"context"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/marein/dev-cockpit/internal/chatbot"
)

// started runs a bot on the fake with the token set, the owner bound where
// bound says so, and waits until it polls.
func started(t *testing.T, f *fakeTelegram, apps *fakeApps, dir string, bound bool) *Service {
	t.Helper()
	s := New(dir, f.srv.URL, apps)
	apps.kick = s.Kick
	if err := s.SetToken(testToken); err != nil {
		t.Fatalf("set token: %v", err)
	}
	t.Cleanup(func() { _ = s.RemoveToken() })
	eventually(t, "connected", func() bool { return s.Status().State == StateConnected })
	if bound && s.Status().Owner == "" {
		if _, err := s.core.SetOwner("1001", "123456789"); err != nil {
			t.Fatalf("bind: %v", err)
		}
	}
	return s
}

func TestTheTokenLeavesNoErrorText(t *testing.T) {
	gone := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj, _ := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		conn.Close()
	}))
	defer gone.Close()
	chatty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: ` + r.URL.Path + ` and bot987:OTHERsecret_token"}`))
	}))
	defer chatty.Close()
	for _, root := range []string{gone.URL, chatty.URL, "http://127.0.0.1:1", "http://bad host"} {
		c := newClient(root, testToken)
		_, fetchErr := c.fetch(context.Background(), "documents/file_1.txt", 10)
		for _, err := range []error{
			c.call(context.Background(), "getMe", struct{}{}, nil),
			fetchErr,
			c.upload(context.Background(), "sendDocument", func(mw *multipart.Writer) error { return mw.WriteField("chat_id", "1") }, nil),
		} {
			if err == nil {
				t.Fatalf("%s: no error", root)
			}
			var lost *unreachable
			text := err.Error()
			if errors.As(err, &lost) {
				text += " " + lost.why
			}
			if strings.Contains(text, testToken) || strings.Contains(text, "AAHfake") || strings.Contains(text, "OTHERsecret") {
				t.Fatalf("%s: the error holds the token: %q", root, text)
			}
		}
	}
	if _, err := newClient(chatty.URL, testToken).fetch(context.Background(), "../bot/secret", 10); err == nil {
		t.Fatal("a file path that steps up was fetched")
	}
}

func TestATokenOfTheWrongShapeIsRefusedAndNothingRunsWithoutOne(t *testing.T) {
	f := newFakeTelegram(t)
	s := New(t.TempDir(), f.srv.URL, newFakeApps())
	s.Start()
	if s.run.Load() != nil || s.Status().Set || f.count("getMe") != 0 {
		t.Fatal("a bot without a token runs")
	}
	for _, bad := range []string{"xoxb-123", "123456789", "123:short", "abc:" + strings.Repeat("a", 30), "123456789:" + strings.Repeat("a", 30) + " x"} {
		if err := s.SetToken(bad); err != ErrToken {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if s.run.Load() != nil {
		t.Fatal("a refused token runs")
	}
}

func TestTheOwnerBindsWithALinkThatIsSpentOnce(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	logs := logged(t)
	s := started(t, f, apps, t.TempDir(), false)
	f.say(testOwner, "hello", 0, false)
	f.say(testAnna, "/start guess", 0, false)
	time.Sleep(500 * time.Millisecond)
	if len(f.snapshot()) != 0 || len(apps.started()) != 0 {
		t.Fatalf("an unbound bot answered: %+v", f.snapshot())
	}
	if err := s.MakeLink(); err != nil {
		t.Fatalf("make link: %v", err)
	}
	link := s.Status().Link
	code, ok := strings.CutPrefix(link, "https://t.me/test_cockpit_bot?start=")
	if !ok || len(code) < 16 {
		t.Fatalf("the link is %q", link)
	}
	f.say(testOwner, "/start "+code, 0, false)
	eventually(t, "bound", func() bool { return s.Status().Owner == "1001" })
	eventually(t, "told", func() bool {
		s := f.snapshot()
		return len(s) == 1 && strings.HasPrefix(s[0].Text, "You own this bot now.")
	})
	if s.Status().Link != "" {
		t.Fatal("the link stands after it bound")
	}
	if p := s.Owner("1001"); p.Name != "Markus" || p.Handle != "markus" {
		t.Fatalf("the owner reads %+v", p)
	}
	f.say(testAnna, "/start "+code, 0, false)
	f.say(testAnna, "let me in", 0, false)
	time.Sleep(500 * time.Millisecond)
	if s.Status().Owner != "1001" || len(apps.started()) != 0 || len(f.snapshot()) != 1 {
		t.Fatalf("a spent link bound again or Anna started a turn: owner %q", s.Status().Owner)
	}
	if n := strings.Count(logs(), "1002"); n != 2 || strings.Contains(logs(), "let me in") || strings.Contains(logs(), code) {
		t.Fatalf("the log names Anna %d times or holds a text: %s", n, logs())
	}
	if raw, _ := os.ReadFile(filepath.Join(s.dir, "owner.json")); strings.Contains(string(raw), "Markus") {
		t.Fatal("the owner's name is stored")
	}
	if err := s.Unbind(); err != nil || s.Status().Owner != "" {
		t.Fatalf("unbind: %v", err)
	}
}

func TestUnbindLetsTheOwnersTopicsGo(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	s := started(t, f, apps, t.TempDir(), true)
	f.say(testOwner, "start one", 0, false)
	eventually(t, "a topic", func() bool { return len(s.Links()) == 1 })
	apps.answer("a1", "before the unbind")
	eventually(t, "the answer in the topic", func() bool { return len(f.snapshot()) == 1 })
	if err := s.Unbind(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the topic let go", func() bool { return len(s.Links()) == 0 })
	if _, err := s.core.SetOwner("1002", "123456789"); err != nil {
		t.Fatal(err)
	}
	apps.answer("a1", "after the unbind")
	_, _ = apps.write("a1", chatbot.Message{Kind: chatbot.KindTyped, Text: "typed in the cockpit", Settled: true}, false)
	time.Sleep(500 * time.Millisecond)
	for _, m := range f.snapshot() {
		if m.Chat == testOwner && m.Thread != 0 && m.Text != "before the unbind" {
			t.Fatalf("the old owner's topic still gets %q", m.Text)
		}
	}
}

func TestAMessageOfTheMainChatOpensATopicAndATopicKeepsItsAssistant(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	dir := t.TempDir()
	s := started(t, f, apps, dir, true)
	asked := f.say(testOwner, "Fix the **flaky** test", 0, false)
	eventually(t, "a topic", func() bool { return len(apps.started()) == 1 && len(f.topics[testOwner]) == 1 })
	if f.topics[testOwner][0] != "2 Fix the **flaky** test" {
		t.Fatalf("the topic is %q", f.topics[testOwner][0])
	}
	topic := int64(2)
	eventually(t, "the working mark", func() bool { return f.mark(testOwner, asked) == workingMark })
	apps.answer("a1", "# Done\n\n**Bold** and `code` with <tags> & [a link](https://example.com/?a=1&b=2).\n\n- one\n- two")
	eventually(t, "the answer", func() bool { return len(f.snapshot()) == 1 })
	got := f.snapshot()[0]
	want := "<b>Done</b>\n\n<b>Bold</b> and <code>code</code> with &lt;tags&gt; &amp; <a href=\"https://example.com/?a=1&amp;b=2\">a link</a>.\n\n• one\n• two"
	if got.Thread != topic || got.Mode != "HTML" || got.Text != want {
		t.Fatalf("the answer is %+v", got)
	}
	eventually(t, "the mark gone", func() bool { return f.mark(testOwner, asked) == "" })
	f.say(testOwner, "and the other one", topic, true)
	eventually(t, "the same assistant", func() bool { return len(apps.said("a1")) == 2 })
	if p := apps.prompt("a1", 1); p.From.Place != place || p.From.Name != "Markus" || p.From.Voice {
		t.Fatalf("the prompt came from %+v", p.From)
	}
	if links := s.Links(); links["a1"] != "https://t.me/test_cockpit_bot/2" {
		t.Fatalf("the links are %v", links)
	}
	f.mu.Lock()
	f.topics[testOwner] = append(f.topics[testOwner], "9 made by hand")
	f.messages[testOwner] = 9
	f.mu.Unlock()
	f.say(testOwner, "in a topic of my own", 9, true)
	eventually(t, "a new assistant in it", func() bool { return len(apps.started()) == 2 && len(apps.said("a2")) == 1 })
	apps.answer("a2", "here")
	eventually(t, "its answer in its topic", func() bool { s := f.snapshot(); return len(s) == 2 && s[1].Thread == 9 })
	if len(f.topics[testOwner]) != 2 {
		t.Fatalf("a message in a topic opened another: %v", f.topics[testOwner])
	}
}

func TestNothingIsHandledTwiceAfterARestart(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	dir := t.TempDir()
	s := started(t, f, apps, dir, true)
	f.say(testOwner, "start one", 0, false)
	eventually(t, "an assistant", func() bool { return len(apps.started()) == 1 })
	f.say(testOwner, "and go on", 2, true)
	eventually(t, "the second message", func() bool { return len(apps.said("a1")) == 2 })
	if err := s.RemoveToken(); err != nil {
		t.Fatal(err)
	}
	polls := f.pollCount()
	time.Sleep(400 * time.Millisecond)
	if f.pollCount() != polls {
		t.Fatal("the bot polls without a token")
	}
	f.say(testOwner, "while it was off", 2, true)
	f.again()
	s = started(t, f, apps, dir, true)
	eventually(t, "the message of the gap", func() bool { return len(apps.said("a1")) == 3 })
	time.Sleep(500 * time.Millisecond)
	if len(apps.started()) != 1 || len(apps.said("a1")) != 3 || len(f.topics[testOwner]) != 1 {
		t.Fatalf("a message was handled twice: %d assistants, %v, topics %v", len(apps.started()), apps.said("a1"), f.topics[testOwner])
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "telegram", "updates.json")); strings.Contains(string(raw), testToken) {
		t.Fatal("the offset file holds the token")
	}
}

// An offset older than the day Telegram keeps updates protects nothing and
// may pass over the ids Telegram counts on from after a quiet week.
func TestAnOffsetOlderThanADayIsLetGo(t *testing.T) {
	s := New(t.TempDir(), "http://127.0.0.1:1", newFakeApps())
	r := &session{svc: s}
	r.keepOffset("7", 99)
	if r.offset("7") != 99 || r.offset("8") != 0 {
		t.Fatal("the offset is not kept under its bot")
	}
	st := r.readUpdates("7")
	st.At = time.Now().Add(-25 * time.Hour)
	r.writeUpdates(st)
	if r.offset("7") != 0 {
		t.Fatal("an offset of yesterday is used")
	}
}

func TestALongAnswerArrivesWholeInPiecesBelowTheLimit(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	started(t, f, apps, t.TempDir(), true)
	f.say(testOwner, "write a lot", 0, false)
	eventually(t, "an assistant", func() bool { return len(apps.started()) == 1 })
	var paragraphs []string
	for i := range 40 {
		paragraphs = append(paragraphs, "Paragraph "+strings.Repeat("🙂", 30)+" "+strings.Repeat("words & more ", 15)+strings.Repeat("x", i+1))
	}
	apps.answer("a1", strings.Join(paragraphs, "\n\n"))
	eventually(t, "the pieces", func() bool { return len(f.snapshot()) > 2 })
	time.Sleep(300 * time.Millisecond)
	var all []string
	for _, p := range f.snapshot() {
		if n := len(utf16.Encode([]rune(p.Text))); n > maxMessage {
			t.Fatalf("a piece is %d units long", n)
		}
		all = append(all, strings.Split(p.Text, "\n\n")...)
	}
	for i, p := range paragraphs {
		if all[i] != strings.ReplaceAll(p, "&", "&amp;") {
			t.Fatalf("paragraph %d arrived as %q", i, all[i])
		}
	}
}

func TestARefusedFormatGoesAgainAsPlainTextAndA429Waits(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	started(t, f, apps, t.TempDir(), true)
	f.say(testOwner, "go", 0, false)
	eventually(t, "an assistant", func() bool { return len(apps.started()) == 1 })
	f.mu.Lock()
	f.refuseFormat, f.limit = true, 1
	f.mu.Unlock()
	at := time.Now()
	apps.answer("a1", "**bold** and [docs](https://example.com) & <b>")
	eventually(t, "the plain answer", func() bool { return len(f.snapshot()) == 1 })
	got := f.snapshot()[0]
	if got.Mode != "" || got.Text != "bold and docs (https://example.com) & <b>" {
		t.Fatalf("the plain answer is %+v", got)
	}
	if time.Since(at) < time.Second {
		t.Fatal("the bot did not wait for retry_after")
	}
}

func TestAMessageWithoutItsTopicStartsANewAssistantAndALostTopicIsLetGo(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	logs := logged(t)
	started(t, f, apps, t.TempDir(), true)
	f.say(testOwner, "first", 0, false)
	eventually(t, "an assistant", func() bool { return len(apps.started()) == 1 })
	f.say(testOwner, "typed in the topic", 0, true)
	f.say(testOwner, "typed in the topic again", 0, true)
	eventually(t, "new assistants", func() bool { return len(apps.started()) == 3 })
	if len(apps.said("a1")) != 1 {
		t.Fatalf("a message without its topic reached the first assistant: %v", apps.said("a1"))
	}
	if n := strings.Count(logs(), "without its topic"); n != 1 {
		t.Fatalf("the log names it %d times", n)
	}
	f.mu.Lock()
	f.lost[2] = true
	f.mu.Unlock()
	apps.answer("a1", "lost")
	eventually(t, "let go", func() bool {
		return strings.Contains(logs(), "is cut loose: Telegram answered: Bad Request: message thread not found")
	})
	apps.answer("a2", "found")
	eventually(t, "the other topic", func() bool {
		s := f.snapshot()
		return len(s) == 1 && s[0].Text == "found" && s[0].Thread != 2
	})
	f.mu.Lock()
	f.lost[2] = false
	f.mu.Unlock()
	f.say(testOwner, "back in the old topic", 2, true)
	eventually(t, "a new assistant there", func() bool { return len(apps.started()) == 4 && len(apps.said("a4")) == 1 })
	if len(apps.said("a1")) != 1 {
		t.Fatal("a let go topic still reaches its assistant")
	}
}

func TestAWebhookStopsAndASecondPollerSaysSo(t *testing.T) {
	f := newFakeTelegram(t)
	f.webhook = "https://example.com/hook"
	s := New(t.TempDir(), f.srv.URL, newFakeApps())
	if err := s.SetToken(testToken); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.RemoveToken() })
	eventually(t, "stopped", func() bool { st := s.Status(); return st.State == StateStopped && st.At == AtBot })
	if !strings.Contains(s.Status().Error, "webhook") {
		t.Fatalf("the error reads %q", s.Status().Error)
	}
	f.mu.Lock()
	f.webhook, f.conflict = "", 3
	f.mu.Unlock()
	if err := s.SetToken(""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the rival named", func() bool { return strings.Contains(s.Status().Error, "Another program reads this bot's messages.") })
	deadline := time.Now().Add(15 * time.Second)
	for s.Status().State != StateConnected && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if s.Status().State != StateConnected {
		t.Fatalf("the bot did not come back: %+v", s.Status())
	}
}

func TestTopicModeOffSaysSo(t *testing.T) {
	f := newFakeTelegram(t)
	f.noTopics = true
	apps := newFakeApps()
	s := started(t, f, apps, t.TempDir(), true)
	if !s.Status().NoTopics {
		t.Fatal("topic mode off is not shown")
	}
	f.say(testOwner, "hello", 0, false)
	eventually(t, "told", func() bool { s := f.snapshot(); return len(s) == 1 && strings.Contains(s[0].Text, "Threaded Mode") })
	if len(apps.started()) != 0 {
		t.Fatal("an assistant started without a topic")
	}
}

func TestComposeKeepsWhatTheCockpitTyped(t *testing.T) {
	r := &session{}
	pieces := r.Compose(chatbot.Message{Kind: chatbot.KindTyped, Text: "**not bold** <b>", Files: attached([]string{"a&b.txt", "c.png", "d.JPG"})})
	if len(pieces) != 3 || piece(pieces[0]) != "<i>Written in the cockpit</i>\n**not bold** &lt;b&gt;" || len(pieces[1].Files) != 2 || pieces[2].Files[0].Name != "a&b.txt" {
		t.Fatalf("the pieces are %+v", pieces)
	}
}

// Quotes stand above the text in their order, each with its author or file and
// its reply, everything as typed. A message of quotes alone is not empty.
func TestComposeShowsQuotes(t *testing.T) {
	r := &session{}
	pieces := r.Compose(chatbot.Message{Kind: chatbot.KindTyped, Text: "Go on.", Quotes: []chatbot.Quote{{Of: "Assistant", Text: "a < b & *c* `d`\ntwo", Reply: "x & y"}, {Of: "From a.md", Text: "three"}}})
	want := "<i>Written in the cockpit</i>\nAssistant:\n<blockquote>a &lt; b &amp; *c* `d`\ntwo</blockquote>\nx &amp; y\n\nFrom a.md:\n<blockquote>three</blockquote>\n\nGo on."
	if len(pieces) != 1 || piece(pieces[0]) != want {
		t.Fatalf("the pieces are %+v", pieces)
	}
	pieces = r.Compose(chatbot.Message{Kind: chatbot.KindTyped, Source: "a shared link", Guest: "Rita", Quotes: []chatbot.Quote{{Of: "Owner", Text: "alone"}}})
	if len(pieces) != 1 || piece(pieces[0]) != "<i>Written by Rita through a shared link</i>\nOwner:\n<blockquote>alone</blockquote>" {
		t.Fatalf("the pieces are %+v", pieces)
	}
	quote := chatbot.Quote{Of: "Assistant", Text: strings.Repeat("\"", 260), Reply: strings.Repeat("long reply ", 500)}
	pieces = r.Compose(chatbot.Message{Kind: chatbot.KindTyped, Text: strings.Repeat("text ", 900), Quotes: []chatbot.Quote{quote, quote}})
	if len(pieces) < 4 {
		t.Fatalf("%d pieces", len(pieces))
	}
	for _, p := range pieces {
		if size(piece(p)) > maxMessage || strings.Count(p.Text, "<blockquote>") != strings.Count(p.Text, "</blockquote>") {
			t.Fatalf("a piece reads %q", p.Text)
		}
	}
}
