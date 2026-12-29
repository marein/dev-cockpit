package telegram

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/chatbot"
)

func (f *fakeTelegram) tried(method, part string) []try {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []try
	for _, c := range f.tries {
		if c.method == method && strings.Contains(c.body, part) {
			out = append(out, c)
		}
	}
	return out
}

// slowDown lets the next call of method with part answer 429 and kicks the bot
// right before that answer, so a scan follows the refusal at once.
func (f *fakeTelegram) slowDown(s *Service, method, part string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.slow[method], f.nudge = part, s.Kick
}

func (f *fakeTelegram) refusedOnce(t *testing.T, method, part string) {
	t.Helper()
	eventually(t, "the refusal of "+part, func() bool {
		tries := f.tried(method, part)
		return len(tries) > 0 && tries[0].refused
	})
}

// waited says the refused call came again by itself, once, after the second
// Telegram asked for.
func (f *fakeTelegram) waited(t *testing.T, method, part string) {
	t.Helper()
	eventually(t, method+" of "+part+" again", func() bool { return len(f.tried(method, part)) > 1 })
	time.Sleep(200 * time.Millisecond)
	tries := f.tried(method, part)
	if after := tries[1].at.Sub(tries[0].at); !tries[0].refused || after < time.Second || len(tries) != 2 {
		t.Fatalf("%s of %q was tried %d times, again after %s", method, part, len(tries), after)
	}
}

// end stops the bot the way the process ending does.
func end(s *Service) {
	if r := s.run.Swap(nil); r != nil {
		r.stop()
	}
}

func TestAKickRightAfterARefusalKeepsTheWaitOfItsTopicAlone(t *testing.T) {
	f, apps := newFakeTelegram(t), newFakeApps()
	s := started(t, f, apps, t.TempDir(), true)
	topicWith(t, f, apps)
	f.say(testOwner, "another", 0, false)
	eventually(t, "a second assistant", func() bool { return len(apps.started()) == 2 })

	f.slowDown(s, "sendMessage", "the refused one")
	apps.answer("a1", "the refused one")
	f.refusedOnce(t, "sendMessage", "the refused one")
	apps.answer("a1", "the one after it")
	apps.answer("a2", "the other topic")
	f.waited(t, "sendMessage", "the refused one")
	var got []string
	for _, m := range f.snapshot() {
		got = append(got, m.Text)
	}
	if want := []string{"the other topic", "the refused one", "the one after it"}; !slices.Equal(got, want) {
		t.Fatalf("the topics got %q, want %q", got, want)
	}
}

// A 429 of something in front of the Bot API holds no JSON of it.
func TestARequestToWaitInAnotherShapeIsKept(t *testing.T) {
	for _, c := range []struct {
		name, header, body string
		wait               time.Duration
	}{
		{"no JSON", "", "<html>429</html>", time.Second},
		{"nothing", "", "", time.Second},
		{"a header", "2", "<html>429</html>", 2 * time.Second},
		{"another code", "", `{"ok":false,"error_code":400,"description":"Too Many Requests"}`, time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f, apps := newFakeTelegram(t), newFakeApps()
			s := started(t, f, apps, t.TempDir(), true)
			topicWith(t, f, apps)
			f.mu.Lock()
			f.asks = func(w http.ResponseWriter) {
				w.Header().Set("Retry-After", c.header)
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(c.body))
			}
			f.mu.Unlock()
			f.slowDown(s, "sendMessage", "the refused one")
			apps.answer("a1", "the refused one")
			f.waited(t, "sendMessage", "the refused one")
			tries := f.tried("sendMessage", "the refused one")
			if after := tries[1].at.Sub(tries[0].at); after < c.wait {
				t.Fatalf("it came again after %s", after)
			}
		})
	}
}

func TestARestartKeepsTheWait(t *testing.T) {
	f, apps, dir := newFakeTelegram(t), newFakeApps(), t.TempDir()
	s := started(t, f, apps, dir, true)
	topicWith(t, f, apps)
	files := filepath.Join(apps.fileDir(t), "user-upload")
	if err := os.MkdirAll(files, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(files, "c.pdf"), []byte("c"), 0o600)
	f.mu.Lock()
	f.stall, f.nudge = "sendDocument", s.Kick
	f.mu.Unlock()
	_, _ = apps.write("a1", chatbot.Message{Kind: chatbot.KindTyped, Text: "look", Files: attached([]string{"c.pdf"}), Settled: true}, true)
	f.refusedOnce(t, "sendDocument", "c.pdf")
	end(s)
	started(t, f, apps, dir, true)
	f.waited(t, "sendDocument", "c.pdf")
	if n := len(f.tried("sendMessage", "look")); n != 1 {
		t.Fatalf("the text before the file went %d times", n)
	}
}

