package web

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/docker"
	"github.com/marein/dev-cockpit/internal/settings"
	"github.com/marein/dev-cockpit/internal/voice"
)

// The bot forwards a thread the way the page shows it: who speaks, the line
// over a note, a compaction and a pushed answer, how an answer ended, and
// nothing that is still being written or waits in the queue.
func TestTheBotReadsAThreadTheWayThePageShowsIt(t *testing.T) {
	cases := []struct {
		m    assistant.Message
		want chatbot.Message
	}{
		{assistant.Message{ID: "1", Role: assistant.RoleUser, Content: "hi", State: assistant.StateQueued}, chatbot.Message{ID: "1", Kind: chatbot.KindTyped, Text: "hi"}},
		{assistant.Message{ID: "2", Role: assistant.RoleUser, Content: "see", State: assistant.StateComplete, Attachments: []assistant.Attachment{{Name: "shot.png"}}}, chatbot.Message{ID: "2", Kind: chatbot.KindTyped, Text: "see", Files: []chatbot.File{{Name: "shot.png"}}, Settled: true}},
		{assistant.Message{ID: "3", Role: assistant.RoleCockpit, State: assistant.StateComplete, Compact: &assistant.Compaction{Outcome: assistant.CompactApplied}}, chatbot.Message{ID: "3", Kind: chatbot.KindNote, Headline: "Conversation compacted.", Settled: true}},
		{noteOfKind(noteKindDone, "the file is there"), chatbot.Message{ID: "m-done", Kind: chatbot.KindNote, Headline: "JOB: done", Text: "the file is there", Settled: true}},
		{noteOfKind(noteKindEvent, "an answer"), chatbot.Message{ID: "m-event", Kind: chatbot.KindAnswer, Headline: "nightly", Text: "an answer", Settled: true}},
		{assistant.Message{ID: "4", Role: assistant.RoleAssistant, Content: "half", State: assistant.StateCancelled, Error: "You stopped this answer."}, chatbot.Message{ID: "4", Kind: chatbot.KindAnswer, Text: "half", Ending: "You stopped this answer.", Settled: true}},
		{assistant.Message{ID: "5", Role: assistant.RoleAssistant, Content: "wri", State: assistant.StateStreaming}, chatbot.Message{ID: "5", Kind: chatbot.KindAnswer, Text: "wri"}},
		{assistant.Message{ID: "6", Role: assistant.RoleUser, Content: "from Slack", State: assistant.StateComplete, From: &assistant.From{Source: assistant.FromSlack}}, chatbot.Message{ID: "6", Kind: chatbot.KindTyped, Text: "from Slack", Settled: true, Source: "Slack"}},
	}
	for _, c := range cases {
		got := chatMessage(c.m)
		got.At = time.Time{}
		if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", c.want) {
			t.Errorf("%s reads %+v, want %+v", c.m.ID, got, c.want)
		}
	}
}

// The bot keeps the picks it hears in the draft the page keeps them in, as
// the page's fields would, tells the other devices, and reads the questions
// back the way the page's card stands: the draft while open, the picks sent
// once answered.
func TestTheBotKeepsPicksTheWayThePageDoes(t *testing.T) {
	s, created := choicesOwner(t)
	events, cancel := s.bus.Subscribe()
	defer cancel()
	bot := chatAssistants{s: s, source: assistant.FromSlack}
	thread, _ := bot.Read(created.ID)
	ask := thread.Messages[0].Ask
	if ask == nil || ask.Fence != 0 || ask.Answered || ask.Passed || len(ask.Questions) != 2 || ask.Questions[1].Text != "Deploy now?" ||
		fmt.Sprint(ask.Picks) != "[{[1] } {[] half an answer of the owner}]" {
		t.Fatalf("the questions read %+v", ask)
	}
	if err := bot.Keep(created.ID, "a1", []chatbot.Pick{{Options: []int{0}}, {Text: "Friday"}}); err != nil {
		t.Fatal(err)
	}
	draft, _ := s.assistants.Draft(created.ID)
	if got := draft.Answers["a1"]; len(got) != 2 || got[0].Option != 0 || got[1].Option != -1 || got[1].Text != "Friday" {
		t.Fatalf("the draft holds %+v", got)
	}
	if ev := <-events; ev.Type != "draft" {
		t.Fatalf("the other devices heard %q", ev.Type)
	}
	if err := bot.Keep(created.ID, "a1", []chatbot.Pick{{Options: []int{0, 1}}}); err == nil {
		t.Fatal("two picks on a question that takes one were kept")
	}
	reply := assistant.Message{ID: "u1", Role: assistant.RoleUser, State: assistant.StateComplete, Answers: &assistant.Answers{Message: "a1", Picks: []assistant.Pick{{Option: 1}, {Option: -1, Text: "later"}}}}
	if got := chatAsk(append(choicesThread(), reply), 0, assistant.Choices{Questions: []assistant.Question{{Text: "a"}, {Text: "b"}}}, nil); !got.Answered || fmt.Sprint(got.Picks) != "[{[1] } {[] later}]" {
		t.Fatalf("an answered block reads %+v", got)
	}
	if got := chatMessage(reply); got.Answers != "a1" || got.Kind != chatbot.KindTyped {
		t.Fatalf("the answer reads %+v", got)
	}
}

