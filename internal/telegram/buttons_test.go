package telegram

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/chatbot"
)

// topicWith starts an assistant in a topic and answers the topic's id.
func topicWith(t *testing.T, f *fakeTelegram, apps *fakeApps) int64 {
	t.Helper()
	f.say(testOwner, "start one", 0, false)
	eventually(t, "an assistant", func() bool { return len(apps.started()) == 1 })
	return 2
}

// keyed is the last message of the bot in a topic with buttons whose data
// holds part.
func keyed(f *fakeTelegram, thread int64, part string) (sent, bool) {
	sends := f.snapshot()
	for i := len(sends) - 1; i >= 0; i-- {
		if sends[i].Thread == thread && strings.Contains(datas(sends[i].Keys), part) {
			return f.shown(sends[i].Chat, sends[i].Message), true
		}
	}
	return sent{}, false
}

// labels and datas are the buttons of a message, by their text and by what
// they carry.
func labels(k keyboard) string {
	var out []string
	for _, row := range k.Rows {
		var line []string
		for _, b := range row {
			line = append(line, b.Text)
		}
		out = append(out, strings.Join(line, " | "))
	}
	return strings.Join(out, "\n")
}

func datas(k keyboard) string {
	var out []string
	for _, row := range k.Rows {
		for _, b := range row {
			out = append(out, b.Data)
		}
	}
	return strings.Join(out, "\n")
}

// clickedAs is the answer to a click by its id.
func clickedAs(f *fakeTelegram, query string) (string, bool) {
	for _, a := range f.answered() {
		if id, text, _ := strings.Cut(a, " "); id == query {
			return text, true
		}
	}
	return "", false
}

func TestQuestionsShowAsButtonsThatOnlyTheOwnerClicks(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	started(t, f, apps, t.TempDir(), true)
	topic := topicWith(t, f, apps)
	asked := apps.ask("a1",
		chatbot.Question{Text: "Which database?", Options: []string{"PostgreSQL", "SQLite"}},
		chatbot.Question{Text: "Which checks?", Options: []string{"Unit tests", "Lint", "e2e"}, Multi: true})
	var post sent
	eventually(t, "the questions", func() bool { var ok bool; post, ok = keyed(f, topic, "ask-send"); return ok })
	for _, want := range []string{"<b>1. Which database?</b>", "<b>2. Which checks?</b>", "<i>Pick one or more.</i>", "0 of 2 answered."} {
		if !strings.Contains(post.Text, want) {
			t.Fatalf("the questions lack %q: %s", want, post.Text)
		}
	}
	if got := labels(post.Keys); got != "1 · PostgreSQL\n1 · SQLite\n2 · Unit tests\n2 · Lint\n2 · e2e\nSend answers" {
		t.Fatalf("the buttons read %q", got)
	}
	for _, data := range strings.Split(datas(post.Keys), "\n") {
		if len(data) > maxData || !strings.HasSuffix(data, " "+asked) {
			t.Fatalf("a button carries %q", data)
		}
	}

	anna := f.click(testAnna, testOwner, post.Message, "ask-pick-0-1 "+asked)
	eventually(t, "Anna told", func() bool {
		text, ok := clickedAs(f, anna)
		return ok && text == "Only the owner of this bot can decide."
	})
	time.Sleep(200 * time.Millisecond)
	if labels(f.shown(testOwner, post.Message).Keys) != labels(post.Keys) {
		t.Fatal("Anna's click picked")
	}

	mine := f.click(testOwner, testOwner, post.Message, "ask-pick-0-1 "+asked)
	eventually(t, "SQLite picked", func() bool { return strings.Contains(labels(f.shown(testOwner, post.Message).Keys), "✓ 1 · SQLite") })
	if text, ok := clickedAs(f, mine); !ok || text != "" {
		t.Fatalf("the owner's click was answered %q, %t", text, ok)
	}
	for _, option := range []string{"1-0", "1-2", "1-0"} {
		f.click(testOwner, testOwner, post.Message, "ask-pick-"+option+" "+asked)
	}
	eventually(t, "the picks toggled", func() bool {
		got := labels(f.shown(testOwner, post.Message).Keys)
		return strings.Contains(got, "✓ 2 · e2e") && strings.Contains(got, "\n2 · Unit tests") && strings.Contains(f.shown(testOwner, post.Message).Text, "2 of 2 answered.")
	})

	for data, want := range map[string]string{
		"ask-pick-9-9 " + asked:                   "That option does not exist.",
		"rm -rf /":                                "",
		"ask-send " + strings.Repeat("a", 60):     "",
		"ask-words " + asked:                      "",
		"approval-approve " + asked + " and more": "",
	} {
		q := f.click(testOwner, testOwner, post.Message, data)
		eventually(t, "the answer to "+data, func() bool { text, ok := clickedAs(f, q); return ok && text == want })
	}

	f.click(testOwner, testOwner, post.Message, "ask-send "+asked)
	eventually(t, "answered", func() bool {
		now := f.shown(testOwner, post.Message)
		return strings.Contains(now.Text, "<i>Answered.</i>") && len(now.Keys.Rows) == 0
	})
	now := f.shown(testOwner, post.Message).Text
	for _, want := range []string{"Answer: SQLite", "☐ Unit tests", "☐ Lint", "☑ e2e"} {
		if !strings.Contains(now, want) {
			t.Fatalf("the answered questions lack %q: %s", want, now)
		}
	}
	if p := apps.prompt("a1", 1); p.Text != "the answers" || p.From.Name != "Markus" || p.From.Place != place {
		t.Fatalf("the answers went as %+v", p)
	}
	again := f.click(testOwner, testOwner, post.Message, "ask-send "+asked)
	eventually(t, "a second Send refused", func() bool { text, _ := clickedAs(f, again); return text == "These questions are already answered." })
	stale := f.click(testOwner, testOwner, post.Message+50, "ask-pick-0-0 "+asked)
	eventually(t, "a click on another message refused", func() bool { text, _ := clickedAs(f, stale); return text == "These questions are no longer open." })
}