// What a member does while a topic waits shows at once: the pick of an option,
// how an approval closed and the mark on a new message.
func TestATopicThatWaitsStillAnswersClicksAndMarksMessages(t *testing.T) {
	f, apps := newFakeTelegram(t), newFakeApps()
	s := started(t, f, apps, t.TempDir(), true)
	topic := topicWith(t, f, apps)
	question := apps.ask("a1", chatbot.Question{Text: "Go?", Options: []string{"yes", "no"}})
	apps.mu.Lock()
	apps.waiting = []chatbot.Approval{{ID: "ap1", Assistant: "a1", What: "Delete a file"}}
	apps.mu.Unlock()
	s.Kick()
	var asked, approval sent
	eventually(t, "the question and the approval", func() bool {
		var ok, okToo bool
		asked, ok = keyed(f, topic, "ask-pick-0-1 "+question)
		approval, okToo = keyed(f, topic, "approval-approve ap1")
		return ok && okToo
	})

	f.slowDown(s, "sendMessage", "the refused one")
	apps.answer("a1", "the refused one")
	f.refusedOnce(t, "sendMessage", "the refused one")
	f.click(testOwner, testOwner, asked.Message, "ask-pick-0-1 "+question)
	eventually(t, "the pick", func() bool { return strings.Contains(labels(f.shown(testOwner, asked.Message).Keys), "✓ no") })
	f.click(testOwner, testOwner, approval.Message, "approval-approve ap1")
	s.ApprovalClosed("ap1", "approved")
	eventually(t, "the approval closed", func() bool { return strings.Contains(f.shown(testOwner, approval.Message).Text, "Approved.") })
	message := f.say(testOwner, "and this", topic, true)
	eventually(t, "the mark", func() bool { return f.mark(testOwner, message) == workingMark })
	if n := len(f.tried("sendMessage", "the refused one")); n != 1 {
		t.Fatalf("the topic did not wait, %d tries", n)
	}
	f.waited(t, "sendMessage", "the refused one")
}

