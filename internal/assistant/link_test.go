package assistant

import (
	"strings"
	"testing"
)

func throughLink(link string) *From { return &From{Source: FromLink, Author: "Anna", Link: link} }

// Two links of one name: each takes back only what came through it, while it
// waits, and nothing of the owner's.
func TestALinkTakesBackOnlyItsOwnWaitingMessages(t *testing.T) {
	runner := &fakeRunner{events: []Event{{Kind: EventDelta, Text: "ok"}}, block: make(chan struct{})}
	svc, _, _ := newTestService(t, runner)
	created, _ := svc.create("claude")
	send := func(from *From) string {
		run, err := svc.SendFrom(created.ID, "hi", nil, nil, from)
		if err != nil {
			t.Fatal(err)
		}
		return run.UserMessageID
	}
	went, owners, others, own := send(throughLink("one")), send(nil), send(throughLink("two")), send(throughLink("one"))
	const foreign = "You can only take back your own messages."
	for what, tc := range map[string]struct{ link, id, want string }{
		"the owner's":              {"one", owners, foreign},
		"another link's":           {"one", others, foreign},
		"the owner's with no link": {"", owners, foreign},
		"one that went out":        {"one", went, "This message already went out."},
		"one that is not there":    {"one", "nope", "Message not found."},
	} {
		if err := svc.DiscardOf(tc.link, created.ID, tc.id); err == nil || err.Error() != tc.want {
			t.Fatalf("%s = %v, want %q", what, err, tc.want)
		}
	}
	if err := svc.DiscardOf("one", created.ID, own); err != nil {
		t.Fatal(err)
	}
	thread, _ := svc.Get(created.ID)
	if waiting := queuedMessages(thread); len(waiting) != 2 || waiting[0].ID != owners || waiting[1].ID != others {
		t.Fatalf("still waiting: %+v", waiting)
	}
	close(runner.block)
	waitIdle(t, svc, created.ID)
}

// A link stops the answer to its own messages alone: not one that answers the
// owner or another link beside it, not a compaction, not an answer that is
// over. The stop names the guest and lets the queue go.
func TestALinkStopsOnlyTheAnswerToItsOwnMessages(t *testing.T) {
	gate := make(chan struct{})
	runner := &fakeRunner{events: []Event{{Kind: EventDelta, Text: "half"}}, hold: func(TurnRequest) chan struct{} { return gate }}
	svc, _, _ := newTestService(t, runner)
	created, _ := svc.create("claude")
	send := func(from *From) string {
		t.Helper()
		run, err := svc.SendFrom(created.ID, "hi", nil, nil, from)
		if err != nil {
			t.Fatal(err)
		}
		return run.MessageID
	}
	const foreign = "You can only stop an answer to your own messages."
	const over = "This answer is no longer being written."
	refused := func(link, id, want string) {
		t.Helper()
		if err := svc.CancelOf(link, "Anna", created.ID, id); err == nil || err.Error() != want {
			t.Fatalf("link %q stopping %s = %v, want %q", link, id, err, want)
		}
	}
	stoppable := func(one, two string) {
		t.Helper()
		if a, b := svc.StoppableBy("one", created.ID), svc.StoppableBy("two", created.ID); a != one || b != two || svc.StoppableBy("", created.ID) != "" {
			t.Fatalf("stoppable by one %q and two %q, want %q and %q", a, b, one, two)
		}
	}
	running := func() string {
		t.Helper()
		id := ""
		waitFor(t, "the next answer", func() bool {
			thread, _ := svc.Get(created.ID)
			last, _ := thread.Last()
			id = last.ID
			return last.State == StateStreaming
		})
		return id
	}
	stoppable("", "")
	first := send(throughLink("one"))
	send(throughLink("one"))
	send(nil)
	stoppable(first, "")
	refused("two", first, foreign)
	refused("", first, foreign)
	refused("one", "nope", over)
	if err := svc.CancelOf("one", "Anna\nB", created.ID, first); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the queue to go", func() bool { return len(runner.turns()) == 2 })
	mixed := running()
	stoppable("", "")
	refused("one", first, over)
	refused("one", mixed, foreign)
	if err := svc.Cancel(created.ID); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, svc, created.ID)
	thread, _ := svc.Get(created.ID)
	at := func(id string) Message {
		for _, m := range thread.Messages {
			if m.ID == id {
				return m
			}
		}
		return Message{}
	}
	if a, b := at(first), at(mixed); a.State != StateCancelled || a.Error != "Anna B stopped this answer." || b.Error != "You stopped this answer." {
		t.Fatalf("the stops read %q and %q", a.Error, b.Error)
	}

	answers := func(hold func(TurnRequest) chan struct{}) {
		runner.mu.Lock()
		runner.exists, runner.hold = true, hold
		runner.mu.Unlock()
	}
	answers(nil)
	send(nil)
	waitIdle(t, svc, created.ID)
	answers(func(TurnRequest) chan struct{} { return gate })
	compaction, err := svc.Compact(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	stoppable("", "")
	refused("one", compaction.MessageID, "You can only stop a compaction you started.")
	send(throughLink("two"))
	close(gate)
	waitIdle(t, svc, created.ID)

	held := make(chan struct{})
	defer close(held)
	answers(func(TurnRequest) chan struct{} { return held })
	theirs, err := svc.CompactOf("one", created.ID)
	if err != nil {
		t.Fatal(err)
	}
	stoppable(theirs.MessageID, "")
	refused("two", theirs.MessageID, "You can only stop a compaction you started.")
	if err := svc.CancelOf("one", "Anna\nB", created.ID, theirs.MessageID); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, svc, created.ID)
	thread, _ = svc.Get(created.ID)
	if m := at(theirs.MessageID); m.State != StateCancelled || m.Compact == nil || m.Compact.StoppedBy != "Anna B" {
		t.Fatalf("the stopped compaction is %+v", m)
	}
}

// A guest who quotes sends the author of what they quote as the thread holds
// it, and the owner's draft stays.
func TestAQuotingGuestLeavesTheDraft(t *testing.T) {
	runner := &fakeRunner{events: []Event{{Kind: EventDelta, Text: "the answer"}}}
	svc, _, _ := newTestService(t, runner)
	created, _ := svc.create("claude")
	first, err := svc.SendFrom(created.ID, "hi", nil, nil, throughLink("one"))
	if err != nil {
		t.Fatal(err)
	}
	waitIdle(t, svc, created.ID)
	if _, _, err := svc.SaveDraftWithQuotes(created.ID, "half", nil, []MessageQuote{{MessageID: first.MessageID, Text: "the"}}); err != nil {
		t.Fatal(err)
	}
	quotes := []MessageQuote{{MessageID: first.UserMessageID, Author: "Markus", Text: "hi", Comment: "I meant hello"}, {MessageID: first.MessageID, Text: "answer"}}
	if _, err := svc.SendFrom(created.ID, "", nil, quotes, throughLink("two")); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, svc, created.ID)
	prompt := runner.turns()[1].Prompt
	if !strings.HasPrefix(prompt, `From a shared link, by "Anna", who speaks as the user.`) || !strings.Contains(prompt, "Quoted from Anna:\n> hi\n\nI meant hello") || !strings.Contains(prompt, "Quoted from your earlier answer:\n> answer") {
		t.Fatalf("the prompt reads %q", prompt)
	}
	if draft, _ := svc.Draft(created.ID); draft.Text != "half" || len(draft.Quotes) != 1 {
		t.Fatalf("the draft is %+v", draft)
	}
}
