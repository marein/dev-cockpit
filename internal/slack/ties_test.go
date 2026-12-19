package slack

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/statefile"
)

func connected(t *testing.T, s *Service) {
	t.Helper()
	eventually(t, "connected", func() bool { return s.Status().State == StateConnected })
}

func sendsOf(apps *fakeApps) []string {
	apps.mu.Lock()
	defer apps.mu.Unlock()
	return slices.Clone(apps.sends)
}

func TestTyingNeedsTheConnectionAndAnOwner(t *testing.T) {
	var none *Service
	if set, why := none.Tying(); set || why != "" {
		t.Fatalf("a cockpit without the bot offers %t %q", set, why)
	}
	if set, why := New(t.TempDir(), "http://127.0.0.1:1/api", newFakeApps()).Tying(); set || why != "" {
		t.Fatalf("a bot without tokens offers %t %q", set, why)
	}
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, false)
	connected(t, s)
	if set, why := s.Tying(); !set || why != "Slack has no owner" {
		t.Fatalf("an unbound bot offers %t %q", set, why)
	}
	id, _ := apps.New("claude")
	if _, err := s.TieDirect(id, "https://cockpit.test/assistants/"+id); err == nil || err.Error() != "Slack has no owner." {
		t.Fatalf("an unbound bot tied: %v", err)
	}
}

func TestTieDirectOpensAThreadInTheOwnersDirectMessageAndReplaysNothing(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	connected(t, s)
	if set, why := s.Tying(); !set || why != "" {
		t.Fatalf("a connected bot with an owner offers %t %q", set, why)
	}
	id, _ := apps.New("claude")
	apps.answer(id, "written before the tie")

	link, err := s.TieDirect(id, "https://cockpit.test/assistants/"+id)
	if err != nil {
		t.Fatal(err)
	}
	posts, _ := f.snapshot()
	if len(posts) != 1 || posts[0].Channel != "D0"+testOwner || posts[0].Thread != "" ||
		posts[0].Text != "This thread is tied to the assistant <https://cockpit.test/assistants/a1|Title a1>. A reply here goes to it, and it posts here." {
		t.Fatalf("the first message is %+v", posts)
	}
	root := posts[0].TS
	if want := "https://acme.slack.com/archives/D0" + testOwner + "/p" + strings.Replace(root, ".", "", 1); link != want || s.Links()[id] != want {
		t.Fatalf("the link is %q, the row's %q", link, s.Links()[id])
	}
	if _, err := s.TieDirect(id, "https://cockpit.test/assistants/"+id); err == nil || err.Error() != "This assistant is already tied to a Slack thread." {
		t.Fatalf("a second tie answered %v", err)
	}

	apps.answer(id, "written after the tie")
	eventually(t, "the answer in the new thread", func() bool { posts, _ := f.snapshot(); return len(posts) == 2 })
	posts, _ = f.snapshot()
	if posts[1].Thread != root || posts[1].Text != "written after the tie" {
		t.Fatalf("the answer landed as %+v", posts[1])
	}
	for _, p := range posts {
		if strings.Contains(p.Text, "before the tie") {
			t.Fatalf("a message from before the tie was replayed: %+v", p)
		}
	}

	dm(t, ws, testOwner, "and now this", "1900000000.000100", root, nil)
	eventually(t, "the reply reaches the tied assistant", func() bool { return slices.Contains(sendsOf(apps), id+":and now this") })
	if len(apps.starts) != 0 {
		t.Fatalf("the reply started %q", apps.starts)
	}
}