// An untie while the topic waits closes what stands there at once. The last
// note waits, also through a restart.
func TestTheLastNoteOfATopicThatWaitsFollows(t *testing.T) {
	f, apps, dir := newFakeTelegram(t), newFakeApps(), t.TempDir()
	s := started(t, f, apps, dir, true)
	topic := topicWith(t, f, apps)
	question := apps.ask("a1", chatbot.Question{Text: "Go?", Options: []string{"yes", "no"}})
	var asked sent
	eventually(t, "the question", func() bool { var ok bool; asked, ok = keyed(f, topic, "ask-pick-0-1 "+question); return ok })
	f.slowDown(s, "sendMessage", "the refused one")
	apps.answer("a1", "the refused one")
	f.refusedOnce(t, "sendMessage", "the refused one")
	refusal := f.tried("sendMessage", "the refused one")[0].at
	if err := s.Untie("a1"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the question closed", func() bool { return len(f.shown(testOwner, asked.Message).Keys.Rows) == 0 })
	end(s)
	started(t, f, apps, dir, true)
	eventually(t, "the last note", func() bool { return len(f.tried("sendMessage", "no longer tied")) > 0 })
	time.Sleep(200 * time.Millisecond)
	if notes := f.tried("sendMessage", "no longer tied"); len(notes) != 1 || notes[0].at.Sub(refusal) < time.Second {
		t.Fatalf("the last note was tried %d times, first after %s", len(notes), notes[0].at.Sub(refusal))
	}
}

// untiedWhileItWaits unties the first assistant from its topic while the topic
// waits and answers the refusal the wait began with.
func untiedWhileItWaits(t *testing.T, f *fakeTelegram, apps *fakeApps, s *Service) (topic int64, refusal time.Time) {
	t.Helper()
	topic = topicWith(t, f, apps)
	f.slowDown(s, "sendMessage", "the refused one")
	apps.answer("a1", "the refused one")
	f.refusedOnce(t, "sendMessage", "the refused one")
	if err := s.Untie("a1"); err != nil {
		t.Fatal(err)
	}
	return topic, f.tried("sendMessage", "the refused one")[0].at
}

// The last note says that a new message starts a new assistant. Once one was
// sent it tells the user to do what they did.
func TestTheLastNoteIsDroppedOnceItsTopicGoesOn(t *testing.T) {
	type run struct {
		*testing.T
		f       *fakeTelegram
		apps    *fakeApps
		dir     string
		s       *Service
		topic   int64
		refusal time.Time
	}
	restart := func(r *run) {
		end(r.s)
		r.s = started(r.T, r.f, r.apps, r.dir, true)
	}
	reply := func(r *run) {
		r.f.say(testOwner, "hello again", r.topic, true)
		eventually(r.T, "the next assistant", func() bool { return r.s.Links()["a2"] != "" })
	}
	for _, c := range []struct {
		name      string
		meanwhile func(*run)
		notes     []string
	}{
		{"reply", reply, nil},
		{"reply and restart", func(r *run) { reply(r); restart(r) }, nil},
		{"restart and reply", func(r *run) { restart(r); reply(r) }, nil},
		{"reply on its way", func(r *run) {
			start := r.apps.holdStart(r.T)
			r.f.say(testOwner, "hello again", r.topic, true)
			eventually(r.T, "the start", func() bool { return r.apps.count() == 2 })
			time.Sleep(time.Until(r.refusal.Add(1500 * time.Millisecond)))
			start(nil)
			eventually(r.T, "the next assistant", func() bool { return r.s.Links()["a2"] != "" })
		}, nil},
		{"voice reply on its way", func(r *run) {
			heard := r.apps.holdHearing(r.T, "hello again")
			r.f.sayFile(testOwner, r.topic, "voice", "", "OggS clip", "", 9)
			eventually(r.T, "the voice message", func() bool { return r.apps.clipCount() == 1 })
			time.Sleep(time.Until(r.refusal.Add(1500 * time.Millisecond)))
			heard()
			eventually(r.T, "the next assistant", func() bool { return r.s.Links()["a2"] != "" })
		}, nil},
		{"reply that waits for its coder", func(r *run) {
			withCoders(r.apps, chatbot.Coder{ID: "claude", Name: "Claude"}, chatbot.Coder{ID: "codex", Name: "Codex"})
			r.f.say(testOwner, "hello again", r.topic, true)
			eventually(r.T, "the question for the coder", func() bool { return len(r.f.tried("sendMessage", "Pick the coder")) == 1 })
		}, nil},
		{"next one deleted", func(r *run) { reply(r); r.apps.remove("a2") }, nil},
		{"next one untied", func(r *run) {
			reply(r)
			if err := r.s.Untie("a2"); err != nil {
				r.Fatal(err)
			}
		}, []string{"Title a2"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := &run{T: t, f: newFakeTelegram(t), apps: newFakeApps(), dir: t.TempDir()}
			r.s = started(t, r.f, r.apps, r.dir, true)
			r.topic, r.refusal = untiedWhileItWaits(t, r.f, r.apps, r.s)
			c.meanwhile(r)
			time.Sleep(time.Until(r.refusal.Add(1700 * time.Millisecond)))
			notes := r.f.tried("sendMessage", "no longer tied")
			if len(notes) != len(c.notes) {
				t.Fatalf("the topic got %d last notes, want %d", len(notes), len(c.notes))
			}
			for i, want := range c.notes {
				if !strings.Contains(notes[i].body, want) || notes[i].at.Sub(r.refusal) < time.Second {
					t.Fatalf("the last note is %s after %s, want one of %s", notes[i].body, notes[i].at.Sub(r.refusal), want)
				}
			}
		})
	}
}

// A reply that starts nothing leaves the note right, it only waited for how the
// start ends.
func TestTheLastNoteFollowsAReplyThatStartsNothing(t *testing.T) {
	f, apps := newFakeTelegram(t), newFakeApps()
	s := started(t, f, apps, t.TempDir(), true)
	topic, refusal := untiedWhileItWaits(t, f, apps, s)
	start := apps.holdStart(t)
	f.say(testOwner, "hello again", topic, true)
	eventually(t, "the start", func() bool { return apps.count() == 2 })
	time.Sleep(time.Until(refusal.Add(1500 * time.Millisecond)))
	if n := len(f.tried("sendMessage", "no longer tied")); n != 0 {
		t.Fatal("the last note went out while the reply started an assistant")
	}
	start(errors.New("No assistant could be started."))
	eventually(t, "the last note", func() bool { return len(f.tried("sendMessage", "no longer tied")) == 1 })
}