// chatRows is what a chat bot shows of the one approval that waits.
func chatRows(t *testing.T, s *Server) []chatbot.Row {
	t.Helper()
	waiting := s.ChatAssistants(assistant.FromSlack).Approvals()
	if len(waiting) != 1 {
		t.Fatalf("%d approvals wait", len(waiting))
	}
	return waiting[0].Rows
}

// A voice message is heard only while speech to text is on, a server
// without its engine reads as off, and the transcript keeps its mark on the
// way to the assistant.
func TestTheBotHearsAVoiceMessageOnlyWhileSpeechToTextIsOn(t *testing.T) {
	s, _ := choicesOwner(t)
	bot := chatAssistants{s: s, source: assistant.FromTelegram}
	if _, err := bot.Hear(context.Background(), []byte("OggS")); err != errChatVoiceOff {
		t.Fatalf("speech to text off heard %v", err)
	}
	if from := bot.from(chatbot.From{Place: "a direct message", Name: "Markus", Voice: true}); !from.Voice || from.Source != assistant.FromTelegram {
		t.Fatalf("the transcript lost its mark: %+v", from)
	}
}

// A voice message that comes in before the docker cache's first reading, as
// one that waited through a restart does, goes to the engine once the daemon
// answers. Speech to text switched off says so at once.
func TestTheBotHearsAVoiceMessageThatCameBeforeTheDockerCache(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	s, _ := choicesOwner(t)
	stateDir := t.TempDir()
	s.cfg.MaxRequestBodySize = 2 << 20
	s.settings = settings.New(filepath.Join(stateDir, "settings.json"))
	s.voice = voice.New(stateDir, func() string { return "" }, s.settings.Get, nil)
	s.docker = docker.NewService(stateDir, func() string { return "" })
	bot := chatAssistants{s: s, source: assistant.FromTelegram}
	time.AfterFunc(50*time.Millisecond, func() { s.docker.SetStateForTest(docker.State{Available: true, Host: "tcp://fake:1"}) })
	if _, err := bot.Hear(context.Background(), []byte("OggS")); err != errChatVoiceLost {
		t.Fatalf("a voice message before the first reading heard %v, want the engine tried", err)
	}
	s.settings.Set(voiceSTTKey, "off")
	s.docker = docker.NewService(stateDir, func() string { return "" })
	start := time.Now()
	if _, err := bot.Hear(context.Background(), []byte("OggS")); err != errChatVoiceOff || time.Since(start) > time.Second {
		t.Fatalf("speech to text switched off heard %v after %s", err, time.Since(start))
	}
}

func TestChatFilesResolveToOneWorkspaceFile(t *testing.T) {
	s, id, _, rejected := workspaceLinkServer(t)
	bot := chatAssistants{s: s}
	const name = "assistant-files/proof.txt"
	abs := s.workspace.Dir(id) + "/" + name
	if err := os.Symlink(name, s.workspace.Dir(id)+"/copy"); err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(abs)
	if err != nil {
		t.Fatal(err)
	}
	for _, dest := range []string{name, "./" + name, abs, "copy"} {
		if file, err := bot.File(id, dest); err != nil || file != want {
			t.Errorf("file %q = %q, %v", dest, file, err)
		}
	}
	for _, dest := range append(rejected, "assistant-files/../shot.png", "CLAUDE.md", "AGENTS.md", "cockpit", "away.txt") {
		if file, err := bot.File(id, dest); err == nil || file != "" {
			t.Errorf("forwarded %q as %q", dest, file)
		}
	}
}
