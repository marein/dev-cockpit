package telegram

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/chatbot"
)

func withCoders(apps *fakeApps, coders ...chatbot.Coder) {
	apps.mu.Lock()
	apps.coders = coders
	apps.mu.Unlock()
}

func coderOf(apps *fakeApps, id string) string {
	apps.mu.Lock()
	defer apps.mu.Unlock()
	return apps.coderOf[id]
}

var (
	claude  = chatbot.Coder{ID: "claude", Name: "Claude"}
	codex   = chatbot.Coder{ID: "codex", Name: "Codex"}
	copilot = chatbot.Coder{ID: "copilot", Name: "Copilot"}
)

func TestAFirstMessageWaitsInItsTopicThroughARestartAndOneTapStartsIt(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	withCoders(apps, claude, codex)
	dir := t.TempDir()
	s := started(t, f, apps, dir, true)
	asked := f.say(testOwner, "Fix the build", 0, false)
	var post sent
	eventually(t, "the question in a new topic", func() bool { var ok bool; post, ok = keyed(f, 2, "coder-start-"); return ok })
	if len(f.topics[testOwner]) != 1 || post.Text != "<b>"+chatbot.CoderQuestion+"</b>" || labels(post.Keys) != "Claude | Codex" {
		t.Fatalf("the topics are %v, the question reads %q with %q", f.topics[testOwner], post.Text, labels(post.Keys))
	}
	for _, data := range strings.Split(datas(post.Keys), "\n") {
		if len(data) > maxData || !strings.HasSuffix(data, " "+strconv.FormatInt(asked, 10)) {
			t.Fatalf("a button carries %q", data)
		}
	}
	f.say(testOwner, "and the tests", 2, true)
	eventually(t, "the later message told", func() bool {
		s := f.snapshot()
		return strings.HasPrefix(s[len(s)-1].Text, "Pick the coder above first") && s[len(s)-1].Thread == 2
	})

	if err := s.RemoveToken(); err != nil {
		t.Fatal(err)
	}
	f.again()
	s = started(t, f, apps, dir, true)
	time.Sleep(500 * time.Millisecond)
	if len(f.topics[testOwner]) != 1 || len(apps.started()) != 0 || strings.Count(texts(f.snapshot()), chatbot.CoderQuestion) != 1 {
		t.Fatalf("handled again: topics %v, %d assistants, %q", f.topics[testOwner], len(apps.started()), texts(f.snapshot()))
	}

	codexTap := "coder-start-codex " + strconv.FormatInt(asked, 10)
	anna := f.click(testAnna, testOwner, post.Message, codexTap)
	eventually(t, "Anna told", func() bool {
		text, ok := clickedAs(f, anna)
		return ok && text == "Only the owner of this bot can decide."
	})
	f.click(testOwner, testOwner, post.Message, codexTap)
	again := f.click(testOwner, testOwner, post.Message, "coder-start-claude "+strconv.FormatInt(asked, 10))
	eventually(t, "the assistant", func() bool { return len(apps.said("a1")) == 1 })
	if p := apps.prompt("a1", 0); p.Text != "Fix the build" || coderOf(apps, "a1") != "codex" {
		t.Fatalf("the first message went as %+v on %q", p, coderOf(apps, "a1"))
	}
	eventually(t, "the second tap told", func() bool { text, _ := clickedAs(f, again); return text == "This question is no longer open." })
	eventually(t, "the question closed", func() bool {
		now := f.shown(testOwner, post.Message)
		return strings.Contains(now.Text, "Runs on Codex.") && len(now.Keys.Rows) == 0
	})
	if links := s.Links(); links["a1"] != "https://t.me/test_cockpit_bot/2" || len(apps.started()) != 1 {
		t.Fatalf("the links are %v, %d assistants", links, len(apps.started()))
	}
	f.say(testOwner, "go on", 2, true)
	eventually(t, "the topic goes to its assistant", func() bool { return len(apps.said("a1")) == 2 })
}

func TestAFixedCoderOrTheOnlyOneAsksNothingAndAGoneOneAsks(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	withCoders(apps, claude, codex)
	s := started(t, f, apps, t.TempDir(), true)
	if err := s.SetCoder("codex"); err != nil {
		t.Fatal(err)
	}
	f.say(testOwner, "on the fixed one", 0, false)
	eventually(t, "the assistant", func() bool { return len(apps.started()) == 1 })
	if coderOf(apps, "a1") != "codex" {
		t.Fatalf("it runs on %q", coderOf(apps, "a1"))
	}

	withCoders(apps, claude, copilot)
	f.say(testOwner, "while it is gone", 0, false)
	eventually(t, "the question", func() bool {
		for _, m := range f.snapshot() {
			if strings.Contains(datas(m.Keys), "coder-start-") && labels(m.Keys) == "Claude | Copilot" {
				return true
			}
		}
		return false
	})
	if len(apps.started()) != 1 {
		t.Fatal("a gone coder started an assistant")
	}

	withCoders(apps, claude)
	f.say(testOwner, "on the only one", 0, false)
	eventually(t, "the second assistant", func() bool { return len(apps.started()) == 2 })
	if coderOf(apps, "a2") != "claude" || apps.prompt("a2", 0).Text != "on the only one" {
		t.Fatalf("it runs on %q", coderOf(apps, "a2"))
	}
}

func TestBringKeepsTheAssistantsCoder(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	withCoders(apps, claude, codex)
	s := started(t, f, apps, t.TempDir(), true)
	id, _ := apps.New("codex")
	if err := s.Bring(id, testPage+id); err != nil {
		t.Fatal(err)
	}
	f.say(testOwner, "hello there", 1, true)
	eventually(t, "the brought assistant", func() bool { return len(apps.said(id)) == 1 })
	if _, ok := keyed(f, 1, "coder-start-"); ok || len(apps.started()) != 1 || coderOf(apps, id) != "codex" {
		t.Fatalf("Bring asked for a coder: %d assistants", len(apps.started()))
	}
}

func texts(sends []sent) string {
	var out []string
	for _, s := range sends {
		out = append(out, s.Text)
	}
	return strings.Join(out, "\n")
}

// A topic Telegram answers "message thread not found" for takes no question:
// the message is let go and a new one asks again.
func TestAQuestionThatCannotBePostedLetsTheMessageGo(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	withCoders(apps, claude, codex)
	dir := t.TempDir()
	started(t, f, apps, dir, true)
	f.mu.Lock()
	f.lost[2] = true
	f.mu.Unlock()
	f.say(testOwner, "Fix the build", 0, false)
	eventually(t, "the message let go", func() bool {
		raw, _ := os.ReadFile(filepath.Join(dir, "telegram", "threads.json"))
		return f.count("createForumTopic") == 1 && !strings.Contains(string(raw), `"wait"`)
	})
	f.say(testOwner, "Fix it again", 0, false)
	eventually(t, "a new question", func() bool { return strings.Contains(texts(f.snapshot()), chatbot.CoderQuestion) })
	if len(apps.started()) != 0 {
		t.Fatal("a message started an assistant without a coder")
	}
}
