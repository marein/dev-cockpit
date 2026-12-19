package slack

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/chatbot"
)

func twoCoders(apps *fakeApps) {
	apps.mu.Lock()
	apps.coders = []chatbot.Coder{{ID: "claude", Name: "Claude"}, {ID: "codex", Name: "Codex"}}
	apps.mu.Unlock()
}

func madeOn(apps *fakeApps) []string {
	apps.mu.Lock()
	defer apps.mu.Unlock()
	var out []string
	for _, coder := range apps.coderOf {
		out = append(out, coder)
	}
	return out
}

func coderOf(apps *fakeApps, id string) string {
	apps.mu.Lock()
	defer apps.mu.Unlock()
	return apps.coderOf[id]
}

func TestAFirstMessageWaitsForItsCoderThroughARestartAndOneClickStartsIt(t *testing.T) {
	dir := t.TempDir()
	f, apps := newFakeSlack(t), newFakeApps()
	twoCoders(apps)
	s := started(t, dir, f, apps, true)
	ws := f.waitConnected(t)
	eventually(t, "connected", func() bool { return s.Status().State == StateConnected })
	dm(t, ws, testOwner, "fix the build", "1700000000.000100", "", nil)
	var q posted
	eventually(t, "the question", func() bool {
		var ok bool
		q, ok = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, "coder-start-codex") })
		return ok
	})
	if q.Thread != "1700000000.000100" || !strings.Contains(q.Blocks, "coder-start-claude") || !strings.Contains(q.Blocks, chatbot.CoderQuestion) {
		t.Fatalf("the question reads %+v", q)
	}
	dm(t, ws, testOwner, "and the tests", "1700000000.000200", "1700000000.000100", nil)
	eventually(t, "the later message told", func() bool {
		_, ok := f.posted(func(p posted) bool { return strings.HasPrefix(p.Text, "Pick the coder above first") })
		return ok
	})
	if promptCount(apps) != 0 || len(s.Links()) != 0 {
		t.Fatal("a message started an assistant before a coder was picked")
	}

	halt(s)
	again := New(dir, f.root(), apps)
	apps.kick = again.Kick
	again.Start()
	t.Cleanup(func() { halt(again) })
	ws = f.waitConnected(t)
	eventually(t, "connected again", func() bool { return again.Status().State == StateConnected })
	dm(t, ws, testOwner, "fix the build", "1700000000.000100", "", map[string]any{"event_id": "EvAgain"})
	time.Sleep(200 * time.Millisecond)
	posts, _ := f.snapshot()
	if n := strings.Count(strings.Join(texts(posts), "\n"), chatbot.CoderQuestion); n != 1 {
		t.Fatalf("the question stands %d times", n)
	}

	click(t, ws, "U0CLARA", q.Channel, q.TS, q.Thread, "coder-start-codex", "1700000000.000100")
	eventually(t, "Clara told", func() bool { return f.ephemeral("U0CLARA: Only <@" + testOwner + "> can decide.") })
	click(t, ws, testOwner, q.Channel, q.TS, q.Thread, "coder-start-codex", "1700000000.000100")
	click(t, ws, testOwner, q.Channel, q.TS, q.Thread, "coder-start-claude", "1700000000.000100")
	eventually(t, "the assistant", func() bool { return promptCount(apps) == 1 })
	if p := lastPrompt(apps); p.Text != "fix the build" || coderOf(apps, "a1") != "codex" {
		t.Fatalf("the first message went as %+v on %q", p, coderOf(apps, "a1"))
	}
	eventually(t, "the question closed", func() bool {
		u := f.update(q.TS)
		return strings.Contains(u.Blocks, "Runs on Codex.") && !strings.Contains(u.Blocks, "coder-start-")
	})
	eventually(t, "the second click told", func() bool { return f.ephemeral(testOwner + ": This question is no longer open.") })
	time.Sleep(200 * time.Millisecond)
	if promptCount(apps) != 1 || len(again.Links()) != 1 {
		t.Fatalf("%d prompts, links %v", promptCount(apps), again.Links())
	}
	dm(t, ws, testOwner, "go on", "1700000000.000300", "1700000000.000100", nil)
	eventually(t, "the thread goes to its assistant", func() bool { return promptCount(apps) == 2 })
	if p := lastPrompt(apps); p.Text != "go on" || coderOf(apps, "a2") != "" {
		t.Fatalf("the next message went as %+v", p)
	}
}

