package telegram

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/chatbot"
)

// fakeApps is the assistants side: each New makes one, every message is
// written as the adapter would hand it over. It keeps the files a message
// brought, the picks and answers of questions, the approvals that wait and
// how each was decided, and hears a voice message as heard says.
type fakeApps struct {
	mu        sync.Mutex
	threads   map[string]*chatbot.Thread
	stamps    map[string]int
	prompts   map[string][]chatbot.Prompt
	files     map[string]string
	workspace *assistant.Workspace
	made      int
	next      int
	kick      func()
	waiting   []chatbot.Approval
	decided   []string
	// heard is what a voice message says, deaf the sentence it cannot be
	// heard with, clips what was heard.
	heard string
	deaf  string
	clips []string
	// coders are the coders installed, one unless a test says more, and
	// coderOf the coder each assistant was made on.
	coders  []chatbot.Coder
	coderOf map[string]string
	// starting holds New back until it hands over how the start ends.
	starting chan error
	// listening holds Hear back until it closes.
	listening chan struct{}
}

func newFakeApps() *fakeApps {
	return &fakeApps{threads: map[string]*chatbot.Thread{}, stamps: map[string]int{}, prompts: map[string][]chatbot.Prompt{}, files: map[string]string{},
		coders: []chatbot.Coder{{ID: "claude", Name: "Claude"}}, coderOf: map[string]string{}}
}

func (a *fakeApps) New(coder string) (string, error) {
	a.mu.Lock()
	a.made++
	id := fmt.Sprintf("a%d", a.made)
	a.threads[id] = &chatbot.Thread{}
	a.coderOf[id] = coder
	starting := a.starting
	a.mu.Unlock()
	if starting == nil {
		return id, nil
	}
	return id, <-starting
}

// holdStart lets every start wait until end says how it ends.
func (a *fakeApps) holdStart(t *testing.T) (end func(error)) {
	starting := make(chan error, 1)
	a.mu.Lock()
	a.starting = starting
	a.mu.Unlock()
	end = func(err error) {
		select {
		case starting <- err:
		default:
		}
	}
	t.Cleanup(func() { end(nil) })
	return end
}

// holdHearing lets the next voice message be heard as words once end is called.
func (a *fakeApps) holdHearing(t *testing.T, words string) (end func()) {
	listening := make(chan struct{})
	a.mu.Lock()
	a.heard, a.listening = words, listening
	a.mu.Unlock()
	end = sync.OnceFunc(func() { close(listening) })
	t.Cleanup(end)
	return end
}

func (a *fakeApps) clipCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.clips)
}

func (a *fakeApps) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.threads)
}

func (a *fakeApps) Coders() []chatbot.Coder {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.coders)
}

func (a *fakeApps) Attach(id, name string, size int64, src io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(src, 1<<20))
	if err != nil {
		return "", err
	}
	if size > 1<<10 {
		return "", errors.New("That file is too large.")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.files[id+"/"+name] = string(data)
	return name, nil
}

func (a *fakeApps) Send(id string, p chatbot.Prompt) (string, error) {
	a.mu.Lock()
	a.prompts[id] = append(a.prompts[id], p)
	a.mu.Unlock()
	return a.write(id, chatbot.Message{Kind: chatbot.KindTyped, Text: p.Text, Files: attached(p.Files), Settled: true}, true)
}

