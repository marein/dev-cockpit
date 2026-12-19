package telegram

import (
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/chatbot"
)

const testPage = "https://cockpit.test/assistants/"

// inTopic are the texts the bot sent into a topic of the owner.
func inTopic(f *fakeTelegram, thread int64) []string {
	var out []string
	for _, m := range f.snapshot() {
		if m.Chat == testOwner && m.Thread == thread {
			out = append(out, m.Text)
		}
	}
	return out
}

func TestTyingNeedsTheConnectionAndAnOwner(t *testing.T) {
	var none *Service
	if set, why := none.Tying(); set || why != "" {
		t.Fatalf("a cockpit without the bot offers %t %q", set, why)
	}
	if set, why := New(t.TempDir(), "http://127.0.0.1:1", newFakeApps()).Tying(); set || why != "" {
		t.Fatalf("a bot without a token offers %t %q", set, why)
	}
	f := newFakeTelegram(t)
	apps := newFakeApps()
	s := started(t, f, apps, t.TempDir(), false)
	if set, why := s.Tying(); !set || why != "Telegram has no owner" {
		t.Fatalf("an unbound bot offers %t %q", set, why)
	}
	id, _ := apps.New("claude")
	if err := s.Bring(id, testPage+id); err == nil || err.Error() != "Telegram has no owner." {
		t.Fatalf("an unbound bot brought: %v", err)
	}
	if f.count("createForumTopic") != 0 {
		t.Fatal("an unbound bot opened a topic")
	}
}

// Bring opens a topic named after the assistant, whose first message links
// its page. Only what follows reaches it, also after a restart, and the
// owner's message there goes to that assistant.
func TestBringOpensATopicInTheOwnersDirectMessageAndReplaysNothing(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	dir := t.TempDir()
	s := started(t, f, apps, dir, true)
	if set, why := s.Tying(); !set || why != "" {
		t.Fatalf("a connected bot with an owner offers %t %q", set, why)
	}
	id, _ := apps.New("claude")
	apps.answer(id, "written before the tie")
	if err := s.Bring(id, testPage+id+"?a=1&b=2"); err != nil {
		t.Fatal(err)
	}
	if len(f.topics[testOwner]) != 1 || f.topics[testOwner][0] != "1 Title a1" {
		t.Fatalf("the topics are %v", f.topics[testOwner])
	}
	topic := int64(1)
	want := `This topic is tied to the assistant <a href="https://cockpit.test/assistants/a1?a=1&amp;b=2">Title a1</a>. A message here goes to it, and it posts here.`
	if got := inTopic(f, topic); len(got) != 1 || got[0] != want || f.snapshot()[0].Mode != "HTML" {
		t.Fatalf("the topic holds %q", got)
	}
	if link := s.Links()[id]; link != "https://t.me/test_cockpit_bot/1" {
		t.Fatalf("the link is %q", link)
	}
	if err := s.Bring(id, testPage+id); err == nil || err.Error() != "This assistant is already tied to a Telegram topic." {
		t.Fatalf("a second bring answered %v", err)
	}
	apps.answer(id, "written after the tie")
	eventually(t, "the answer in the topic", func() bool { return len(inTopic(f, topic)) == 2 })
	if got := inTopic(f, topic); got[1] != "written after the tie" {
		t.Fatalf("the topic holds %q", got)
	}

	if err := s.RemoveToken(); err != nil {
		t.Fatal(err)
	}
	s = started(t, f, apps, dir, true)
	apps.answer(id, "written after the restart")
	eventually(t, "the answer after the restart", func() bool { return len(inTopic(f, topic)) == 3 })
	f.say(testOwner, "a message in the brought topic", topic, true)
	eventually(t, "the same assistant", func() bool { return len(apps.said(id)) == 1 })
	time.Sleep(300 * time.Millisecond)
	if len(apps.started()) != 1 || len(f.topics[testOwner]) != 1 {
		t.Fatalf("a message in the topic started %v in %v", apps.started(), f.topics[testOwner])
	}
	for _, m := range f.snapshot() {
		if strings.Contains(m.Text, "before the tie") {
			t.Fatalf("the topic got %q", m.Text)
		}
	}
}