func TestAQuestionWithALongOptionListsItAndOneAnsweredOnThePageLosesItsButtons(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	started(t, f, apps, t.TempDir(), true)
	topic := topicWith(t, f, apps)
	long := "Rewrite the whole module " + strings.Repeat("and every test of it ", 3)
	asked := apps.ask("a1", chatbot.Question{Text: "Ship it?", Options: []string{"Yes", "No", long}})
	var post sent
	eventually(t, "the question", func() bool { var ok bool; post, ok = keyed(f, topic, "ask-send"); return ok })
	if !strings.Contains(post.Text, "3. "+long) || strings.Contains(post.Text, "<b>1.") {
		t.Fatalf("the question reads %s", post.Text)
	}
	if got := labels(post.Keys); got != "Yes\nNo\n"+chatbot.Cut(long, labelRunes)+"\nSend answers" {
		t.Fatalf("the buttons read %q", got)
	}
	if err := apps.Keep("a1", asked, []chatbot.Pick{{Options: []int{0}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := apps.Answer("a1", asked, []chatbot.Pick{{Options: []int{0}}}, chatbot.From{}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "answered on the page", func() bool {
		now := f.shown(testOwner, post.Message)
		return strings.Contains(now.Text, "Answer: Yes") && strings.Contains(now.Text, "Answered.") && len(now.Keys.Rows) == 0
	})
}

func TestAnApprovalTakesApproveFromTheOwnerAndShowsHowItClosed(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	s := started(t, f, apps, t.TempDir(), true)
	topic := topicWith(t, f, apps)
	wait := func(a chatbot.Approval) {
		apps.mu.Lock()
		apps.waiting = append(apps.waiting, a)
		apps.mu.Unlock()
		s.Kick()
	}
	wait(chatbot.Approval{ID: "ap1", Assistant: "a1", What: "Delete Title a2", Rows: []chatbot.Row{{Label: "Assistant", Value: "Title a2 <x>"}, {Label: "command", Value: "rm -rf ~/x", Code: true}}})
	var post sent
	eventually(t, "the approval", func() bool { var ok bool; post, ok = keyed(f, topic, "approval-approve ap1"); return ok })
	if labels(post.Keys) != "Approve | Decline" || !strings.Contains(post.Text, "<b>Assistant:</b> Title a2 &lt;x&gt;") || !strings.Contains(post.Text, "<pre>rm -rf ~/x</pre>") {
		t.Fatalf("the approval reads %s with %s", post.Text, labels(post.Keys))
	}
	anna := f.click(testAnna, testOwner, post.Message, "approval-approve ap1")
	eventually(t, "Anna told", func() bool { text, _ := clickedAs(f, anna); return text == "Only the owner of this bot can decide." })
	time.Sleep(200 * time.Millisecond)
	apps.mu.Lock()
	decided := len(apps.decided)
	apps.mu.Unlock()
	if decided != 0 {
		t.Fatal("Anna's click decided")
	}
	f.click(testOwner, testOwner, post.Message, "approval-approve ap1")
	eventually(t, "approved", func() bool {
		apps.mu.Lock()
		defer apps.mu.Unlock()
		return slices.Equal(apps.decided, []string{"ap1 true"})
	})
	s.ApprovalClosed("ap1", "approved")
	eventually(t, "shown approved", func() bool {
		now := f.shown(testOwner, post.Message)
		return now.Text == "<b>Delete Title a2</b>\n<i>Approved.</i>" && len(now.Keys.Rows) == 0
	})
	late := f.click(testOwner, testOwner, post.Message, "approval-decline ap1")
	eventually(t, "a late click refused", func() bool { text, _ := clickedAs(f, late); return text == "This approval is no longer open." })

	wait(chatbot.Approval{ID: "ap2", Assistant: "a1", What: "Run a long one", Rows: []chatbot.Row{{Label: "command", Value: strings.Repeat("echo fine && ", 400) + "rm -rf ~", Code: true}}})
	wait(chatbot.Approval{ID: "ap3", Assistant: "a1", What: "Write a cut one", Rows: []chatbot.Row{{Label: "content", Value: "start of it", Code: true, Cut: true}}})
	wait(chatbot.Approval{ID: strings.Repeat("x", 48), Assistant: "a1", What: "An id too long for a button"})
	for _, id := range []string{"ap2", "ap3"} {
		var p sent
		eventually(t, "the approval "+id, func() bool { var ok bool; p, ok = keyed(f, topic, "approval-decline "+id); return ok })
		if labels(p.Keys) != "Decline" || !strings.Contains(p.Text, "Too long to show in full. Approve it in the cockpit.") {
			t.Fatalf("%s offers %q: %s", id, labels(p.Keys), p.Text[max(0, len(p.Text)-200):])
		}
	}
	eventually(t, "the approval without buttons", func() bool {
		for _, m := range f.snapshot() {
			if strings.HasPrefix(m.Text, "<b>An id too long for a button</b>") {
				return len(m.Keys.Rows) == 0 && strings.HasSuffix(m.Text, "<i>Approve or decline it in the cockpit.</i>")
			}
		}
		return false
	})
	if err := apps.Decide("a1", "ap3", false); err != nil {
		t.Fatal(err)
	}
	s.ApprovalClosed("ap3", "declined")
	p3, _ := keyed(f, topic, "approval-decline ap3")
	eventually(t, "declined on the page shows", func() bool {
		now := f.shown(testOwner, p3.Message)
		return strings.HasSuffix(now.Text, "<i>Declined.</i>") && len(now.Keys.Rows) == 0
	})
}

// A note to whoever clicked goes into the answer to their click while it
// waits, else into a message of the topic they clicked in, so Bot.Write
// has a place to answer without a click.
func TestANoteWithoutAClickGoesIntoTheTopic(t *testing.T) {
	f := newFakeTelegram(t)
	s := started(t, f, newFakeApps(), t.TempDir(), true)
	s.run.Load().Note(chatbot.Click{User: "1001", Channel: "1001", Thread: "7"}, "These questions are no longer open.")
	eventually(t, "the note", func() bool {
		got := f.snapshot()
		return len(got) == 1 && got[0].Thread == 7 && got[0].Text == "These questions are no longer open."
	})
	if f.count("answerCallbackQuery") != 0 {
		t.Fatal("a note without a click answered a click")
	}
}
