package slack

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/chatbot"
)

// uploaded writes files into user-upload of the assistant's workspace, each
// with its own name as content.
func uploaded(t *testing.T, apps *fakeApps, names ...string) string {
	t.Helper()
	dir := filepath.Join(apps.fileDir(t), "user-upload")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func typed(apps *fakeApps, text string, files ...string) {
	_, _ = apps.write("a1", chatbot.Message{Kind: chatbot.KindTyped, Text: text, Files: attached(files), Settled: true}, true)
}

func TestTheFilesOfAMessageFollowItAndTheOthersAreNamed(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	dir := uploaded(t, apps, "a.png", "b.pdf", "blocked.exe")
	outside := filepath.Join(t.TempDir(), "secret.txt")
	_ = os.WriteFile(outside, []byte("secret"), 0o600)
	_ = os.Symlink(outside, filepath.Join(dir, "away.txt"))
	_ = os.WriteFile(filepath.Join(dir, "empty.txt"), nil, 0o600)
	f.refuseFile = "blocked.exe"
	started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	dm(t, ws, testOwner, "start", "1700000000.000100", "", map[string]any{"files": []map[string]any{}})
	eventually(t, "started", func() bool { return promptCount(apps) == 1 })

	typed(apps, "", "a.png")
	eventually(t, "the file", func() bool { return slices.Equal(f.sharedNames(), []string{"a.png"}) })
	typed(apps, "look", "a.png", "gone <1>.txt", "b.pdf", "empty.txt", "away.txt", "blocked.exe")
	eventually(t, "both posts", func() bool { posts, _ := f.snapshot(); return len(posts) == 3 })
	posts, marks := f.snapshot()
	want := []string{"Written in the cockpit", "Written in the cockpit\nlook", "Files not sent: gone &lt;1&gt;.txt, away.txt, empty.txt, blocked.exe"}
	if got := texts(posts); !slices.Equal(got, want) {
		t.Fatalf("the thread got %q, want %q", got, want)
	}
	if got := f.sharedNames(); !slices.Equal(got, []string{"a.png", "a.png", "b.pdf"}) {
		t.Fatalf("the files are %v", got)
	}
	if !marks[posts[1].TS] {
		t.Fatalf("the working mark stands on %v", marks)
	}
	var many []string
	for i := range chatbot.MaxFiles + 2 {
		many = append(many, fmt.Sprintf("%02d.txt", i))
		_ = os.WriteFile(filepath.Join(dir, many[i]), []byte("x"), 0o600)
	}
	typed(apps, "many", many...)
	eventually(t, "the rest is named", func() bool { posts, _ := f.snapshot(); return len(posts) == 5 })
	posts, _ = f.snapshot()
	if posts[4].Text != "Files not sent: 10.txt, 11.txt" || !slices.Equal(f.sharedNames()[3:], many[:chatbot.MaxFiles]) {
		t.Fatalf("%q after %v", posts[4].Text, f.sharedNames())
	}
}

// A try that stopped at the files or at the line that names the rest goes on
// there, also after a restart and with a file deleted in between.
func TestAStoppedTryRepeatsNeitherTextNorFiles(t *testing.T) {
	for _, stop := range []struct {
		method, part string
		shared       int
	}{{"files.completeUploadExternal", "a.png", 0}, {"chat.postMessage", "Files not sent", 1}} {
		f, apps := newFakeSlack(t), newFakeApps()
		dir := uploaded(t, apps, "a.png", "b.txt")
		state := t.TempDir()
		s := started(t, state, f, apps, true)
		ws := f.waitConnected(t)
		dm(t, ws, testOwner, "start", "1700000000.000100", "", nil)
		eventually(t, "started", func() bool { return promptCount(apps) == 1 })
		f.mu.Lock()
		f.stall = map[string]string{stop.method: stop.part}
		f.mu.Unlock()
		if stop.shared > 0 {
			_ = os.Remove(filepath.Join(dir, "b.txt"))
		}
		typed(apps, "look", "a.png", "b.txt")
		eventually(t, "the stop", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.stall) == 0 })
		eventually(t, "the mark while the files wait", func() bool { posts, marks := f.snapshot(); return len(posts) == 1 && marks[posts[0].TS] })
		halt(s)
		if stop.shared == 0 {
			_ = os.Remove(filepath.Join(dir, "b.txt"))
		}
		again := New(state, f.root(), apps)
		apps.mu.Lock()
		apps.kick = again.Kick
		apps.mu.Unlock()
		again.Start()
		t.Cleanup(func() { halt(again) })
		eventually(t, "the rest", func() bool { posts, _ := f.snapshot(); return len(posts) == 2 })
		apps.answer("a1", "done")
		eventually(t, "the answer", func() bool { posts, _ := f.snapshot(); return len(posts) == 3 })
		time.Sleep(200 * time.Millisecond)
		posts, _ := f.snapshot()
		if got := strings.Join(texts(posts), "|"); got != "Written in the cockpit\nlook|Files not sent: b.txt|done" || !slices.Equal(f.sharedNames(), []string{"a.png"}) {
			t.Fatalf("after a stop at %s the thread got %q with %v", stop.method, got, f.sharedNames())
		}
	}
}

// A file with spaces in its name is deleted while the questions of its answer
// wait. Its link is no link any more, the questions still arrive once.
func TestAStoppedAnswerKeepsItsPlaceWhileItsFileGoes(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	dir := uploaded(t, apps, "Bild von iOS.jpg")
	state := t.TempDir()
	s := started(t, state, f, apps, true)
	ws := f.waitConnected(t)
	dm(t, ws, testOwner, "start", "1700000000.000100", "", nil)
	eventually(t, "started", func() bool { return promptCount(apps) == 1 })
	f.mu.Lock()
	f.stall = map[string]string{"chat.postMessage": "Which?"}
	f.mu.Unlock()
	_, _ = apps.write("a1", chatbot.Message{Kind: chatbot.KindAnswer, Text: "Look: ![Bild von iOS](user-upload/Bild von iOS.jpg)", Settled: true,
		Ask: &chatbot.Ask{Fence: 0, Questions: []chatbot.Question{{Text: "Which?", Options: []string{"a", "b"}}}}}, false)
	eventually(t, "the stop", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.stall) == 0 })
	halt(s)
	_ = os.Remove(filepath.Join(dir, "Bild von iOS.jpg"))
	again := New(state, f.root(), apps)
	apps.mu.Lock()
	apps.kick = again.Kick
	apps.mu.Unlock()
	again.Start()
	t.Cleanup(func() { halt(again) })
	eventually(t, "the questions", func() bool { posts, _ := f.snapshot(); return len(posts) == 2 })
	apps.answer("a1", "done")
	eventually(t, "the next answer", func() bool { posts, _ := f.snapshot(); return len(posts) == 3 })
	posts, _ := f.snapshot()
	if got := texts(posts); got[0] != "Look: Bild von iOS (user-upload/Bild von iOS.jpg)" || !strings.Contains(got[1], "Which?") || got[2] != "done" || !slices.Equal(f.sharedNames(), []string{"Bild von iOS.jpg"}) {
		t.Fatalf("the thread got %q with %v", got, f.sharedNames())
	}
}