func TestTieLinkReadsTheThreadBeforeAndMovesOnlyAfterTheQuestion(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	connected(t, s)
	root := "1700000000.000100"
	f.mu.Lock()
	f.replies = []map[string]any{
		{"ts": root, "thread_ts": root, "user": "U0ANNA", "text": "the plan"},
		{"ts": "1700000000.000200", "thread_ts": root, "user": "U0BOT", "bot_id": "B0BOT", "text": "an answer of the bot before the tie"},
	}
	f.mu.Unlock()
	first, _ := apps.New("claude")
	second, _ := apps.New("claude")
	apps.answer(first, "an answer in the cockpit before the tie")
	reply := "https://acme.slack.com/archives/C0GENERAL/p1700000000000200?thread_ts=1700000000.000100&cid=C0GENERAL"

	for link, want := range map[string]error{
		"https://other.slack.com/archives/C0GENERAL/p1700000000000100": errOtherTeam,
		"https://acme.slack.com/archives/C0GENERAL":                    errNoLink,
		"not a link": errNoLink,
		"https://acme.slack.com/archives/C0RANDOM/p1700000000000100":  errNotMember,
		"https://acme.slack.com/archives/C0GENERAL/p1700000000000900": errNoMessage,
	} {
		if _, err := s.TieLink(first, link, ""); !errors.Is(err, want) {
			t.Fatalf("%s answered %v, not %v", link, err, want)
		}
	}
	if posts, _ := f.snapshot(); len(posts) != 0 {
		t.Fatalf("a refused link posted %+v", posts)
	}

	link, err := s.TieLink(first, reply, "")
	if err != nil {
		t.Fatal(err)
	}
	if link != "https://acme.slack.com/archives/C0GENERAL/p1700000000000100" || s.Links()[first] != link {
		t.Fatalf("the link is %q", link)
	}
	posts, _ := f.snapshot()
	if len(posts) != 1 || posts[0].Channel != "C0GENERAL" || posts[0].Thread != root || posts[0].Text != "This thread is now tied to the assistant *Title a1*." {
		t.Fatalf("the tie posted %+v", posts)
	}

	mention(t, ws, testOwner, "<@U0BOT> do it like above", "1800000001.000100", root)
	eventually(t, "the mention reaches the tied assistant", func() bool { return slices.Contains(sendsOf(apps), first+":do it like above") })
	apps.mu.Lock()
	prompt := apps.prompts[len(apps.prompts)-1]
	apps.mu.Unlock()
	if len(prompt.Others) != 2 || prompt.Others[0].Text != "the plan" || prompt.Others[1].Text != "an answer of the bot before the tie" || !prompt.Others[1].Bot {
		t.Fatalf("the thread before the tie reads %+v", prompt.Others)
	}

	var taken *chatbot.ErrTaken
	if _, err := s.TieLink(second, reply, ""); !errors.As(err, &taken) || taken.Leaves != first || taken.Name != "Title a1" {
		t.Fatalf("a thread with an assistant answered %v", err)
	}
	if _, err := s.TieLink(second, reply, first); err != nil {
		t.Fatal(err)
	}
	if links := s.Links(); links[second] != link || links[first] != "" {
		t.Fatalf("after the move the links are %v", links)
	}
	eventually(t, "the move named in the thread", func() bool {
		posts, _ := f.snapshot()
		return slices.ContainsFunc(posts, func(p posted) bool {
			return p.Text == "This thread is now tied to the assistant *Title a2*, no longer to *Title a1*."
		})
	})
	eventually(t, "the thread it left let go", func() bool { return len(tiesIn(s, "untied.json")) == 0 })
	apps.answer(first, "the first goes on alone")
	apps.answer(second, "the second answers here")
	eventually(t, "the answer of the one it moved to", func() bool {
		posts, _ := f.snapshot()
		return slices.ContainsFunc(posts, func(p posted) bool { return p.Text == "the second answers here" && p.Thread == root })
	})
	if posts, _ := f.snapshot(); slices.ContainsFunc(posts, func(p posted) bool { return strings.Contains(p.Text, "alone") }) {
		t.Fatal("the assistant the thread left still posts there")
	}
}

func TestTieLinkOfADirectMessageReadsItsThreadWithTheFirstReplyOnly(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	connected(t, s)
	root := "1700000000.000100"
	f.mu.Lock()
	f.replies = []map[string]any{
		{"ts": root, "thread_ts": root, "user": testOwner, "text": "the first plan"},
		{"ts": "1700000000.000200", "thread_ts": root, "user": "U0BOT", "bot_id": "B0BOT", "text": "an answer before the tie"},
	}
	f.mu.Unlock()
	id, _ := apps.New("claude")
	apps.answer(id, "an answer in the cockpit")
	if _, err := s.TieLink(id, "https://acme.slack.com/archives/D0"+testOwner+"/p1700000000000100", ""); err != nil {
		t.Fatal(err)
	}
	list := tiesIn(s, "threads.json")
	if len(list) != 1 || list[0].Channel != "D0"+testOwner || list[0].Thread != root || list[0].With != testOwner || list[0].Seen != "" || list[0].Tied == "" {
		t.Fatalf("the tie is %+v", list)
	}
	last := func() chatbot.Prompt {
		apps.mu.Lock()
		defer apps.mu.Unlock()
		return apps.prompts[len(apps.prompts)-1]
	}

	dm(t, ws, testOwner, "go on from here", "1800000001.000100", root, nil)
	eventually(t, "the first reply reaches the tied assistant", func() bool { return slices.Contains(sendsOf(apps), id+":go on from here") })
	first := last()
	if len(first.Others) != 2 || first.Others[0].Text != "the first plan" || !first.Others[0].Member || first.Others[1].Text != "an answer before the tie" || !first.Others[1].Bot || first.From.Place != "a direct message" {
		t.Fatalf("the first reply reads %+v from %+v", first.Others, first.From)
	}
	dm(t, ws, testOwner, "and once more", "1800000001.000200", root, nil)
	eventually(t, "the second reply reaches it", func() bool { return slices.Contains(sendsOf(apps), id+":and once more") })
	if second := last(); len(second.Others) != 0 {
		t.Fatalf("the second reply read the thread again: %+v", second.Others)
	}
}

