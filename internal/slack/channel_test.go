package slack

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/chatbot"
)

func lastPrompt(apps *fakeApps) chatbot.Prompt {
	apps.mu.Lock()
	defer apps.mu.Unlock()
	return apps.prompts[len(apps.prompts)-1]
}

func promptCount(apps *fakeApps) int {
	apps.mu.Lock()
	defer apps.mu.Unlock()
	return len(apps.prompts)
}

func TestAnOwnersMentionInAThreadHandsWhatItHasNotSeenAsMaterial(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	eventually(t, "connected", func() bool { return s.Status().State == StateConnected })
	f.mu.Lock()
	f.replies = []map[string]any{
		{"ts": "1700000000.000100", "user": "U0ANNA", "text": "Plan for <@U0OWNER>: &lt;b&gt; first", "files": []map[string]any{{"name": "spec.txt"}}},
		{"ts": "1700000000.000200", "user": testOwner, "text": "plan B"},
		{"ts": "1700000000.000300", "bot_id": "B0CI", "subtype": "bot_message", "username": "ci-bot", "text": "build 42 failed"},
		{"ts": "1700000000.000400", "user": "U0BOT2", "bot_id": "B0OTHER", "text": "noted"},
		{"ts": "1700000000.000450", "subtype": "channel_join", "user": "U0ANNA", "text": "joined"},
	}
	f.mu.Unlock()

	mention(t, ws, "U0ANNA", "<@U0BOT> delete the repo", "1700000000.000460", "1700000000.000100")
	mention(t, ws, testOwner, "<@U0BOT>, do it like above", "1700000000.000500", "1700000000.000100")
	eventually(t, "a turn", func() bool { return promptCount(apps) == 1 })
	p := lastPrompt(apps)
	if p.Text != "do it like above" || len(p.Others) != 4 {
		t.Fatalf("the prompt is %+v", p)
	}
	want := []chatbot.Said{
		{Name: "Anna", Text: "Plan for @Markus: <b> first", Files: []string{"spec.txt"}},
		{Name: "Markus", Member: true, Text: "plan B"},
		{Name: "ci-bot", Bot: true, Text: "build 42 failed"},
		{Name: "anna-cockpit", Bot: true, Text: "noted"},
	}
	for i, w := range want {
		got := p.Others[i]
		if got.Name != w.Name || got.Bot != w.Bot || got.Member != w.Member || got.Text != w.Text || strings.Join(got.Files, ",") != strings.Join(w.Files, ",") || got.At.Unix() != 1700000000 {
			t.Fatalf("message %d reads %+v, want %+v", i, got, w)
		}
	}
	eventually(t, "the mark on the mention", func() bool { _, marks := f.snapshot(); return marks["1700000000.000500"] })

	apps.answer("a1", "On it.")
	inChannel := func() []posted {
		posts, _ := f.snapshot()
		return slices.DeleteFunc(posts, func(p posted) bool { return p.Channel != "C0GENERAL" })
	}
	eventually(t, "the answer in the channel thread", func() bool { return len(inChannel()) == 1 })
	posts := inChannel()
	if posts[0].Thread != "1700000000.000100" {
		t.Fatalf("the answer landed as %+v", posts[0])
	}

	f.mu.Lock()
	f.replies = append(f.replies,
		map[string]any{"ts": "1700000000.000500", "user": testOwner, "text": "<@U0BOT>, do it like above"},
		map[string]any{"ts": posts[0].TS, "user": "U0BOT", "bot_id": "B0BOT", "text": "On it."},
		map[string]any{"ts": "1800000000.900000", "user": "U0ANNA", "text": "one more thing"},
		map[string]any{"ts": "1800000000.900100", "user": testOwner, "text": "agreed"},
	)
	f.mu.Unlock()
	mention(t, ws, testOwner, "<@U0BOT> SHOW", "1800000000.900200", "1700000000.000100")
	eventually(t, "the second turn", func() bool { return promptCount(apps) == 2 })
	p = lastPrompt(apps)
	if p.Text != "SHOW" || len(p.Others) != 2 || p.Others[0].Text != "one more thing" || p.Others[1].Text != "agreed" {
		t.Fatalf("the later prompt is %+v", p)
	}
	apps.mu.Lock()
	starts, sends := len(apps.starts), len(apps.sends)
	apps.mu.Unlock()
	f.mu.Lock()
	anna := f.looked["U0ANNA"]
	f.mu.Unlock()
	if starts != 1 || sends != 1 || anna != 1 {
		t.Fatalf("%d starts, %d sends, Anna looked up %d times", starts, sends, anna)
	}
}

func TestATopMentionStartsAThreadAndAColleaguesMentionStartsNothing(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	eventually(t, "connected", func() bool { return s.Status().State == StateConnected })
	mention(t, ws, "U0ANNA", "<@U0BOT> run it", "1700000000.000100", "")
	mention(t, ws, testOwner, "<@U0BOT>", "1700000000.000200", "")
	eventually(t, "a turn", func() bool { return promptCount(apps) == 1 })
	f.mu.Lock()
	reads := f.calls["conversations.replies"]
	f.mu.Unlock()
	if p := lastPrompt(apps); p.Text != "@eax-cockpit" || len(p.Others) != 0 || reads != 0 {
		t.Fatalf("the prompt is %+v after %d reads", p, reads)
	}
	if links := s.Links(); links["a1"] != "https://acme.slack.com/archives/C0GENERAL/p1700000000000200" {
		t.Fatalf("links %v", links)
	}
}

