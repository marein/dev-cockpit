package antigravity

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/coder"
)

const startKey = "9a8b7c6d-0000-4000-8000-000000000001"

// status is a run's JSON the way agy 1.5.30 hands it over, cut to the fields
// that matter and a few that move without meaning anything.
func status(state, conversation string, pending bool, quota string) []byte {
	out := `{"cwd":"/work","session_id":"` + conversation + `","conversation_id":"` + conversation + `","version":"1.5.30","product":"antigravity","agent_state":"` + state + `"`
	if pending {
		out += `,"tool_confirmation_pending":true`
	}
	return []byte(out + `,"quota":{"q":{"remaining_fraction":` + quota + `}},"terminal_width":100}`)
}

func testStatusLine(t *testing.T) (StatusLine, string) {
	t.Helper()
	root := t.TempDir()
	return StatusLine{root: root, words: filepath.Join(t.TempDir(), "words"), now: time.Now}, root
}

// signals runs a life's runs and answers the signals they hand on, as
// terminal, name, type and session.
func signals(s StatusLine, life string, runs ...[]byte) []string {
	var out []string
	for _, run := range runs {
		if signal, ok := s.Signal(run, startKey, life); ok {
			out = append(out, strings.Join([]string{signal.Terminal, signal.Event.Name, signal.Event.Type, signal.Event.Session}, " "))
		}
	}
	return out
}

