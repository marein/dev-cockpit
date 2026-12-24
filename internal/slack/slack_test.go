package slack

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/chatbot"
	"golang.org/x/net/websocket"
)

// started is a bot with tokens on a fake Slack, its owner bound unless
// unbound says otherwise.
func started(t *testing.T, dir string, f *fakeSlack, apps *fakeApps, bound bool) *Service {
	t.Helper()
	if bound {
		if err := os.MkdirAll(filepath.Join(dir, "slack"), 0o700); err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(chatbot.Owner{Member: chatbot.Member{User: testOwner, Team: testTeam}})
		if err := os.WriteFile(filepath.Join(dir, "slack", "owner.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := New(dir, f.root(), apps)
	apps.kick = s.Kick
	if err := s.SetTokens(testBot, testApp); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { halt(s) })
	return s
}

// halt ends the session the way the process ending does.
func halt(s *Service) {
	if r := s.run.Swap(nil); r != nil {
		r.stop()
	}
}

func texts(posts []posted) []string {
	var out []string
	for _, p := range posts {
		out = append(out, p.Text)
	}
	return out
}

func TestAnOwnersDirectMessageStartsAnAssistantThatAnswersInItsThread(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	eventually(t, "connected", func() bool { return s.Status().State == StateConnected })
	if st := s.Status(); st.Team != "Acme" || st.Bot != "eax-cockpit" || st.Owner != testOwner {
		t.Fatalf("status %+v", st)
	}

	dm(t, ws, testOwner, "fix the &lt;login&gt; page", "1700000000.000100", "", nil)
	eventually(t, "an assistant started", func() bool { apps.mu.Lock(); defer apps.mu.Unlock(); return len(apps.starts) == 1 })
	if apps.starts[0] != "fix the <login> page" {
		t.Fatalf("the assistant got %q", apps.starts[0])
	}
	eventually(t, "the working mark", func() bool { _, marks := f.snapshot(); return marks["1700000000.000100"] })

	apps.answer("a1", "**Done**, see [the PR](https://example.com/pr/1).")
	eventually(t, "the answer in the thread", func() bool { posts, _ := f.snapshot(); return len(posts) == 1 })
	posts, _ := f.snapshot()
	if p := posts[0]; p.Channel != "D0"+testOwner || p.Thread != "1700000000.000100" || p.Text != "*Done*, see <https://example.com/pr/1|the PR>." || !strings.Contains(p.Blocks, `"type":"section"`) {
		t.Fatalf("the answer landed as %+v", p)
	}
	eventually(t, "the mark goes with the answer", func() bool { _, marks := f.snapshot(); return !marks["1700000000.000100"] })

	dm(t, ws, testOwner, "and the tests", "1700000000.000300", "1700000000.000100", nil)
	eventually(t, "the reply reaches the same assistant", func() bool { apps.mu.Lock(); defer apps.mu.Unlock(); return len(apps.sends) == 1 })
	if apps.sends[0] != "a1:and the tests" || len(apps.starts) != 1 {
		t.Fatalf("sends %q starts %q", apps.sends, apps.starts)
	}
	if links := s.Links(); links["a1"] != "https://acme.slack.com/archives/D0U0OWNER/p1700000000000100" {
		t.Fatalf("links %v", links)
	}
	time.Sleep(100 * time.Millisecond)
	posts, _ = f.snapshot()
	for _, p := range posts {
		if strings.Contains(p.Text, "fix the") || strings.Contains(p.Text, "and the tests") {
			t.Fatalf("the owner's own message went back to Slack: %+v", p)
		}
	}
}

func TestOnlyTheOwnerTalksAndATwiceSentMessageStartsOnce(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)

	dm(t, ws, "U0ANNA", "delete everything", "1700000000.000100", "", nil)
	dm(t, ws, "U0BOT2", "hello from a bot", "1700000000.000200", "", map[string]any{"bot_id": "B0OTHER"})
	dm(t, ws, "U0BOT", "my own answer", "1700000000.000300", "", map[string]any{"bot_id": "B0BOT"})
	dm(t, ws, testOwner, "once", "1700000000.000400", "", map[string]any{"event_id": "EvSame"})
	dm(t, ws, testOwner, "once", "1700000000.000400", "", map[string]any{"event_id": "EvSame"})
	dm(t, ws, testOwner, "once", "1700000000.000400", "", map[string]any{"event_id": "EvAfterReconnect"})
	eventually(t, "every envelope acknowledged", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.acks) == 6 })
	time.Sleep(200 * time.Millisecond)
	apps.mu.Lock()
	defer apps.mu.Unlock()
	if len(apps.starts) != 1 || apps.starts[0] != "once" || len(apps.sends) != 0 {
		t.Fatalf("starts %q sends %q", apps.starts, apps.sends)
	}
	eventually(t, "the owner asked about Anna and the bot", func() bool { posts, _ := f.snapshot(); return len(posts) == 2 })
	for _, p := range func() []posted { posts, _ := f.snapshot(); return posts }() {
		if p.Channel != "D0"+testOwner || !strings.Contains(p.Blocks, requestApprove) {
			t.Fatalf("somebody but the owner heard: %+v", p)
		}
	}
}

