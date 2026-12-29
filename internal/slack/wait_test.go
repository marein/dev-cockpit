package slack

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/statefile"
	"golang.org/x/net/websocket"
)

func (f *fakeSlack) tried(method, part string) []try {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []try
	for _, c := range f.tries {
		if c.method == method && strings.Contains(c.body, url.QueryEscape(part)) {
			out = append(out, c)
		}
	}
	return out
}

// slowDown lets the next call of method with part answer 429 and kicks the bot
// right before that answer, so a scan follows the refusal at once.
func (f *fakeSlack) slowDown(s *Service, method, part string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stall, f.nudge = map[string]string{method: part}, s.Kick
}

// waited says the refused call came again by itself, once, after the second
// Slack asked for.
func (f *fakeSlack) waited(t *testing.T, method, part string) {
	t.Helper()
	eventually(t, method+" of "+part+" again", func() bool { return len(f.tried(method, part)) > 1 })
	time.Sleep(200 * time.Millisecond)
	tries := f.tried(method, part)
	if after := tries[1].at.Sub(tries[0].at); !tries[0].refused || after < time.Second || len(tries) != 2 {
		t.Fatalf("%s of %q was tried %d times, again after %s", method, part, len(tries), after)
	}
}

func TestAKickRightAfterARefusalKeepsTheWait(t *testing.T) {
	const root = "1700000000.000100"
	for _, c := range []struct {
		name, method, part string
		raise              func(*testing.T, *fakeSlack, *Service, *websocket.Conn, *fakeApps)
	}{
		{"answer", "chat.postMessage", "the refused one", func(_ *testing.T, _ *fakeSlack, _ *Service, _ *websocket.Conn, apps *fakeApps) {
			apps.answer("a1", "the refused one")
		}},
		{"approval", "chat.postMessage", approvalApprove, func(_ *testing.T, _ *fakeSlack, s *Service, _ *websocket.Conn, apps *fakeApps) {
			apps.ask(s, "shop")
		}},
		{"request", "chat.postMessage", requestApprove, func(t *testing.T, _ *fakeSlack, _ *Service, ws *websocket.Conn, _ *fakeApps) {
			mention(t, ws, "U0ANNA", "<@U0BOT> run the tests", "1700000000.000300", "")
		}},
		{"coder", "chat.postMessage", "coder-start-codex", func(t *testing.T, _ *fakeSlack, _ *Service, ws *websocket.Conn, apps *fakeApps) {
			apps.mu.Lock()
			apps.coders = []chatbot.Coder{{ID: "claude", Name: "Claude"}, {ID: "codex", Name: "Codex"}}
			apps.mu.Unlock()
			dm(t, ws, testOwner, "another", "1700000000.000300", "", nil)
		}},
		{"mark", "reactions.remove", root, func(_ *testing.T, _ *fakeSlack, _ *Service, _ *websocket.Conn, apps *fakeApps) {
			apps.answer("a1", "done")
		}},
		{"pick", "chat.update", "✓ no", func(t *testing.T, f *fakeSlack, _ *Service, ws *websocket.Conn, apps *fakeApps) {
			askYesNo(apps)
			p := f.shown(t, "ask-pick-0-1")
			click(t, ws, testOwner, p.Channel, p.TS, p.Thread, "ask-pick-0-1", valueOf(p, "ask-pick-0-1"))
		}},
		{"deleted", "chat.update", "Withdrawn.", func(t *testing.T, f *fakeSlack, s *Service, _ *websocket.Conn, apps *fakeApps) {
			apps.ask(s, "shop")
			f.shown(t, approvalApprove)
			apps.mu.Lock()
			apps.waiting = nil
			apps.mu.Unlock()
			apps.remove("a1")
		}},
		{"note", "chat.postMessage", "no longer tied", func(t *testing.T, _ *fakeSlack, s *Service, _ *websocket.Conn, _ *fakeApps) {
			if err := s.Untie("a1"); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, apps := newFakeSlack(t), newFakeApps()
			s := started(t, t.TempDir(), f, apps, true)
			ws := f.waitConnected(t)
			tied(t, s, ws, apps)
			eventually(t, "the working mark", func() bool { _, marks := f.snapshot(); return marks[root] })
			f.slowDown(s, c.method, c.part)
			c.raise(t, f, s, ws, apps)
			f.waited(t, c.method, c.part)
		})
	}
}

