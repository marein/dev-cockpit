package telegram

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/marein/dev-cockpit/internal/chatbot"
)

func TestTheFilesOfAMessageFollowItAndTheOthersAreNamed(t *testing.T) {
	f, apps := newFakeTelegram(t), newFakeApps()
	dir := filepath.Join(apps.fileDir(t), "user-upload")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.png", "b.jpg", "c.pdf", "bad.zip"} {
		_ = os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600)
	}
	_ = os.WriteFile(filepath.Join(dir, "empty.txt"), nil, 0o600)
	big, err := os.Create(filepath.Join(dir, "big.iso"))
	if err != nil || big.Truncate(maxShare+1) != nil {
		t.Fatalf("big: %v", err)
	}
	big.Close()
	started(t, f, apps, t.TempDir(), true)
	topic := topicWith(t, f, apps)
	typed := func(text string, files ...string) {
		_, _ = apps.write("a1", chatbot.Message{Kind: chatbot.KindTyped, Text: text, Files: attached(files), Settled: true}, true)
	}
	read := func() (out []string) {
		for _, m := range f.snapshot() {
			out = append(out, m.Text)
		}
		return out
	}

	f.mu.Lock()
	f.stall = "sendDocument"
	f.mu.Unlock()
	typed("look", "c.pdf", "a.png", "empty.txt", "b.jpg", "gone&.txt", "big.iso")
	eventually(t, "the photos before the stop", func() bool { return len(f.sentUp()) == 1 })
	eventually(t, "the line after it", func() bool { return len(read()) == 2 })
	if got, want := read(), []string{"<i>Written in the cockpit</i>\nlook", "<i>Files not sent: gone&amp;.txt, empty.txt</i>"}; !slices.Equal(got, want) {
		t.Fatalf("the topic got %q, want %q", got, want)
	}
	ups := f.sentUp()
	if len(ups) != 2 || ups[0].Method != "sendMediaGroup" || !slices.Equal(ups[0].Names, []string{"a.png", "b.jpg"}) || ups[0].Caption != "" || ups[0].Thread != topic {
		t.Fatalf("the uploads are %+v", ups)
	}
	if ups[1].Method != "sendDocument" || !slices.Equal(ups[1].Names, []string{"c.pdf"}) || ups[1].Caption != "<i>Larger than the 50 MB Telegram takes from a bot, so only in the cockpit: big.iso</i>" {
		t.Fatalf("the document went as %+v", ups[1])
	}
	if f.mark(testOwner, f.snapshot()[0].Message) != workingMark {
		t.Fatal("the working mark is not on the message")
	}

	f.mu.Lock()
	f.refuse = "bad.zip"
	f.mu.Unlock()
	typed("", "bad.zip")
	eventually(t, "the refused file", func() bool { return len(read()) == 4 })
	if got, want := read()[2:], []string{"<i>Written in the cockpit</i>", "<i>Files not sent: bad.zip</i>"}; !slices.Equal(got, want) {
		t.Fatalf("the topic got %q, want %q", got, want)
	}
}

func TestALinkedFileWithSpacesInItsNameFollowsTheAnswer(t *testing.T) {
	f, apps := newFakeTelegram(t), newFakeApps()
	dir := filepath.Join(apps.fileDir(t), "user-upload")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Bild von iOS.jpg", "Größe  (1).png"} {
		_ = os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600)
	}
	started(t, f, apps, t.TempDir(), true)
	topicWith(t, f, apps)
	apps.answer("a1", "![Bild von iOS](user-upload/Bild von iOS.jpg) [it](user-upload/Größe  (1).png) [no](user-upload/not there.png)")
	eventually(t, "the photos", func() bool { return len(f.sentUp()) == 1 })
	want := "Bild von iOS (user-upload/Bild von iOS.jpg) it (user-upload/Größe  (1).png) [no](user-upload/not there.png)"
	if got := f.snapshot(); got[len(got)-1].Text != want {
		t.Fatalf("the topic got %q, want %q", got[len(got)-1].Text, want)
	}
	if up := f.sentUp()[0]; up.Method != "sendMediaGroup" || !slices.Equal(up.Names, []string{"Bild von iOS.jpg", "Größe  (1).png"}) {
		t.Fatalf("the upload is %+v", up)
	}
}
