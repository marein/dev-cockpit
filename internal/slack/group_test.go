package slack

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/chatbot"
)

func TestAnOwnersMentionAtTheTopOfAGroupDMBringsWhatWasSaidThereOnce(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	eventually(t, "connected", func() bool { return s.Status().State == StateConnected })
	if st := s.Status(); st.Lacks != "" {
		t.Fatalf("a full token lacks %q", st.Lacks)
	}
	f.mu.Lock()
	f.history = []map[string]any{
		{"ts": "1700000000.000100", "user": "U0ANNA", "text": "we should switch to OAuth"},
		{"ts": "1700000000.000200", "user": testOwner, "text": "agreed, plan B"},
		{"ts": "1700000000.000250", "subtype": "channel_join", "user": "U0ANNA", "text": "joined"},
	}
	f.mu.Unlock()

	inGroup(t, ws, "message", testOwner, "just chatting", "1700000000.000250", "")
	inGroup(t, ws, "message", testOwner, "<@U0BOT> do it like above", "1700000000.000300", "")
	inGroup(t, ws, "app_mention", testOwner, "<@U0BOT> do it like above", "1700000000.000300", "")
	eventually(t, "a turn", func() bool { return promptCount(apps) == 1 })
	time.Sleep(300 * time.Millisecond)
	p := lastPrompt(apps)
	if promptCount(apps) != 1 || p.Text != "do it like above" || p.Where != "Slack group DM" || p.From.Place != "a group DM" || len(p.Others) != 2 || p.Others[0].Text != "we should switch to OAuth" || !p.Others[1].Member {
		t.Fatalf("%d turns, the prompt is %+v", promptCount(apps), p)
	}
	apps.answer("a1", "On it.")
	eventually(t, "the answer in the group DM's thread", func() bool {
		_, ok := f.posted(func(p posted) bool {
			return p.Channel == testGroup && p.Thread == "1700000000.000300" && p.Text == "On it."
		})
		return ok
	})
	if links := s.Links(); links["a1"] != "https://acme.slack.com/archives/G0GROUP/p1700000000000300" {
		t.Fatalf("links %v", links)
	}

	inGroup(t, ws, "message", testOwner, "<@U0BOT> and the tests", "1700000000.000350", "1700000000.000300")
	eventually(t, "the reply in the thread", func() bool { return promptCount(apps) == 2 })
	if p := lastPrompt(apps); p.Text != "and the tests" || p.Where != "Slack thread" {
		t.Fatalf("the reply's prompt is %+v", p)
	}

	f.mu.Lock()
	f.history = append(f.history,
		map[string]any{"ts": "1700000000.000300", "user": testOwner, "text": "<@U0BOT> do it like above"},
		map[string]any{"ts": "1700000000.000400", "user": "U0ANNA", "text": "now the logout"},
	)
	f.mu.Unlock()
	inGroup(t, ws, "message", testOwner, "<@U0BOT> that one", "1700000000.000500", "")
	eventually(t, "the second top mention", func() bool { return promptCount(apps) == 3 })
	p = lastPrompt(apps)
	apps.mu.Lock()
	starts := len(apps.starts)
	apps.mu.Unlock()
	if starts != 2 || len(p.Others) != 1 || p.Others[0].Text != "now the logout" {
		t.Fatalf("%d assistants, the second top mention got %+v", starts, p)
	}
	f.mu.Lock()
	infos := f.calls["conversations.info"]
	f.mu.Unlock()
	if infos != 0 {
		t.Fatalf("the message events asked conversations.info %d times", infos)
	}
}

func TestAMentionEventOfAGroupDMThatComesFirstCountsAsTheGroupDMs(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	eventually(t, "connected", func() bool { return s.Status().State == StateConnected })
	f.mu.Lock()
	f.history = []map[string]any{{"ts": "1700000000.000100", "user": "U0ANNA", "text": "the login is broken"}}
	f.mu.Unlock()
	inGroup(t, ws, "app_mention", testOwner, "<@U0BOT> fix it", "1700000000.000200", "")
	inGroup(t, ws, "message", testOwner, "<@U0BOT> fix it", "1700000000.000200", "")
	eventually(t, "a turn", func() bool { return promptCount(apps) == 1 })
	inGroup(t, ws, "app_mention", testOwner, "<@U0BOT> again", "1700000000.000300", "")
	eventually(t, "a second turn", func() bool { return promptCount(apps) == 2 })
	time.Sleep(300 * time.Millisecond)
	apps.mu.Lock()
	first := apps.prompts[0]
	apps.mu.Unlock()
	f.mu.Lock()
	infos := f.calls["conversations.info"]
	f.mu.Unlock()
	if promptCount(apps) != 2 || first.Where != "Slack group DM" || len(first.Others) != 1 || first.Others[0].Text != "the login is broken" || infos != 1 {
		t.Fatalf("%d turns, conversations.info asked %d times, the first prompt is %+v", promptCount(apps), infos, first)
	}
}