// Some methods name the limit by a code under HTTP 200 instead of a 429.
func TestARequestToWaitByItsCodeAloneIsKept(t *testing.T) {
	for _, c := range []struct {
		code, header string
		wait         time.Duration
	}{{"ratelimited", "", time.Second}, {"rate_limited", "", time.Second}, {"ratelimited", "2", 2 * time.Second}} {
		t.Run(c.code+c.header, func(t *testing.T) {
			t.Parallel()
			f, apps := newFakeSlack(t), newFakeApps()
			s := started(t, t.TempDir(), f, apps, true)
			tied(t, s, f.waitConnected(t), apps)
			f.mu.Lock()
			f.asks = func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Retry-After", c.header)
				_, _ = w.Write([]byte(`{"ok":false,"error":"` + c.code + `"}`))
			}
			f.mu.Unlock()
			f.slowDown(s, "chat.postMessage", "the refused one")
			apps.answer("a1", "the refused one")
			f.waited(t, "chat.postMessage", "the refused one")
			tries := f.tried("chat.postMessage", "the refused one")
			if after := tries[1].at.Sub(tries[0].at); after < c.wait {
				t.Fatalf("it came again after %s", after)
			}
		})
	}
}

// A refused change of a post holds back the whole thread, and nothing of any
// other one.
func TestARefusedChangeHoldsBackItsThreadAlone(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	tied(t, s, ws, apps)
	dm(t, ws, testOwner, "another", "1700000000.000300", "", nil)
	eventually(t, "a second thread", func() bool { return len(s.Links()) == 2 })
	other := ""
	for id := range s.Links() {
		if id != "a1" {
			other = id
		}
	}
	askYesNo(apps)
	p := f.shown(t, "ask-pick-0-1")
	f.slowDown(s, "chat.update", "✓ no")
	click(t, ws, testOwner, p.Channel, p.TS, p.Thread, "ask-pick-0-1", valueOf(p, "ask-pick-0-1"))
	eventually(t, "the refusal", func() bool { return len(f.tried("chat.update", "✓ no")) > 0 })
	apps.answer("a1", "the same thread")
	apps.answer(other, "the other thread")
	f.waited(t, "chat.update", "✓ no")
	posts, _ := f.snapshot()
	got := slices.DeleteFunc(texts(posts), func(text string) bool { return !strings.Contains(text, "thread") })
	if want := []string{"the other thread", "the same thread"}; !slices.Equal(got, want) {
		t.Fatalf("the threads got %q, want %q", got, want)
	}
	refusal := f.tried("chat.update", "✓ no")[0].at
	if after := f.tried("chat.postMessage", "the same thread")[0].at.Sub(refusal); after < time.Second {
		t.Fatalf("the thread got its answer after %s", after)
	}
}

func question(apps *fakeApps, text string) {
	_, _ = apps.write("a1", chatbot.Message{Kind: chatbot.KindAnswer, Text: "```ask\n" + text + "\n- yes\n- no\n```", Ask: &chatbot.Ask{Questions: []chatbot.Question{{Text: text, Options: []string{"yes", "no"}}}, Picks: []chatbot.Pick{{}}}, Settled: true}, false)
}

// Closing a thread goes on where it was refused. From the start again it would
// never end in a thread with more posts than Slack takes at once.
func TestAThreadLetGoClosesOnWhereItStopped(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	tied(t, s, f.waitConnected(t), apps)
	for _, text := range []string{"First?", "Second?", "Third?"} {
		question(apps, text)
		f.shown(t, text)
	}
	f.slowDown(s, "chat.update", "Not answered. Second?")
	apps.remove("a1")
	f.waited(t, "chat.update", "Not answered. Second?")
	eventually(t, "the third closed", func() bool { return len(f.tried("chat.update", "Not answered. Third?")) == 1 })
	if n := len(f.tried("chat.update", "Not answered. First?")); n != 1 {
		t.Fatalf("the first question was closed %d times", n)
	}
	eventually(t, "nothing left to close", func() bool {
		var left struct{ Threads []chatbot.Tie }
		statefile.Load(s.path("untied.json"), &left)
		return len(left.Threads) == 0
	})
}