func (a *fakeApps) Hear(_ context.Context, clip []byte) (string, error) {
	a.mu.Lock()
	a.clips = append(a.clips, string(clip))
	listening := a.listening
	a.mu.Unlock()
	if listening != nil {
		<-listening
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.deaf != "" {
		return "", errors.New(a.deaf)
	}
	return a.heard, nil
}

func (a *fakeApps) write(id string, m chatbot.Message, working bool) (string, error) {
	a.mu.Lock()
	th, ok := a.threads[id]
	if !ok {
		a.mu.Unlock()
		return "", errors.New("gone")
	}
	a.next++
	m.ID, m.At = fmt.Sprintf("m%d", a.next), time.Now()
	th.Messages = append(th.Messages, m)
	th.Working = working
	a.stamps[id]++
	kick := a.kick
	a.mu.Unlock()
	if kick != nil {
		kick()
	}
	return m.ID, nil
}

func (a *fakeApps) answer(id, text string) {
	_, _ = a.write(id, chatbot.Message{Kind: chatbot.KindAnswer, Text: text, Settled: true}, false)
}

// ask writes an answer that asks the questions, and answers its id.
func (a *fakeApps) ask(id string, questions ...chatbot.Question) string {
	message, _ := a.write(id, chatbot.Message{Kind: chatbot.KindAnswer, Text: "Which one?", Settled: true, Ask: &chatbot.Ask{Fence: 0, Questions: questions}}, false)
	return message
}

// attached are files of a message, by the names the page stored them under.
func attached(names []string) []chatbot.File {
	var out []chatbot.File
	for _, name := range names {
		out = append(out, chatbot.File{Name: name, Path: "user-upload/" + name})
	}
	return out
}

const fileAssistant = "11111111-1111-4111-8111-111111111111"

func (a *fakeApps) fileDir(t *testing.T) string {
	t.Helper()
	_, workspace, err := assistant.New(t.TempDir(), nil, assistant.Cockpit{})
	if err != nil {
		t.Fatal(err)
	}
	a.workspace = workspace
	return workspace.Dir(fileAssistant)
}

func (a *fakeApps) File(_, link string) (string, error) {
	_, real, ok := a.workspace.Files(fileAssistant).Link(link)
	if !ok {
		return "", errors.New("no file")
	}
	return real, nil
}

func (a *fakeApps) Read(id string) (chatbot.Thread, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	th, ok := a.threads[id]
	if !ok {
		return chatbot.Thread{}, false
	}
	messages := slices.Clone(th.Messages)
	for i, m := range messages {
		if m.Kind == chatbot.KindAnswer && a.workspace != nil {
			messages[i].Text = a.workspace.Files(fileAssistant).LinkSpaces(m.Text)
		}
	}
	return chatbot.Thread{Working: th.Working, Messages: messages}, true
}

func (a *fakeApps) Title(id string) string { return "Title " + id }

func (a *fakeApps) Stamps() map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[string]string{}
	for id := range a.threads {
		out[id] = fmt.Sprint(a.stamps[id])
	}
	return out
}

// Keep stores picks on the questions of message, the way a draft holds
// them.
func (a *fakeApps) Keep(id, message string, picks []chatbot.Pick) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	m := a.asking(id, message)
	switch {
	case m == nil:
		return errors.New("That answer asks nothing.")
	case m.Ask.Answered || m.Ask.Passed:
		return errors.New("These questions are already answered.")
	}
	ask := *m.Ask
	ask.Picks = picks
	m.Ask = &ask
	a.stamps[id]++
	return nil
}

// Answer sends the picks as a member's message answering message.
func (a *fakeApps) Answer(id, message string, picks []chatbot.Pick, from chatbot.From) (string, error) {
	a.mu.Lock()
	m := a.asking(id, message)
	if m == nil {
		a.mu.Unlock()
		return "", errors.New("That answer asks nothing.")
	}
	ask := *m.Ask
	ask.Picks, ask.Answered = picks, true
	m.Ask = &ask
	a.prompts[id] = append(a.prompts[id], chatbot.Prompt{Text: "the answers", From: from})
	a.mu.Unlock()
	return a.write(id, chatbot.Message{Kind: chatbot.KindTyped, Text: "the answers", Answers: message, Settled: true}, true)
}

// asking is the answer message of id that asks questions. The caller holds
// mu.
func (a *fakeApps) asking(id, message string) *chatbot.Message {
	th, ok := a.threads[id]
	if !ok {
		return nil
	}
	for i := range th.Messages {
		if m := &th.Messages[i]; m.ID == message && m.Ask != nil {
			return m
		}
	}
	return nil
}

func (a *fakeApps) Approvals() []chatbot.Approval {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]chatbot.Approval(nil), a.waiting...)
}

func (a *fakeApps) Decide(id, approval string, approve bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	i := slices.IndexFunc(a.waiting, func(w chatbot.Approval) bool { return w.ID == approval && w.Assistant == id })
	if i < 0 {
		return errors.New("This approval is no longer open.")
	}
	a.waiting = slices.Delete(a.waiting, i, i+1)
	a.decided = append(a.decided, fmt.Sprintf("%s %t", approval, approve))
	return nil
}

// started are the assistants made, in order.
func (a *fakeApps) started() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []string
	for i := 1; i <= a.made; i++ {
		if _, ok := a.threads[fmt.Sprintf("a%d", i)]; ok {
			out = append(out, fmt.Sprintf("a%d", i))
		}
	}
	return out
}

func (a *fakeApps) said(id string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []string
	for _, p := range a.prompts[id] {
		out = append(out, p.Text)
	}
	return out
}

// prompt is the nth message an assistant got.
func (a *fakeApps) prompt(id string, n int) chatbot.Prompt {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.prompts[id][n]
}

func (a *fakeApps) remove(id string) {
	a.mu.Lock()
	delete(a.threads, id)
	delete(a.stamps, id)
	kick := a.kick
	a.mu.Unlock()
	kick()
}