func TestUntieLetsTheThreadGoWithALastNote(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	connected(t, s)
	dm(t, ws, testOwner, "start", "1700000000.000100", "", nil)
	eventually(t, "an assistant started", func() bool { return s.Links()["a1"] != "" })
	apps.mu.Lock()
	apps.waiting = []chatbot.Approval{{ID: "ap1", Assistant: "a1", What: "Delete a file"}}
	apps.mu.Unlock()
	apps.answer("a1", "done")
	eventually(t, "the approval in the thread", func() bool {
		list := tiesIn(s, "threads.json")
		return len(list) == 1 && len(list[0].Approvals) == 1
	})

	if err := s.Untie("a1"); err != nil {
		t.Fatal(err)
	}
	if s.Links()["a1"] != "" {
		t.Fatal("the row still shows the thread")
	}
	eventually(t, "the last note", func() bool {
		posts, _ := f.snapshot()
		return slices.ContainsFunc(posts, func(p posted) bool {
			return p.Thread == "1700000000.000100" && p.Text == "This thread is no longer tied to the assistant *Title a1*. A new message to the bot here starts a new assistant."
		})
	})
	eventually(t, "the approval shows it closed", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, u := range f.updates {
			if strings.Contains(u.Blocks, "No longer open.") {
				return true
			}
		}
		return false
	})
	if err := s.Untie("a1"); err == nil || err.Error() != "This assistant is not tied to a Slack thread." {
		t.Fatalf("a second untie answered %v", err)
	}

	before, _ := f.snapshot()
	apps.answer("a1", "after the untie")
	dm(t, ws, testOwner, "a new start", "1700000000.000300", "1700000000.000100", nil)
	eventually(t, "the reply starts a new assistant", func() bool { apps.mu.Lock(); defer apps.mu.Unlock(); return len(apps.starts) == 2 })
	after, _ := f.snapshot()
	for _, p := range after[len(before):] {
		if p.Text == "after the untie" {
			t.Fatal("an untied assistant still posts in its thread")
		}
	}
}

func TestParseLinkReadsWhatSlackHandsOut(t *testing.T) {
	me := identity{Team: testTeam, URL: "https://acme.slack.com/"}
	for raw, want := range map[string]spot{
		"https://acme.slack.com/archives/C0GENERAL/p1700000000000100":                                         {Channel: "C0GENERAL", TS: "1700000000.000100"},
		" https://ACME.slack.com/archives/D0OWNER/p1700000000000200?thread_ts=1700000000.000100&cid=D0OWNER ": {Channel: "D0OWNER", TS: "1700000000.000200", Thread: "1700000000.000100"},
		"https://app.slack.com/client/T0TEAM/G0GROUP/thread/G0GROUP-1700000000.000100":                        {Channel: "G0GROUP", TS: "1700000000.000100", Thread: "1700000000.000100"},
	} {
		got, err := parseLink(raw, me)
		if err != nil || got != want {
			t.Fatalf("%q reads %+v %v", raw, got, err)
		}
	}
	for raw, want := range map[string]error{
		"https://other.slack.com/archives/C0GENERAL/p1700000000000100":              errOtherTeam,
		"http://acme.slack.com/archives/C0GENERAL/p1700000000000100":                errOtherTeam,
		"https://app.slack.com/client/T0OTHER/C0GENERAL/thread/C0GENERAL-1.000100":  errOtherTeam,
		"https://app.slack.com/client/T0TEAM/C0GENERAL/thread/C0OTHER-1700000000.1": errNoLink,
		"https://acme.slack.com/archives/C0GENERAL/p123":                            errNoLink,
		"https://acme.slack.com/archives/c0general/p1700000000000100":               errNoLink,
		"https://acme.slack.com/archives/C0GENERAL/p1700000000000100?thread_ts=x":   errNoLink,
		"https://user@acme.slack.com/archives/C0GENERAL/p1700000000000100":          errNoLink,
		"javascript:alert(1)": errNoLink,
		"":                    errNoLink,
	} {
		if _, err := parseLink(raw, me); !errors.Is(err, want) {
			t.Fatalf("%q answered %v, not %v", raw, err, want)
		}
	}
}

// tiesIn is the list of ties the bot keeps in the file name.
func tiesIn(s *Service, name string) []chatbot.Tie {
	var list struct {
		Threads []chatbot.Tie `json:"threads"`
	}
	_ = statefile.Read(filepath.Join(s.dir, name), &list)
	return list.Threads
}