func TestANoteThatWaitsIsLetGoOnceItsThreadIsTiedAgain(t *testing.T) {
	const root = "1700000000.000100"
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	f.waitConnected(t)
	connected(t, s)
	f.mu.Lock()
	f.replies = []map[string]any{{"ts": root, "thread_ts": root, "user": "U0ANNA", "text": "the plan"}}
	f.mu.Unlock()
	first, _ := apps.New("claude")
	second, _ := apps.New("claude")
	link := "https://acme.slack.com/archives/C0GENERAL/p1700000000000100"
	if _, err := s.TieLink(first, link, ""); err != nil {
		t.Fatal(err)
	}
	f.slowDown(s, "chat.postMessage", "the refused one")
	apps.answer(first, "the refused one")
	eventually(t, "the refusal", func() bool { return len(f.tried("chat.postMessage", "the refused one")) > 0 })
	if err := s.Untie(first); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TieLink(second, link, ""); err != nil {
		t.Fatal(err)
	}
	apps.answer(second, "from the second")
	eventually(t, "the answer of the second", func() bool { return len(f.tried("chat.postMessage", "from the second")) == 1 })
	time.Sleep(200 * time.Millisecond)
	refusal := f.tried("chat.postMessage", "the refused one")[0].at
	if after := f.tried("chat.postMessage", "from the second")[0].at.Sub(refusal); after < time.Second {
		t.Fatalf("the thread got the answer of its next assistant after %s", after)
	}
	if n := len(f.tried("chat.postMessage", "no longer tied")); n != 0 {
		t.Fatal("the thread reads that it is not tied")
	}
}

// What closed while the bot was down shows so once the changes may go on.
func TestAnApprovalThatClosedMeanwhileShowsSoAfterTheWait(t *testing.T) {
	f, apps, dir := newFakeSlack(t), newFakeApps(), t.TempDir()
	s := started(t, dir, f, apps, true)
	ws := f.waitConnected(t)
	tied(t, s, ws, apps)
	apps.ask(s, "shop")
	approval := f.shown(t, approvalApprove)
	askYesNo(apps)
	p := f.shown(t, "ask-pick-0-1")
	f.slowDown(s, "chat.update", "✓ no")
	click(t, ws, testOwner, p.Channel, p.TS, p.Thread, "ask-pick-0-1", valueOf(p, "ask-pick-0-1"))
	eventually(t, "the refusal", func() bool { return len(f.tried("chat.update", "✓ no")) > 0 })
	halt(s)
	apps.mu.Lock()
	apps.waiting = nil
	apps.mu.Unlock()
	started(t, dir, f, apps, true)
	eventually(t, "the approval closed", func() bool { return strings.Contains(f.update(approval.TS).Blocks, "No longer open.") })
	f.waited(t, "chat.update", "✓ no")
	closed := f.tried("chat.update", approval.TS)
	if after := closed[0].at.Sub(f.tried("chat.update", "✓ no")[0].at); len(closed) != 1 || after < time.Second {
		t.Fatalf("the approval was closed %d times, first after %s", len(closed), after)
	}
}

func TestAnUploadSlackSlowsDownFollows(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	dir := filepath.Join(apps.fileDir(t), "user-upload")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "c.pdf"), []byte("c"), 0o600)
	s := started(t, t.TempDir(), f, apps, true)
	tied(t, s, f.waitConnected(t), apps)
	f.mu.Lock()
	f.slowUploads = 1
	f.mu.Unlock()
	_, _ = apps.write("a1", chatbot.Message{Kind: chatbot.KindTyped, Text: "look", Files: attached([]string{"c.pdf"}), Settled: true}, true)
	eventually(t, "the file", func() bool { return slices.Equal(f.sharedNames(), []string{"c.pdf"}) })
	slots := f.tried("files.getUploadURLExternal", "c.pdf")
	if len(slots) != 2 || slots[1].at.Sub(slots[0].at) < time.Second {
		t.Fatalf("the upload was tried %d times without the wait", len(slots))
	}
	if n := len(f.tried("chat.postMessage", "Files not sent")); n != 0 {
		t.Fatal("the file is named as not sent")
	}
}

const firstRoot = "1700000000.000100"