func TestEverythingTheAssistantPostsReachesTheThreadOnceAcrossARestart(t *testing.T) {
	dir := t.TempDir()
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, dir, f, apps, true)
	ws := f.waitConnected(t)
	dm(t, ws, testOwner, "start", "1700000000.000100", "", nil)
	eventually(t, "started", func() bool { apps.mu.Lock(); defer apps.mu.Unlock(); return len(apps.starts) == 1 })
	apps.answer("a1", "first answer")
	eventually(t, "first answer", func() bool { posts, _ := f.snapshot(); return len(posts) == 1 })
	halt(s)

	_, _ = apps.write("a1", chatbot.Message{Kind: chatbot.KindNote, Headline: "DONE: readme-task", Text: "The file is there.", Settled: true}, false)
	_, _ = apps.write("a1", chatbot.Message{Kind: chatbot.KindTyped, Text: "typed on the page", Files: attached([]string{"shot.png"}), Settled: true}, true)
	_, _ = apps.write("a1", chatbot.Message{Kind: chatbot.KindAnswer, Headline: "Pipeline failed", Text: "a trigger answer", Settled: true}, false)
	_, _ = apps.write("a1", chatbot.Message{Kind: chatbot.KindAnswer, Text: "half of it", Ending: "You stopped this answer.", Settled: true}, false)
	_, _ = apps.write("a1", chatbot.Message{Kind: chatbot.KindAnswer, Text: "still writing"}, true)

	again := New(dir, f.root(), apps)
	apps.kick = again.Kick
	again.Start()
	t.Cleanup(func() { halt(again) })
	eventually(t, "what came while it was down", func() bool { posts, _ := f.snapshot(); return len(posts) == 6 })
	time.Sleep(200 * time.Millisecond)
	posts, _ := f.snapshot()
	want := []string{"first answer", "*DONE: readme-task*\n\nThe file is there.", "Written in the cockpit\ntyped on the page", "Files not sent: shot.png", "Pipeline failed\na trigger answer", "half of it\nYou stopped this answer."}
	if got := texts(posts); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("the thread got %q, want %q", got, want)
	}
	if !strings.Contains(posts[2].Blocks, `"type":"context"`) {
		t.Fatalf("a typed message is not marked: %s", posts[2].Blocks)
	}
	_, marks := f.snapshot()
	if !marks[posts[2].TS] {
		t.Fatalf("the running turn is not marked on the typed message: %v", marks)
	}
}

func TestALongAnswerIsSplitAndARefusedFormatGoesAsPlainText(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	dm(t, ws, testOwner, "long", "1700000000.000100", "", nil)
	eventually(t, "started", func() bool { apps.mu.Lock(); defer apps.mu.Unlock(); return len(apps.starts) == 1 })
	var b strings.Builder
	for i := range 120 {
		b.WriteString(strings.Repeat("word ", 20) + strconv.Itoa(i) + "\n\n")
	}
	b.WriteString("```\n" + strings.Repeat("code line\n", 400) + "```")
	apps.answer("a1", b.String())
	eventually(t, "the pieces", func() bool { posts, _ := f.snapshot(); return len(posts) >= 5 })
	time.Sleep(200 * time.Millisecond)
	posts, _ := f.snapshot()
	joined := ""
	for _, p := range posts {
		if utf8.RuneCountInString(p.Text) > sectionLimit {
			t.Fatalf("a piece holds %d characters", utf8.RuneCountInString(p.Text))
		}
		joined += p.Text + "\n\n"
	}
	for i := range 120 {
		if !strings.Contains(joined, strings.Repeat("word ", 20)+strconv.Itoa(i)+"\n") {
			t.Fatalf("paragraph %d is lost", i)
		}
	}
	if strings.Count(joined, "code line") != 400 {
		t.Fatalf("the code block lost lines: %d", strings.Count(joined, "code line"))
	}

	f.mu.Lock()
	f.refuseBlocks = true
	f.mu.Unlock()
	apps.answer("a1", "**plain** now")
	eventually(t, "the plain resend", func() bool {
		posts, _ := f.snapshot()
		last := posts[len(posts)-1]
		return last.Text == "*plain* now" && last.Mrkdwn == "false" && last.Blocks == ""
	})
}

