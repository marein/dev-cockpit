package slack

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

// withMembers is a bot whose owner invited Anna and Ben.
func withMembers(t *testing.T, f *fakeSlack, apps *fakeApps) (*Service, *websocket.Conn, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "slack"), 0o700); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(owner{member: member{User: testOwner, Team: testTeam},
		Invited: []member{{User: "U0ANNA", Team: testTeam}, {User: "U0BEN", Team: testTeam}}})
	if err := os.WriteFile(filepath.Join(dir, "slack", "owner.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	s := started(t, dir, f, apps, false)
	ws := f.waitConnected(t)
	eventually(t, "connected", func() bool { return s.Status().State == StateConnected })
	return s, ws, dir
}

func buttonValue(p posted) string {
	var blocks []map[string]any
	_ = json.Unmarshal([]byte(p.Blocks), &blocks)
	for _, b := range blocks {
		if b["type"] == "actions" {
			return b["elements"].([]any)[0].(map[string]any)["value"].(string)
		}
	}
	return ""
}

func TestOnlyAMembersEqualsActLikeTheOwner(t *testing.T) {
	o := owner{member: member{User: testOwner, Team: testTeam}, Invited: []member{{User: "U0ANNA", Team: testTeam}, {User: "U0OLD", Team: "T0ELSE"}}}
	for _, c := range []struct {
		user, team string
		want       bool
	}{
		{testOwner, testTeam, true}, {"U0ANNA", testTeam, true}, {"U0ANNA", "", true}, {"U0CLARA", testTeam, false},
		{"U0ANNA", "T0ELSE", false}, {"U0OLD", "T0ELSE", false}, {"U0OLD", testTeam, false}, {"", testTeam, false},
	} {
		if _, got := o.may(c.user, c.team); got != c.want {
			t.Errorf("%s in %q may act: %t", c.user, c.team, got)
		}
	}
	if got := o.members(testTeam); len(got) != 2 || got[1].User != "U0ANNA" {
		t.Fatalf("members %+v", got)
	}
	if (owner{}).members(testTeam) != nil || o.members("T0ELSE") != nil {
		t.Fatal("a bot without an owner there has members")
	}
}

func TestAMemberActsLikeTheOwnerInTheirOwnThread(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s, ws, _ := withMembers(t, f, apps)
	dm(t, ws, "U0ANNA", "fix the build", "1700000000.000100", "", nil)
	eventually(t, "Anna's turn", func() bool { return promptCount(apps) == 1 })
	if p := lastPrompt(apps); p.Text != "fix the build" || p.From != (From{Place: "a direct message", Name: "Anna"}) || len(p.Others) != 0 {
		t.Fatalf("Anna's prompt %+v", p)
	}
	apps.answer("a1", "Done.")
	eventually(t, "the answer in Anna's thread", func() bool {
		_, ok := f.posted(func(p posted) bool {
			return p.Channel == "D0U0ANNA" && p.Thread == "1700000000.000100" && p.Text == "Done."
		})
		return ok
	})
	if links := s.Links(); !strings.Contains(links["a1"], "D0U0ANNA") {
		t.Fatalf("links %v", links)
	}

	mention(t, ws, "U0BEN", "<@U0BOT> look at it", "1700000000.000200", "")
	eventually(t, "Ben's turn", func() bool { return promptCount(apps) == 2 })
	if p := lastPrompt(apps); p.From != (From{Place: "#general", Name: "Ben"}) || p.Text != "look at it" {
		t.Fatalf("Ben's prompt %+v", p)
	}
	f.mu.Lock()
	f.replies = []map[string]any{{"user": "U0BEN", "text": "said before", "ts": "1700000000.000250"}, {"user": "U0CLARA", "text": "me too", "ts": "1700000000.000260"}}
	f.mu.Unlock()
	mention(t, ws, "U0ANNA", "<@U0BOT> go on", "1700000000.000300", "1700000000.000200")
	eventually(t, "Anna's turn in Ben's thread", func() bool { return promptCount(apps) == 3 })
	if p := lastPrompt(apps); p.From != (From{Place: "#general", Name: "Anna"}) || len(p.Others) != 2 || !p.Others[0].Member || p.Others[1].Member {
		t.Fatalf("the thread reads %+v", p)
	}

	ask := &Ask{Questions: []Question{{Text: "Go?", Options: []string{"yes", "no"}}}, Picks: []Pick{{}}}
	id, _ := apps.write("a1", Message{Kind: KindAnswer, Text: "```ask\nGo?\n- yes\n- no\n```", Ask: ask, Settled: true}, false)
	var q posted
	eventually(t, "the questions in Anna's thread", func() bool {
		var ok bool
		q, ok = f.posted(func(p posted) bool { return p.Channel == "D0U0ANNA" && strings.Contains(p.Blocks, "ask-pick-0-0") })
		return ok
	})
	click(t, ws, "U0CLARA", q.Channel, q.TS, q.Thread, "ask-pick-0-0", id)
	eventually(t, "Clara told", func() bool {
		return f.ephemeral("U0CLARA: Only <@" + testOwner + "> and the people they invited can decide.")
	})
	click(t, ws, "U0ANNA", q.Channel, q.TS, q.Thread, "ask-pick-0-0", id)
	click(t, ws, "U0ANNA", q.Channel, q.TS, q.Thread, "ask-send", id)
	eventually(t, "Anna's answers sent", func() bool {
		apps.mu.Lock()
		defer apps.mu.Unlock()
		return len(apps.sends) > 0 && apps.sends[len(apps.sends)-1] == "a1:answers from Anna in a direct message"
	})

	apps.mu.Lock()
	apps.waiting = []Approval{{ID: "ap1", Assistant: "a1", What: "Delete the assistant x"}}
	apps.stamps["a1"]++
	apps.mu.Unlock()
	s.Kick()
	var approval posted
	eventually(t, "the approval in Anna's thread", func() bool {
		var ok bool
		approval, ok = f.posted(func(p posted) bool { return p.Channel == "D0U0ANNA" && strings.Contains(p.Blocks, approvalApprove) })
		return ok
	})
	click(t, ws, "U0ANNA", approval.Channel, approval.TS, approval.Thread, approvalApprove, "ap1")
	eventually(t, "Anna approved", func() bool {
		apps.mu.Lock()
		defer apps.mu.Unlock()
		return len(apps.decided) == 1 && apps.decided[0] == "ap1 true"
	})
}

func TestARequestReachesEveryMemberAndTheFirstDecisionWins(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	_, ws, _ := withMembers(t, f, apps)
	mention(t, ws, "U0CLARA", "<@U0BOT> run the tests", "1700000000.000100", "")
	asks := map[string]posted{}
	eventually(t, "a request to each member", func() bool {
		for _, user := range []string{testOwner, "U0ANNA", "U0BEN"} {
			if p, ok := f.posted(func(p posted) bool { return p.Channel == "D0"+user && strings.Contains(p.Blocks, requestApprove) }); ok {
				asks[user] = p
			}
		}
		return len(asks) == 3
	})
	if promptCount(apps) != 0 {
		t.Fatal("a request started a turn")
	}
	ben := asks["U0BEN"]
	click(t, ws, "U0BEN", ben.Channel, ben.TS, "", requestApprove, buttonValue(ben))
	eventually(t, "the approved turn", func() bool { return promptCount(apps) == 1 })
	if p := lastPrompt(apps); p.From != (From{Place: "#general", Name: "Ben"}) || len(p.Others) != 1 || p.Others[0].Name != "Clara" || p.Others[0].Member {
		t.Fatalf("the approved turn got %+v", p)
	}
	for user, p := range asks {
		eventually(t, user+" sees who decided", func() bool {
			u := f.update(p.TS)
			return strings.Contains(u.Blocks, "Approved by Ben, sent to the assistant.") && !strings.Contains(u.Blocks, requestApprove)
		})
	}
	owner := asks[testOwner]
	click(t, ws, testOwner, owner.Channel, owner.TS, "", requestDecline, buttonValue(owner))
	eventually(t, "the owner told", func() bool { return f.ephemeral(testOwner + ": This request is already decided.") })
	time.Sleep(200 * time.Millisecond)
	if promptCount(apps) != 1 {
		t.Fatal("a second decision acted")
	}
}

func TestARemovalActsAtOnce(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s, ws, _ := withMembers(t, f, apps)
	dm(t, ws, "U0ANNA", "start", "1700000000.000100", "", nil)
	eventually(t, "Anna's thread", func() bool { return len(s.Links()) == 1 })
	ask := &Ask{Questions: []Question{{Text: "Go?", Options: []string{"yes", "no"}}}, Picks: []Pick{{}}}
	id, _ := apps.write("a1", Message{Kind: KindAnswer, Text: "```ask\nGo?\n- yes\n- no\n```", Ask: ask, Settled: true}, false)
	var q posted
	eventually(t, "the questions", func() bool {
		var ok bool
		q, ok = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, "ask-pick-0-0") })
		return ok
	})
	mention(t, ws, "U0CLARA", "<@U0BOT> hi", "1700000000.000200", "")
	var request posted
	eventually(t, "Anna asked about Clara", func() bool {
		var ok bool
		request, ok = f.posted(func(p posted) bool { return p.Channel == "D0U0ANNA" && strings.Contains(p.Blocks, requestApprove) })
		return ok
	})

	if err := s.Remove("U0ANNA"); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove("U0ANNA"); err != ErrNotInvited {
		t.Fatalf("a second removal answered %v", err)
	}
	if got := s.Invited(); len(got) != 1 || got[0].User != "U0BEN" {
		t.Fatalf("invited %+v", got)
	}
	eventually(t, "the questions closed and the thread cut", func() bool {
		return strings.Contains(f.update(q.TS).Blocks, "Not answered.") && len(s.Links()) == 0
	})
	click(t, ws, "U0ANNA", q.Channel, q.TS, q.Thread, "ask-pick-0-0", id)
	click(t, ws, "U0ANNA", request.Channel, request.TS, "", requestApprove, buttonValue(request))
	eventually(t, "Anna told twice", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		n := 0
		for _, p := range f.ephemerals {
			if p.Text == "U0ANNA: Only <@"+testOwner+"> and the people they invited can decide." {
				n++
			}
		}
		return n == 2
	})
	apps.answer("a1", "after the removal")
	dm(t, ws, "U0ANNA", "go on", "1700000000.000300", "1700000000.000100", nil)
	eventually(t, "Anna's message asks Ben", func() bool {
		_, ok := f.posted(func(p posted) bool { return p.Channel == "D0U0BEN" && strings.Contains(p.Blocks, "go on") })
		return ok
	})
	time.Sleep(200 * time.Millisecond)
	if promptCount(apps) != 1 {
		t.Fatalf("%d turns", promptCount(apps))
	}
	if _, ok := f.posted(func(p posted) bool { return p.Text == "after the removal" }); ok {
		t.Fatal("the assistant still posts to Anna")
	}

	dm(t, ws, "U0BEN", "hello", "1700000000.000400", "", nil)
	eventually(t, "Ben's thread", func() bool { return len(s.Links()) == 1 })
	if err := s.Unbind(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Ben's thread cut by the unbind", func() bool { return len(s.Links()) == 0 })
}