// untiedWhileItWaits unties the first assistant from its thread while the
// thread waits and answers the refusal the wait began with.
func untiedWhileItWaits(t *testing.T, f *fakeSlack, apps *fakeApps, s *Service, ws *websocket.Conn) (refusal time.Time) {
	t.Helper()
	tied(t, s, ws, apps)
	f.slowDown(s, "chat.postMessage", "the refused one")
	apps.answer("a1", "the refused one")
	eventually(t, "the refusal", func() bool { return len(f.tried("chat.postMessage", "the refused one")) > 0 })
	if err := s.Untie("a1"); err != nil {
		t.Fatal(err)
	}
	return f.tried("chat.postMessage", "the refused one")[0].at
}

// The last note says that a new message starts a new assistant. Once one was
// sent it tells the user to do what they did.
func TestTheLastNoteIsDroppedOnceItsThreadGoesOn(t *testing.T) {
	type run struct {
		*testing.T
		f       *fakeSlack
		apps    *fakeApps
		dir     string
		s       *Service
		ws      *websocket.Conn
		refusal time.Time
	}
	restart := func(r *run) {
		halt(r.s)
		r.s = started(r.T, r.dir, r.f, r.apps, true)
		r.ws = r.f.waitConnected(r.T)
	}
	next := func(r *run) (id string) {
		eventually(r.T, "the next assistant", func() bool {
			for id = range r.s.Links() {
				return true
			}
			return false
		})
		return id
	}
	send := func(r *run) { dm(r.T, r.ws, testOwner, "hello again", "1700000000.000200", firstRoot, nil) }
	reply := func(r *run) string { send(r); return next(r) }
	for _, c := range []struct {
		name string
		// meanwhile answers whose last note is right after it, if any is.
		meanwhile func(*run) string
	}{
		{"reply", func(r *run) string { reply(r); return "" }},
		{"reply and restart", func(r *run) string { reply(r); restart(r); return "" }},
		{"restart and reply", func(r *run) string { restart(r); reply(r); return "" }},
		{"reply on its way", func(r *run) string {
			start := r.apps.holdStart(r.T)
			send(r)
			eventually(r.T, "the start", func() bool { return r.apps.count() == 2 })
			time.Sleep(time.Until(r.refusal.Add(1500 * time.Millisecond)))
			start(nil)
			next(r)
			return ""
		}},
		{"reply that waits for its coder", func(r *run) string {
			twoCoders(r.apps)
			send(r)
			eventually(r.T, "the question for the coder", func() bool { return len(r.f.tried("chat.postMessage", "coder-start-codex")) == 1 })
			return ""
		}},
		{"next one deleted", func(r *run) string { r.apps.remove(reply(r)); return "" }},
		{"next one untied", func(r *run) string {
			id := reply(r)
			if err := r.s.Untie(id); err != nil {
				r.Fatal(err)
			}
			return "Title " + id
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := &run{T: t, f: newFakeSlack(t), apps: newFakeApps(), dir: t.TempDir()}
			r.s = started(t, r.dir, r.f, r.apps, true)
			r.ws = r.f.waitConnected(t)
			r.refusal = untiedWhileItWaits(t, r.f, r.apps, r.s, r.ws)
			right := c.meanwhile(r)
			time.Sleep(time.Until(r.refusal.Add(1700 * time.Millisecond)))
			notes := r.f.tried("chat.postMessage", "no longer tied")
			if right == "" && len(notes) == 0 {
				return
			}
			if right == "" || len(notes) != 1 || len(r.f.tried("chat.postMessage", right)) != 1 || notes[0].at.Sub(r.refusal) < time.Second {
				t.Fatalf("the thread got %d last notes, want the one of %q", len(notes), right)
			}
		})
	}
}

// A reply that starts nothing leaves the note right, it only waited for how the
// start ends.
func TestTheLastNoteFollowsAReplyThatStartsNothing(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	refusal := untiedWhileItWaits(t, f, apps, s, ws)
	start := apps.holdStart(t)
	dm(t, ws, testOwner, "hello again", "1700000000.000200", firstRoot, nil)
	eventually(t, "the start", func() bool { return apps.count() == 2 })
	time.Sleep(time.Until(refusal.Add(1500 * time.Millisecond)))
	if n := len(f.tried("chat.postMessage", "no longer tied")); n != 0 {
		t.Fatal("the last note went out while the reply started an assistant")
	}
	start(errors.New("No assistant could be started."))
	eventually(t, "the last note", func() bool { return len(f.tried("chat.postMessage", "no longer tied")) == 1 })
}