func TestAFixedCoderAsksNothingUntilItIsGone(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	twoCoders(apps)
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	if err := s.SetCoder("gemini"); err != chatbot.ErrCoder {
		t.Fatalf("a coder that is not installed answered %v", err)
	}
	if err := s.SetCoder("codex"); err != nil || s.Coder() != "codex" {
		t.Fatalf("the coder is %q: %v", s.Coder(), err)
	}
	dm(t, ws, testOwner, "start", "1700000000.000100", "", nil)
	eventually(t, "the assistant", func() bool { return promptCount(apps) == 1 })
	if coderOf(apps, "a1") != "codex" {
		t.Fatalf("it runs on %q", coderOf(apps, "a1"))
	}

	apps.mu.Lock()
	apps.coders = []chatbot.Coder{{ID: "claude", Name: "Claude"}, {ID: "copilot", Name: "Copilot"}}
	apps.mu.Unlock()
	if err := s.SetCoder("codex"); err != nil {
		t.Fatalf("keeping the coder that is gone answered %v", err)
	}
	dm(t, ws, testOwner, "another", "1700000000.000200", "", nil)
	eventually(t, "the question", func() bool {
		_, ok := f.posted(func(p posted) bool {
			return p.Thread == "1700000000.000200" && strings.Contains(p.Blocks, "coder-start-copilot") && !strings.Contains(p.Blocks, "coder-start-codex")
		})
		return ok
	})

	apps.mu.Lock()
	apps.coders = []chatbot.Coder{{ID: "claude", Name: "Claude"}}
	apps.mu.Unlock()
	dm(t, ws, testOwner, "a third", "1700000000.000300", "", nil)
	eventually(t, "the only coder used", func() bool { return promptCount(apps) == 2 })
	apps.mu.Lock()
	made := len(apps.coderOf)
	apps.mu.Unlock()
	if p := lastPrompt(apps); p.Text != "a third" || made != 2 || !slices.Contains(madeOn(apps), "claude") {
		t.Fatalf("the third went as %+v, assistants on %v", p, madeOn(apps))
	}
}

func TestARequestIsApprovedWithACoder(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	twoCoders(apps)
	_, ws, _ := withMembers(t, f, apps)
	mention(t, ws, "U0CLARA", "<@U0BOT> run the tests", "1700000000.000100", "")
	var ask posted
	eventually(t, "Ben asked", func() bool {
		var ok bool
		ask, ok = f.posted(func(p posted) bool {
			return p.Channel == "D0U0BEN" && strings.Contains(p.Blocks, requestApprove+"-codex")
		})
		return ok
	})
	if !strings.Contains(ask.Blocks, "Approve with Claude") || !strings.Contains(ask.Blocks, requestDecline) {
		t.Fatalf("the request reads %s", ask.Blocks)
	}
	click(t, ws, "U0BEN", ask.Channel, ask.TS, "", requestApprove+"-codex", buttonValue(ask))
	eventually(t, "the approved turn", func() bool { return promptCount(apps) == 1 })
	if coderOf(apps, "a1") != "codex" {
		t.Fatalf("the request started an assistant on %q", coderOf(apps, "a1"))
	}
	eventually(t, "Ben sees the coder", func() bool {
		return strings.Contains(f.update(ask.TS).Blocks, "Approved by Ben, sent to a new assistant on Codex.")
	})
}

// A thread that got its assistant while the request waited takes the
// approval there, so the request does not claim a new assistant.
func TestARequestApprovedWithACoderGoesToTheAssistantTheThreadGotMeanwhile(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	twoCoders(apps)
	s, ws, _ := withMembers(t, f, apps)
	mention(t, ws, "U0CLARA", "<@U0BOT> run the tests", "1700000000.000100", "")
	var ask posted
	eventually(t, "Ben asked", func() bool {
		var ok bool
		ask, ok = f.posted(func(p posted) bool {
			return p.Channel == "D0U0BEN" && strings.Contains(p.Blocks, requestApprove+"-codex")
		})
		return ok
	})
	if err := s.SetCoder("claude"); err != nil {
		t.Fatal(err)
	}
	mention(t, ws, "U0ANNA", "<@U0BOT> look at this", "1700000000.000200", "1700000000.000100")
	eventually(t, "Anna's assistant", func() bool { return promptCount(apps) == 1 })
	click(t, ws, "U0BEN", ask.Channel, ask.TS, "", requestApprove+"-codex", buttonValue(ask))
	eventually(t, "the approved turn", func() bool { return promptCount(apps) == 2 })
	eventually(t, "Ben sees where it went", func() bool {
		return strings.Contains(f.update(ask.TS).Blocks, "Approved by Ben, sent to the assistant.")
	})
	if made := madeOn(apps); len(made) != 1 || made[0] != "claude" {
		t.Fatalf("assistants made on %v", made)
	}
}