// A topic whose first message fails is deleted again, and a bot with
// topics off says what to turn on.
func TestABringThatFailsLeavesNoTopic(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	s := started(t, f, apps, t.TempDir(), true)
	id, _ := apps.New("claude")
	f.mu.Lock()
	f.limit = 1
	f.mu.Unlock()
	err := s.Bring(id, testPage+id)
	if err == nil || !strings.HasPrefix(err.Error(), "The first message could not be posted. Telegram answered: Too Many Requests") || strings.Contains(err.Error(), testToken) {
		t.Fatalf("a failed first message answered %v", err)
	}
	if f.count("deleteForumTopic") != 1 || !f.lost[1] || len(s.Links()) != 0 {
		t.Fatalf("the topic stays: %d deletes, links %v", f.count("deleteForumTopic"), s.Links())
	}
	f.mu.Lock()
	f.noTopics = true
	f.mu.Unlock()
	if err := s.Bring(id, testPage+id); err == nil || err.Error() != "No topic could be opened. Turn on Threaded Mode for this bot in BotFather." {
		t.Fatalf("a bot with topics off answered %v", err)
	}
}

// Untie posts one last note, closes the topic's approval and lets the topic
// go: the assistant posts there no more, a new message there starts a new
// assistant.
func TestUntieSendsALastNoteAndTheTopicStartsANewAssistant(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	s := started(t, f, apps, t.TempDir(), true)
	id, _ := apps.New("claude")
	if err := s.Bring(id, testPage+id); err != nil {
		t.Fatal(err)
	}
	topic := int64(1)
	apps.mu.Lock()
	apps.waiting = []chatbot.Approval{{ID: "ap1", Assistant: id, What: "Delete a file"}}
	apps.mu.Unlock()
	s.Kick()
	var post sent
	eventually(t, "the approval in the topic", func() bool { var ok bool; post, ok = keyed(f, topic, "approval-approve ap1"); return ok })

	if err := s.Untie(id); err != nil {
		t.Fatal(err)
	}
	if s.Links()[id] != "" {
		t.Fatal("the row still shows the topic")
	}
	note := "This topic is no longer tied to the assistant <b>Title a1</b>. A new message here starts a new assistant."
	eventually(t, "the last note", func() bool { got := inTopic(f, topic); return got[len(got)-1] == note })
	eventually(t, "the approval closed", func() bool {
		now := f.shown(testOwner, post.Message)
		return strings.Contains(now.Text, "No longer open.") && len(now.Keys.Rows) == 0
	})
	if err := s.Untie(id); err == nil || err.Error() != "This assistant is not tied to a Telegram topic." {
		t.Fatalf("a second untie answered %v", err)
	}
	count := len(inTopic(f, topic))
	apps.answer(id, "after the untie")
	f.say(testOwner, "a new start", topic, true)
	eventually(t, "a new assistant in the topic", func() bool { return len(apps.started()) == 2 && len(apps.said("a2")) == 1 })
	apps.answer("a2", "the new one")
	eventually(t, "its answer in the topic", func() bool { got := inTopic(f, topic); return got[len(got)-1] == "the new one" })
	for _, text := range inTopic(f, topic)[count:] {
		if text == "after the untie" {
			t.Fatal("an untied assistant still posts in its topic")
		}
	}
}

// A message of the owner written in another chat reaches the topic named
// so, one typed on the page as written in the cockpit.
func TestComposeNamesWhereTheOwnerWrote(t *testing.T) {
	r := &session{}
	for source, head := range map[string]string{"": "Written in the cockpit", "Slack": "Written in Slack"} {
		pieces := r.Compose(chatbot.Message{Kind: chatbot.KindTyped, Text: "hi", Source: source})
		if len(pieces) != 1 || pieces[0].Head != head {
			t.Fatalf("a message from %q reads %+v", source, pieces)
		}
	}
}
