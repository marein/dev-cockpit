package telegram

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTheOwnersFilesReachTheAssistantWithinTheLimits(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	logs := logged(t)
	started(t, f, apps, t.TempDir(), true)
	f.sayFile(testOwner, 0, "document", "notes.txt", "the notes", "", 9)
	eventually(t, "an assistant with the file", func() bool { return len(apps.said("a1")) == 1 })
	if p := apps.prompt("a1", 0); !slices.Equal(p.Files, []string{"notes.txt"}) || p.Text != "" || apps.files["a1/notes.txt"] != "the notes" {
		t.Fatalf("the assistant got %+v and %v", p, apps.files)
	}
	if f.topics[testOwner][0] != "2 notes.txt" {
		t.Fatalf("the topic is named %q", f.topics[testOwner][0])
	}
	topic := int64(2)
	f.sayFile(testOwner, topic, "photo", "", "a picture", "look at this", 9)
	eventually(t, "the photo", func() bool { return len(apps.said("a1")) == 2 })
	if p := apps.prompt("a1", 1); !slices.Equal(p.Files, []string{"photo.jpg"}) || p.Text != "look at this" || apps.files["a1/photo.jpg"] != "a picture" {
		t.Fatalf("the photo went as %+v", p)
	}
	downloads := f.count("download")
	f.sayFile(testOwner, topic, "document", "huge.zip", "x", "", 21<<20)
	f.sayFile(testOwner, topic, "document", "big.bin", strings.Repeat("x", 2000), "and this", 2000)
	eventually(t, "both refusals", func() bool {
		var said []string
		for _, m := range f.snapshot() {
			said = append(said, m.Text)
		}
		return slices.Contains(said, "huge.zip was not sent to the assistant. Telegram hands a bot files up to 20 MB.") &&
			slices.Contains(said, "big.bin was not sent to the assistant. That file is too large.")
	})
	if f.count("download") != downloads+1 || len(apps.said("a1")) != 3 || apps.prompt("a1", 2).Text != "and this" {
		t.Fatalf("a file above 20 MB was fetched or its message went on: %v", apps.said("a1"))
	}
	if strings.Contains(logs(), testToken) || strings.Contains(logs(), "AAHfake") {
		t.Fatal("the log holds the token")
	}
}

func TestAnAlbumIsOneMessageWithItsFiles(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	started(t, f, apps, t.TempDir(), true)
	f.mu.Lock()
	f.album = "g1"
	f.mu.Unlock()
	f.sayFile(testOwner, 0, "photo", "", "one", "two pictures", 3)
	f.sayFile(testOwner, 0, "photo", "", "two", "", 3)
	eventually(t, "one assistant", func() bool { return len(apps.said("a1")) == 1 })
	time.Sleep(300 * time.Millisecond)
	if len(apps.started()) != 1 || len(apps.said("a1")) != 1 {
		t.Fatalf("an album made %d assistants and %d messages", len(apps.started()), len(apps.said("a1")))
	}
	if p := apps.prompt("a1", 0); !slices.Equal(p.Files, []string{"photo.jpg", "photo-2.jpg"}) && !slices.Equal(p.Files, []string{"photo.jpg", "photo.jpg"}) || p.Text != "two pictures" {
		t.Fatalf("the album went as %+v", p)
	}
}