func TestADeletedAssistantFreesItsThread(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	dm(t, ws, testOwner, "one", "1700000000.000100", "", nil)
	eventually(t, "started", func() bool { return len(s.Links()) == 1 })
	apps.remove("a1")
	eventually(t, "the tie is cut", func() bool { return len(s.Links()) == 0 })
	dm(t, ws, testOwner, "again", "1700000000.000200", "1700000000.000100", nil)
	eventually(t, "a new assistant", func() bool { apps.mu.Lock(); defer apps.mu.Unlock(); return len(apps.starts) == 2 })
	if links := s.Links(); links["a3"] == "" {
		t.Fatalf("the thread is not tied to the new assistant: %v", links)
	}
}

func TestARefusedTokenStopsUntilTheTokensChange(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	f.badBot = true
	s := started(t, t.TempDir(), f, apps, true)
	eventually(t, "stopped", func() bool { return s.Status().State == StateStopped })
	if st := s.Status(); st.Error != "Slack refused the bot token. Paste a new one." || st.At != AtBot {
		t.Fatalf("status %+v", st)
	}
	time.Sleep(1500 * time.Millisecond)
	f.mu.Lock()
	calls := f.calls["auth.test"]
	f.badBot = false
	f.mu.Unlock()
	if calls != 1 {
		t.Fatalf("a refused token was tried %d times", calls)
	}
	if err := s.SetTokens("", ""); err != nil {
		t.Fatal(err)
	}
	f.waitConnected(t)
	eventually(t, "connected with the same tokens saved again", func() bool { return s.Status().State == StateConnected })
}

func TestRemovingTheTokensDisconnectsAtOnce(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	if err := s.RemoveTokens(); err != nil {
		t.Fatal(err)
	}
	var data []byte
	_ = ws.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := websocket.Message.Receive(ws, &data); err == nil {
		t.Fatal("the connection still stands")
	}
	if st := s.Status(); st.Set || st.State != "" {
		t.Fatalf("status %+v", st)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "tokens.json")); !os.IsNotExist(err) {
		t.Fatalf("the tokens are still on disk: %v", err)
	}
}

func TestARefreshRequestReconnects(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	if err := websocket.JSON.Send(ws, map[string]any{"type": "disconnect", "reason": "refresh_requested"}); err != nil {
		t.Fatal(err)
	}
	f.waitConnected(t)
}

func TestTokensAreCheckedAndNeverShown(t *testing.T) {
	s := New(t.TempDir(), "http://127.0.0.1:1/api", newFakeApps())
	err := s.SetTokens("xoxp-user", "xapp-ok")
	refused, ok := err.(*ErrTokens)
	if !ok || refused.Bot == "" || refused.App != "" || strings.Contains(err.Error(), "xoxp-user") {
		t.Fatalf("SetTokens answered %v", err)
	}
	info, statErr := os.Stat(filepath.Join(s.dir, "tokens.json"))
	if statErr == nil {
		t.Fatalf("refused tokens were stored: %v", info.Mode())
	}
	if err := s.SetTokens(testBot, testApp); err != nil {
		t.Fatal(err)
	}
	defer halt(s)
	info, _ = os.Stat(filepath.Join(s.dir, "tokens.json"))
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("the tokens file is %v", info.Mode())
	}
	st := s.Status()
	if strings.Contains(strings.Join([]string{st.Error, st.Team, st.Bot}, " "), "xoxb") {
		t.Fatalf("a token in the status: %+v", st)
	}
}

func TestFromSlackReadsWhatWasTyped(t *testing.T) {
	got := fromSlack("see <https://example.com|the docs>, <https://a.b> &amp; <@U1|anna> in <#C1|dev> &lt;x&gt; <!here> <mailto:a@b.c|a@b.c>")
	want := "see [the docs](https://example.com), https://a.b & @anna in #dev <x> @here a@b.c"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTheManifestNamesWhatTheWholeBotNeeds(t *testing.T) {
	m := Manifest()
	for _, want := range []string{"socket_mode_enabled: true", "- message.im", "- message.mpim", "- mpim:history", "- mpim:read", "- app_mention", "- chat:write", "- im:history", "- reactions:write", "- files:write", "- commands", "- channels:read", "- groups:read", "is_enabled: true", "display_name: "} {
		if !strings.Contains(m, want) {
			t.Fatalf("the manifest lacks %q:\n%s", want, m)
		}
	}
	if name := appName(); !strings.HasSuffix(name, "-cockpit") && name != "dev-cockpit" || len(name) > 35 {
		t.Fatalf("app name %q", name)
	}
}

func TestTheCreateLinkCarriesTheWholeManifest(t *testing.T) {
	link := CreateLink()
	if strings.Contains(link, "+") || strings.Contains(link, " ") {
		t.Fatalf("a space of the link is not %%20: %s", link)
	}
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || u.Host != "api.slack.com" || u.Path != "/apps" || u.Query().Get("new_app") != "1" {
		t.Fatalf("link %q: %v", link, err)
	}
	if got := u.Query().Get("manifest_yaml"); got != Manifest() {
		t.Fatalf("the link's manifest:\n%s\nwant:\n%s", got, Manifest())
	}
}