// The runs agy made for a turn whose run command waited on its approval: a
// signal for each change, none for a run that repeats the state.
func TestATurnIsSignalledOncePerChange(t *testing.T) {
	s, _ := testStatusLine(t)
	got := signals(s, "a1",
		status("authenticating", "", false, "1"),
		status("idle", "", false, "1"),
		status("idle", "", false, "0.9"),
		status("working", firstID, false, "0.9"),
		status("working", firstID, false, "0.8"),
		status("tool_use", firstID, true, "0.8"),
		status("tool_use", firstID, true, "0.8"),
		status("working", firstID, false, "0.8"),
		status("idle", firstID, false, "0.8"),
		status("idle", firstID, false, "0.7"),
	)
	want := []string{
		startKey + " SessionStart  ",
		firstID + " TurnStart  " + firstID,
		firstID + " Notification permission " + firstID,
		firstID + " TurnStart  " + firstID,
		firstID + " Stop  " + firstID,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("signals:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Escape and Ctrl+C both take agy from working to idle: the turn ends. A
// failed turn ends the same way.
func TestACanceledOrFailedTurnEnds(t *testing.T) {
	s, _ := testStatusLine(t)
	got := signals(s, "b2",
		status("idle", firstID, false, "1"),
		status("working", firstID, false, "1"),
		status("idle", firstID, false, "1"),
		status("working", firstID, false, "1"),
		status("error", firstID, false, "1"),
		status("idle", firstID, false, "1"),
	)
	want := []string{
		firstID + " SessionStart  " + firstID,
		firstID + " TurnStart  " + firstID,
		firstID + " Stop  " + firstID,
		firstID + " TurnStart  " + firstID,
		firstID + " Stop  " + firstID,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("signals:\n%s", strings.Join(got, "\n"))
	}
}

// A question runs as a tool, the transcript names it: it asks while its call
// is the newest step, and the answer opens the turn again.
func TestAQuestionAsks(t *testing.T) {
	s, root := testStatusLine(t)
	writeTranscript(t, root, firstID, userColor, askColor)
	got := signals(s, "c3",
		status("working", firstID, false, "1"),
		status("tool_use", firstID, false, "1"),
		status("tool_use", firstID, false, "0.9"),
	)
	writeTranscript(t, root, firstID, userColor, askColor, answerColor)
	got = append(got, signals(s, "c3",
		status("working", firstID, false, "0.9"),
		status("tool_use", firstID, false, "0.9"),
		status("idle", firstID, false, "0.9"),
	)...)
	want := []string{
		firstID + " TurnStart  " + firstID,
		firstID + " Notification question " + firstID,
		firstID + " TurnStart  " + firstID,
		firstID + " Stop  " + firstID,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("signals:\n%s", strings.Join(got, "\n"))
	}
}

// A resume is a life of its own: a turn the life before left open ends
// nothing when the session comes up idle.
func TestEveryLifeStartsAfresh(t *testing.T) {
	s, _ := testStatusLine(t)
	signals(s, "d4", status("idle", firstID, false, "1"), status("working", firstID, false, "1"))
	got := signals(s, "e5", status("idle", firstID, false, "1"))
	if len(got) != 1 || got[0] != firstID+" SessionStart  "+firstID {
		t.Fatalf("the resumed life said %q", got)
	}
}

// A run that cannot be read, a life or a key that is no name, and a state
// before agy is ready say nothing. A conversation id that is not agy's is
// none, the signal goes to the key.
func TestWhatCannotBeReadSaysNothing(t *testing.T) {
	s, _ := testStatusLine(t)
	for _, c := range []struct {
		run       []byte
		key, life string
	}{
		{[]byte("not json"), startKey, "f6"},
		{status("working", firstID, false, "1"), startKey, "../x"},
		{status("working", firstID, false, "1"), startKey, ""},
		{status("working", firstID, false, "1"), "../../etc", "f6"},
		{status("initializing", firstID, false, "1"), startKey, "f6"},
		{status("authenticating", "", false, "1"), startKey, "f6"},
	} {
		if signal, ok := s.Signal(c.run, c.key, c.life); ok {
			t.Errorf("%s %q %q: %+v", c.run, c.key, c.life, signal)
		}
	}
	signal, ok := s.Signal(status("working", "../"+firstID, false, "1"), startKey, "f7")
	if !ok || signal.Terminal != startKey || signal.Event.Session != "" {
		t.Fatalf("a foreign conversation id: %+v %v", signal, ok)
	}
	if entries, _ := os.ReadDir(s.words); len(entries) != 1 {
		t.Fatalf("words kept: %v", entries)
	}
}

// The first run of a life drops the words of lives that stood still for a
// week and keeps the others.
func TestOldWordsAreDropped(t *testing.T) {
	s, _ := testStatusLine(t)
	if err := os.MkdirAll(s.words, 0o700); err != nil {
		t.Fatal(err)
	}
	old, recent := filepath.Join(s.words, "0ld"), filepath.Join(s.words, "11")
	for _, path := range []string{old, recent} {
		if err := os.WriteFile(path, []byte("idle\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	week := time.Now().Add(-wordKeep - time.Hour)
	if err := os.Chtimes(old, week, week); err != nil {
		t.Fatal(err)
	}
	signals(s, "11", status("working", firstID, false, "1"))
	if _, err := os.Stat(old); err != nil {
		t.Fatal("a run of a known life dropped words")
	}
	signals(s, "22", status("idle", firstID, false, "1"))
	if _, err := os.Stat(old); err == nil {
		t.Fatal("the word of a life that stood still for a week stayed")
	}
	if _, err := os.Stat(recent); err != nil {
		t.Fatal("a recent word went")
	}
	info, err := os.Stat(filepath.Join(s.words, "22"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the new word: %v %v", info, err)
	}
}

// The working mark reads the signals: a turn opened, ended or waiting on an
// approval or a question.
func TestTheSignalsDriveTheWorkingMark(t *testing.T) {
	p := &Coder{}
	for name, want := range map[string]coder.TurnSignal{
		"TurnStart": coder.TurnSignalOpen, "Stop": coder.TurnSignalOver, "SessionStart": coder.TurnSignalOver, "Other": coder.TurnSignalNone,
	} {
		if got := p.TurnSignal(coder.HookEvent{Name: name}); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	if got := p.TurnSignal(coder.HookEvent{Name: "Notification", NotificationType: "permission"}); got != coder.TurnSignalWaiting {
		t.Errorf("an approval: %v", got)
	}
	if got := p.TurnSignal(coder.HookEvent{Name: "Notification", NotificationType: "question"}); got != coder.TurnSignalQuestion {
		t.Errorf("a question: %v", got)
	}
	if (&Coder{}).ActivityProfile().WatchScreen {
		t.Error("the screen of an idle agy never rests")
	}
}