func TestAVoiceMessageReachesTheAssistantAsItsWordsOrAsAFileThatSaysWhy(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	apps.heard = "fix the login page"
	started(t, f, apps, t.TempDir(), true)
	f.sayFile(testOwner, 0, "voice", "", "OggS clip", "", 9)
	eventually(t, "the words", func() bool { return len(apps.said("a1")) == 1 })
	p := apps.prompt("a1", 0)
	if p.Text != "fix the login page" || !p.From.Voice || len(p.Files) != 0 || len(apps.files) != 0 || !slices.Equal(apps.clips, []string{"OggS clip"}) {
		t.Fatalf("the voice message went as %+v, files %v", p, apps.files)
	}
	if f.topics[testOwner][0] != "2 fix the login page" {
		t.Fatalf("the topic is named %q", f.topics[testOwner][0])
	}
	apps.mu.Lock()
	apps.deaf = "Speech to text is off in the cockpit."
	apps.mu.Unlock()
	f.sayFile(testOwner, 2, "voice", "", "OggS second", "listen", 11)
	eventually(t, "the clip", func() bool { return len(apps.said("a1")) == 2 })
	p = apps.prompt("a1", 1)
	if p.Text != "Voice message as a file. Speech to text is off in the cockpit.\n\nlisten" || p.From.Voice || !slices.Equal(p.Files, []string{"voice-message.oga"}) || apps.files["a1/voice-message.oga"] != "OggS second" {
		t.Fatalf("the voice message went as %+v, files %v", p, apps.files)
	}
	f.sayFile(testOwner, 2, "voice", "", "x", "", 30<<20)
	eventually(t, "the refusal", func() bool {
		s := f.snapshot()
		return len(s) > 0 && s[len(s)-1].Text == "The voice message was not sent to the assistant. Telegram hands a bot files up to 20 MB."
	})
	if len(apps.clips) != 2 || len(apps.said("a1")) != 2 {
		t.Fatal("a voice message above 20 MB was heard or sent")
	}
}

func TestTheFilesAnAnswerLinksGoUpFromItsWorkspaceAlone(t *testing.T) {
	f := newFakeTelegram(t)
	apps := newFakeApps()
	dir := apps.fileDir(t)
	files := filepath.Join(dir, "assistant-files")
	if err := os.MkdirAll(files, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"notes.txt": "the notes", "shot.png": "\x89PNG picture", "two.png": "\x89PNG second"} {
		if err := os.WriteFile(filepath.Join(files, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(files, "away.txt")); err != nil {
		t.Fatal(err)
	}
	big, err := os.Create(filepath.Join(files, "big.iso"))
	if err != nil || big.Truncate(51<<20) != nil {
		t.Fatalf("big: %v", err)
	}
	big.Close()
	started(t, f, apps, t.TempDir(), true)
	topic := topicWith(t, f, apps)
	apps.answer("a1", "Here: [notes](assistant-files/notes.txt), ![shot]("+files+"/shot.png), [copy]("+files+"/notes.txt), [outside]("+outside+"), [private]("+files+"/../assistant-files/two.png), [away](assistant-files/away.txt), [big](assistant-files/big.iso) and [up](../../etc/passwd).")
	eventually(t, "the files", func() bool { return len(f.sentUp()) == 1 })
	up := f.sentUp()[0]
	if up.Method != "sendMediaGroup" || up.Thread != topic || !slices.Equal(up.Names, []string{"notes.txt", "shot.png"}) || !slices.Equal(up.Bodies, []string{"the notes", "\x89PNG picture"}) {
		t.Fatalf("the files went as %+v", up)
	}
	if up.Caption != "<i>Larger than the 50 MB Telegram takes from a bot, so only in the cockpit: big.iso</i>" {
		t.Fatalf("the caption reads %q", up.Caption)
	}
	apps.answer("a1", "![a](assistant-files/shot.png) ![b](assistant-files/two.png)")
	eventually(t, "the photos", func() bool { return len(f.sentUp()) == 2 })
	if up := f.sentUp()[1]; up.Method != "sendMediaGroup" || !slices.Equal(up.Names, []string{"shot.png", "two.png"}) || up.Caption != "" {
		t.Fatalf("the photos went as %+v", up)
	}
	f.mu.Lock()
	f.refusePhotos = true
	f.mu.Unlock()
	apps.answer("a1", "![a](assistant-files/shot.png)")
	eventually(t, "the photo as a document", func() bool { u := f.sentUp(); return len(u) == 3 && u[2].Method == "sendDocument" })
	if f.count("sendPhoto") != 1 || !slices.Equal(f.sentUp()[2].Names, []string{"shot.png"}) {
		t.Fatalf("the refused photo went as %+v after %d tries", f.sentUp()[2], f.count("sendPhoto"))
	}
	for _, u := range f.sentUp() {
		if slices.Contains(u.Names, "away.txt") || slices.Contains(u.Names, "secret.txt") || slices.Contains(u.Bodies, "secret") {
			t.Fatal("a file from outside the workspace went up")
		}
	}
}