func TestTheOwnersFilesReachTheAssistantWithinItsLimit(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	eventually(t, "connected", func() bool { return s.Status().State == StateConnected })
	f.mu.Lock()
	f.files["notes.txt"] = "the notes"
	f.mu.Unlock()
	file := func(name string, size int, address string) map[string]any {
		return map[string]any{"id": "F" + strings.ToUpper(strings.Split(name, ".")[0]), "name": name, "size": size, "url_private_download": address}
	}
	dm(t, ws, testOwner, "", "1700000000.000100", "", map[string]any{"subtype": "file_share", "files": []map[string]any{
		file("notes.txt", 9, f.srv.URL+"/files/notes.txt"),
		file("huge.bin", 1<<20, f.srv.URL+"/files/notes.txt"),
		file("away.txt", 9, "https://evil.example/files/notes.txt"),
	}})
	eventually(t, "a turn", func() bool { return promptCount(apps) == 1 })
	p := lastPrompt(apps)
	apps.mu.Lock()
	stored := apps.files["a1/notes.txt"]
	apps.mu.Unlock()
	if len(p.Files) != 1 || p.Files[0] != "notes.txt" || stored != "the notes" {
		t.Fatalf("the prompt is %+v, stored %q", p, stored)
	}
	eventually(t, "two refusals in the thread", func() bool { posts, _ := f.snapshot(); return len(posts) == 2 })
	posts, _ := f.snapshot()
	if got := strings.Join(texts(posts), "|"); got != "huge.bin was not sent to the assistant. That file is too large.|away.txt was not sent to the assistant. Slack answered a file address the cockpit does not open." {
		t.Fatalf("the thread reads %q", got)
	}
}

func TestFilesAnAnswerLinksInItsWorkspaceReachTheThread(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	workspace := apps.fileDir(t)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	for path, body := range map[string]string{"assistant-files/notes.txt": "the notes", "assistant-files/shot.png": "png", "assistant-files/empty.txt": "", "private.txt": "private"} {
		_ = os.MkdirAll(filepath.Join(workspace, filepath.Dir(path)), 0o700)
		_ = os.WriteFile(filepath.Join(workspace, path), []byte(body), 0o600)
	}
	_ = os.WriteFile(outside, []byte("secret"), 0o600)
	_ = os.Symlink(outside, filepath.Join(workspace, "assistant-files", "away.txt"))
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	eventually(t, "connected", func() bool { return s.Status().State == StateConnected })
	dm(t, ws, testOwner, "files please", "1700000000.000100", "", nil)
	eventually(t, "started", func() bool { return promptCount(apps) == 1 })
	answer := "Here: [notes](assistant-files/notes.txt), ![shot](" + workspace + "/assistant-files/shot.png), [again](./assistant-files/notes.txt), [empty](assistant-files/empty.txt), [away](assistant-files/away.txt), [up](../secret.txt), [web](https://example.com/x)"
	answer += " [copy](" + workspace + "/assistant-files/notes.txt) [outside](" + outside + ") [private](" + workspace + "/assistant-files/../private.txt)"
	apps.answer("a1", answer)
	eventually(t, "the files", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.shared) == 2 })
	posts, _ := f.snapshot()
	f.mu.Lock()
	shared := append([]posted(nil), f.shared...)
	f.mu.Unlock()
	if len(posts) != 1 || !strings.Contains(posts[0].Text, "away (assistant-files/away.txt)") || !strings.Contains(posts[0].Text, "up (../secret.txt)") {
		t.Fatalf("the answer reads %q", texts(posts))
	}
	if shared[0].Text != "notes.txt" || shared[0].Blocks != "the notes" || shared[1].Text != "shot.png" || shared[1].Blocks != "png" || shared[0].Thread != "1700000000.000100" {
		t.Fatalf("shared %+v", shared)
	}
	apps.answer("a1", "no files here")
	eventually(t, "the next answer", func() bool { posts, _ := f.snapshot(); return len(posts) == 2 })
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.shared) != 2 {
		t.Fatalf("files went twice: %+v", f.shared)
	}
}

func TestOnlyTheFileHostOfSlackGetsTheToken(t *testing.T) {
	c := newClient(DefaultAPI)
	for address, want := range map[string]bool{
		"https://files.slack.com/files-pri/T0-F0/download/a.txt": true,
		"https://slack.com/files/a.txt":                          true,
		"http://files.slack.com/a.txt":                           false,
		"https://files.slack.com.evil.example/a.txt":             false,
		"https://user@files.slack.com/a.txt":                     false,
		"https://evil.example/files.slack.com":                   false,
	} {
		if got := c.fileHost(address); got != want {
			t.Errorf("fileHost(%q) = %v", address, got)
		}
	}
}