func TestAColleaguesMentionInAGroupDMAsksTheOwnerFirst(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	eventually(t, "connected", func() bool { return s.Status().State == StateConnected })
	f.mu.Lock()
	f.history = []map[string]any{{"ts": "1700000000.000100", "user": testOwner, "text": "the plan is in the doc"}}
	f.mu.Unlock()
	inGroup(t, ws, "message", "U0ANNA", "just talking", "1700000000.000150", "")
	inGroup(t, ws, "message", "U0ANNA", "<@U0BOT> run it", "1700000000.000200", "")
	inGroup(t, ws, "app_mention", "U0ANNA", "<@U0BOT> run it", "1700000000.000200", "")
	var request posted
	eventually(t, "the owner asked", func() bool {
		var ok bool
		request, ok = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, requestApprove) })
		return ok
	})
	if request.Channel != "D0"+testOwner || !strings.Contains(request.Blocks, "*Anna* asks you in a group DM:") || !strings.Contains(request.Text, "asks you in a group DM.") || !strings.Contains(request.Blocks, "archives/G0GROUP/p1700000000000200") {
		t.Fatalf("the request reads %+v", request)
	}
	time.Sleep(300 * time.Millisecond)
	f.mu.Lock()
	asked := 0
	for _, p := range f.posts {
		if strings.Contains(p.Blocks, requestApprove) {
			asked++
		}
	}
	f.mu.Unlock()
	if asked != 1 || promptCount(apps) != 0 {
		t.Fatalf("%d requests, %d turns", asked, promptCount(apps))
	}
	var blocks []map[string]any
	_ = json.Unmarshal([]byte(request.Blocks), &blocks)
	value := ""
	for _, b := range blocks {
		if b["type"] == "actions" {
			value = b["elements"].([]any)[0].(map[string]any)["value"].(string)
		}
	}
	click(t, ws, testOwner, request.Channel, request.TS, "", requestApprove, value)
	eventually(t, "the approved turn", func() bool { return promptCount(apps) == 1 })
	p := lastPrompt(apps)
	if p.Where != "Slack group DM" || len(p.Others) != 2 || p.Others[0].Text != "the plan is in the doc" || p.Others[1].Name != "Anna" || p.Others[1].Text != "@eax-cockpit run it" {
		t.Fatalf("the approved turn got %+v", p)
	}
}

func TestATokenWithoutTheGroupDMScopesKeepsDirectMessagesAndChannels(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	f.scopes = "app_mentions:read,channels:history,chat:write,files:read,files:write,groups:history,im:history,im:write,reactions:write,users:read"
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	eventually(t, "connected", func() bool { return s.Status().State == StateConnected })
	if st := s.Status(); st.Lacks != "mpim:history and mpim:read" || st.Error != "" {
		t.Fatalf("the status reads %+v", st)
	}
	inGroup(t, ws, "app_mention", testOwner, "<@U0BOT> top", "1700000000.000100", "")
	inGroup(t, ws, "app_mention", testOwner, "<@U0BOT> inside", "1700000000.000200", "1700000000.000050")
	inGroup(t, ws, "message", testOwner, "<@U0BOT> as a message", "1700000000.000300", "")
	inGroup(t, ws, "app_mention", "U0ANNA", "<@U0BOT> run it", "1700000000.000400", "")
	time.Sleep(500 * time.Millisecond)
	if posts, _ := f.snapshot(); promptCount(apps) != 0 || len(posts) != 0 {
		t.Fatalf("a group DM mention started %d turns and posted %+v", promptCount(apps), posts)
	}

	mention(t, ws, testOwner, "<@U0BOT> in the channel", "1700000000.000500", "")
	eventually(t, "the channel's turn", func() bool { return promptCount(apps) == 1 })
	if got := lastPrompt(apps).From; got != (chatbot.From{Place: "a channel", Name: "Markus"}) {
		t.Fatalf("a token without channels:read names the channel %+v", got)
	}
	dm(t, ws, testOwner, "in a direct message", "1700000000.000600", "", nil)
	eventually(t, "the direct message's turn", func() bool { return promptCount(apps) == 2 })
	if got := lastPrompt(apps).Text; got != "in a direct message" {
		t.Fatalf("the direct message reads %q", got)
	}

	f.mu.Lock()
	f.scopes = allScopes
	f.mu.Unlock()
	if err := s.SetTokens("", ""); err != nil {
		t.Fatal(err)
	}
	ws = f.waitConnected(t)
	eventually(t, "connected with the scopes", func() bool { st := s.Status(); return st.State == StateConnected && st.Lacks == "" })
	inGroup(t, ws, "message", testOwner, "<@U0BOT> after the reinstall", "1700000000.000700", "")
	eventually(t, "the group DM's turn", func() bool { return promptCount(apps) == 3 })
	if p := lastPrompt(apps); p.Text != "after the reinstall" || p.Where != "Slack group DM" {
		t.Fatalf("the group DM's turn got %+v", p)
	}
}
