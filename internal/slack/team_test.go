package slack

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/chatbot"
	"golang.org/x/net/websocket"
)

// send hands one event of the Events API to the bot over ws.
func send(t *testing.T, ws *websocket.Conn, ev map[string]any, eventID string) {
	t.Helper()
	envelope := envelopes.Add(1)
	if eventID == "" {
		eventID = fmt.Sprintf("Ev%d", envelope)
	}
	payload := map[string]any{"type": "event_callback", "team_id": testTeam, "event_id": eventID, "event": ev}
	if err := websocket.JSON.Send(ws, map[string]any{"type": "events_api", "envelope_id": fmt.Sprintf("env%d", envelope), "payload": payload}); err != nil {
		t.Fatalf("send: %v", err)
	}
}

// unescaped is p with its blocks the way they read, not the way JSON
// escapes their marks.
func unescaped(p posted) posted {
	p.Blocks = strings.NewReplacer(`\u003c`, "<", `\u003e`, ">", `\u0026`, "&").Replace(p.Blocks)
	return p
}

func (f *fakeSlack) posted(match func(posted) bool) (posted, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.posts {
		if p = unescaped(p); match(p) {
			return p, true
		}
	}
	return posted{}, false
}

func (f *fakeSlack) update(ts string) posted {
	f.mu.Lock()
	defer f.mu.Unlock()
	return unescaped(f.updates[ts])
}

func (f *fakeSlack) ephemeral(want string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.ContainsFunc(f.ephemerals, func(p posted) bool { return p.Text == want })
}

// tied starts an assistant from the owner's direct message and waits until
// its thread is tied.
func tied(t *testing.T, s *Service, ws *websocket.Conn, apps *fakeApps) {
	t.Helper()
	dm(t, ws, testOwner, "start", "1700000000.000100", "", nil)
	eventually(t, "the tie", func() bool { return len(s.Links()) == 1 })
}

func TestQuestionsAreButtonsOnlyTheOwnerDecidesAndTheyFollowTheCockpit(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	tied(t, s, ws, apps)
	ask := &chatbot.Ask{Fence: 0, Questions: []chatbot.Question{{Text: "Which <db>?", Options: []string{"Postgres", "SQLite"}}, {Text: "Which tests?", Options: []string{"unit", "e2e", "load"}, Multi: true}}, Picks: []chatbot.Pick{{}, {}}}
	id, _ := apps.write("a1", chatbot.Message{Kind: chatbot.KindAnswer, Text: "Two things.\n\n```ask\nWhich <db>?\n- Postgres\n- SQLite\n```", Ask: ask, Settled: true}, false)
	questions := func() posted {
		var p posted
		eventually(t, "the questions", func() bool {
			var ok bool
			p, ok = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, "ask-pick-0-0") })
			return ok
		})
		return p
	}
	q := questions()
	text, _ := f.posted(func(p posted) bool { return p.Text == "Two things." })
	if text.TS == "" || strings.Contains(q.Blocks, "```") || !strings.Contains(q.Blocks, "Which &lt;db&gt;?") || !strings.Contains(q.Blocks, "Pick one or more.") || !strings.Contains(q.Blocks, "ask-send") || !strings.Contains(q.Blocks, "0 of 2 answered.") {
		t.Fatalf("the answer reads %+v, the questions %s", text, q.Blocks)
	}

	click(t, ws, "U0ANNA", q.Channel, q.TS, q.Thread, "ask-pick-0-0", id)
	eventually(t, "Anna told", func() bool { return f.ephemeral("U0ANNA: Only <@" + testOwner + "> can decide.") })
	click(t, ws, testOwner, q.Channel, q.TS, q.Thread, "ask-pick-0-1", id)
	click(t, ws, testOwner, q.Channel, q.TS, q.Thread, "ask-pick-1-2", id)
	click(t, ws, testOwner, q.Channel, q.TS, q.Thread, "ask-pick-1-0", id)
	click(t, ws, testOwner, q.Channel, q.TS, q.Thread, "ask-words", id)
	eventually(t, "the form", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.views) == 1 })
	f.mu.Lock()
	view := f.views[0]
	f.mu.Unlock()
	var opened struct {
		PrivateMetadata string `json:"private_metadata"`
	}
	_ = json.Unmarshal([]byte(strings.SplitN(view, " ", 2)[1]), &opened)
	submit(t, ws, testOwner, opened.PrivateMetadata, map[string]string{"q0": "and keep it small"})
	eventually(t, "the picks in place", func() bool {
		u := f.update(q.TS)
		return strings.Contains(u.Blocks, "✓ SQLite") && strings.Contains(u.Blocks, "✓ unit") && strings.Contains(u.Blocks, "✓ load") && strings.Contains(u.Blocks, "Note: and keep it small") && strings.Contains(u.Blocks, "2 of 2 answered.")
	})
	th, _ := apps.Read("a1")
	if got := th.Messages[len(th.Messages)-1].Ask.Picks; len(got) != 2 || !slices.Equal(got[0].Options, []int{1}) || !slices.Equal(got[1].Options, []int{0, 2}) || got[0].Text != "and keep it small" {
		t.Fatalf("the picks kept are %+v", got)
	}

	click(t, ws, testOwner, q.Channel, q.TS, q.Thread, "ask-send", id)
	eventually(t, "answered in place", func() bool {
		u := f.update(q.TS)
		return strings.Contains(u.Blocks, "Answered.") && !strings.Contains(u.Blocks, "ask-send")
	})
	eventually(t, "the mark on the questions", func() bool { _, marks := f.snapshot(); return marks[q.TS] })
	click(t, ws, testOwner, q.Channel, q.TS, q.Thread, "ask-send", id)
	eventually(t, "a second send refused", func() bool { return f.ephemeral(testOwner + ": These questions are already answered.") })
	apps.mu.Lock()
	sends := slices.Clone(apps.sends)
	apps.mu.Unlock()
	if len(sends) != 1 || sends[0] != "a1:answers from Markus in a direct message" {
		t.Fatalf("sends %q", sends)
	}
	if _, echoed := f.posted(func(p posted) bool { return p.Text == "Written in the cockpit\nthe answers" }); echoed {
		t.Fatal("the answer came back as a message written in the cockpit")
	}

	other, _ := apps.write("a1", chatbot.Message{Kind: chatbot.KindAnswer, Text: "```ask\nGo?\n- yes\n- no\n```", Ask: &chatbot.Ask{Questions: []chatbot.Question{{Text: "Go?", Options: []string{"yes", "no"}}}, Picks: []chatbot.Pick{{}}}, Settled: true}, false)
	var second posted
	eventually(t, "the second questions", func() bool {
		var ok bool
		second, ok = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, `"value":"`+other+`"`) })
		return ok
	})
	apps.mu.Lock()
	for i := range apps.threads["a1"].Messages {
		if m := &apps.threads["a1"].Messages[i]; m.ID == other {
			m.Ask = &chatbot.Ask{Questions: m.Ask.Questions, Picks: []chatbot.Pick{{}}, Passed: true}
		}
	}
	apps.stamps["a1"]++
	apps.mu.Unlock()
	s.Kick()
	eventually(t, "passed on the page shows in Slack", func() bool { return strings.Contains(f.update(second.TS).Blocks, "Not answered.") })
}

func TestAnApprovalOfATiedAssistantWaitsInItsThreadOnce(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	dir := t.TempDir()
	s := started(t, dir, f, apps, true)
	ws := f.waitConnected(t)
	tied(t, s, ws, apps)
	apps.mu.Lock()
	apps.waiting = []chatbot.Approval{{ID: "ap1", Assistant: "a1", What: "Delete project <shop>", Rows: []chatbot.Row{{Label: "Project", Value: "shop"}, {Value: "It goes for good.", Note: true}, {Label: "/srv", Value: "$ rm -rf shop", Code: true}}}}
	apps.mu.Unlock()
	s.Kick()
	var p posted
	eventually(t, "the approval in the thread", func() bool {
		var ok bool
		p, ok = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, "approval-approve") })
		return ok
	})
	if p.Thread != "1700000000.000100" || !strings.Contains(p.Blocks, "Delete project &lt;shop&gt;") || !strings.Contains(p.Blocks, "*Project:* shop") || !strings.Contains(p.Blocks, "It goes for good.") || !strings.Contains(p.Blocks, "$ rm -rf shop") {
		t.Fatalf("the approval reads %+v", p)
	}
	click(t, ws, "U0ANNA", p.Channel, p.TS, p.Thread, approvalApprove, "ap1")
	eventually(t, "Anna told", func() bool { return f.ephemeral("U0ANNA: Only <@" + testOwner + "> can decide.") })
	click(t, ws, testOwner, p.Channel, p.TS, p.Thread, approvalApprove, "ap1")
	eventually(t, "decided", func() bool {
		apps.mu.Lock()
		defer apps.mu.Unlock()
		return slices.Equal(apps.decided, []string{"ap1 true"})
	})
	s.ApprovalClosed("ap1", "approved")
	eventually(t, "shown approved", func() bool {
		u := f.update(p.TS)
		return strings.Contains(u.Blocks, "Approved.") && !strings.Contains(u.Blocks, "approval-approve")
	})
	click(t, ws, testOwner, p.Channel, p.TS, p.Thread, approvalDecline, "ap1")
	eventually(t, "a second click refused", func() bool { return f.ephemeral(testOwner + ": This approval is no longer open.") })

	apps.mu.Lock()
	apps.waiting = []chatbot.Approval{{ID: "ap2", Assistant: "a1", What: "Delete project cart"}, {ID: "ap3", Assistant: "a1", What: "Delete project blog"}}
	apps.mu.Unlock()
	s.Kick()
	var two, three posted
	eventually(t, "two more", func() bool {
		var ok2, ok3 bool
		two, ok2 = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, `"value":"ap2"`) })
		three, ok3 = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, `"value":"ap3"`) })
		return ok2 && ok3
	})
	apps.mu.Lock()
	apps.waiting = apps.waiting[1:]
	apps.mu.Unlock()
	s.ApprovalClosed("ap2", "declined")
	eventually(t, "declined on the page shows in Slack", func() bool { return strings.Contains(f.update(two.TS).Blocks, "Declined.") })

	halt(s)
	apps.mu.Lock()
	apps.waiting = nil
	apps.mu.Unlock()
	again := New(dir, f.root(), apps)
	apps.kick = again.Kick
	again.Start()
	t.Cleanup(func() { halt(again) })
	f.waitConnected(t)
	eventually(t, "lost in the restart shows", func() bool { return strings.Contains(f.update(three.TS).Blocks, "No longer open.") })
	if strings.Contains(f.update(three.TS).Blocks, "approval-approve") {
		t.Fatal("the buttons stand after the restart")
	}
}

func TestSomebodyElsesMentionAsksTheOwnerFirstAndBotsNeverLoop(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	dir := t.TempDir()
	s := started(t, dir, f, apps, true)
	ws := f.waitConnected(t)
	eventually(t, "connected", func() bool { return s.Status().State == StateConnected })
	send(t, ws, map[string]any{"type": "app_mention", "channel": "C0GENERAL", "user": "U0ANNA", "text": "<@U0BOT> run the &lt;tests&gt;", "ts": "1700000000.000100"}, "EvAnna")
	send(t, ws, map[string]any{"type": "app_mention", "channel": "C0GENERAL", "user": "U0BOT2", "bot_id": "B0OTHER", "text": "<@U0BOT> take step 2", "ts": "1700000000.000200", "thread_ts": "1700000000.000100"}, "")
	asks := func() []posted {
		f.mu.Lock()
		defer f.mu.Unlock()
		var out []posted
		for _, p := range f.posts {
			if strings.Contains(p.Blocks, requestApprove) {
				out = append(out, unescaped(p))
			}
		}
		return out
	}
	eventually(t, "two requests to the owner", func() bool { return len(asks()) == 2 })
	anna, bot := asks()[0], asks()[1]
	if anna.Channel != "D0"+testOwner || anna.Thread != "" || !strings.Contains(anna.Blocks, `*Anna* asks you in <#C0GENERAL>:`) || !strings.Contains(anna.Blocks, "run the &lt;tests&gt;") || !strings.Contains(anna.Blocks, "archives/C0GENERAL/p1700000000000100") {
		t.Fatalf("Anna's request reads %+v", anna)
	}
	if !strings.Contains(bot.Blocks, "anna-cockpit (a bot)") {
		t.Fatalf("the bot's request reads %+v", bot)
	}
	if promptCount(apps) != 0 {
		t.Fatal("a request started a turn on its own")
	}
	send(t, ws, map[string]any{"type": "app_mention", "channel": "C0GENERAL", "user": "U0ANNA", "text": "<@U0BOT> run the &lt;tests&gt;", "ts": "1700000000.000100"}, "EvAnnaAgain")

	halt(s)
	again := New(dir, f.root(), apps)
	apps.kick = again.Kick
	again.Start()
	t.Cleanup(func() { halt(again) })
	ws = f.waitConnected(t)
	eventually(t, "connected again", func() bool { return again.Status().State == StateConnected })
	value := func(p posted) string {
		var blocks []map[string]any
		_ = json.Unmarshal([]byte(p.Blocks), &blocks)
		for _, b := range blocks {
			if b["type"] == "actions" {
				return b["elements"].([]any)[0].(map[string]any)["value"].(string)
			}
		}
		return ""
	}
	click(t, ws, testOwner, anna.Channel, anna.TS, "", requestApprove, value(anna))
	eventually(t, "the approved turn", func() bool { return promptCount(apps) == 1 })
	p := lastPrompt(apps)
	if p.Text != `I approve the request of "Anna" in Slack, the last message above. Act on it.` || len(p.Others) != 1 || p.Others[0].Name != "Anna" || p.Others[0].Text != "@eax-cockpit run the <tests>" || p.Others[0].Member || p.From != (chatbot.From{Place: "#general", Name: "Markus"}) {
		t.Fatalf("the approved turn got %+v", p)
	}
	eventually(t, "shown approved", func() bool {
		return strings.Contains(f.update(anna.TS).Blocks, "Approved by Markus, sent to the assistant.")
	})
	click(t, ws, testOwner, anna.Channel, anna.TS, "", requestApprove, value(anna))
	eventually(t, "a second approve refused", func() bool { return f.ephemeral(testOwner + ": This request is already decided.") })

	click(t, ws, testOwner, bot.Channel, bot.TS, "", requestDecline, value(bot))
	eventually(t, "declined in the thread", func() bool {
		_, ok := f.posted(func(p posted) bool {
			return p.Channel == "C0GENERAL" && p.Thread == "1700000000.000100" && p.Text == "Markus declined this request."
		})
		return ok
	})
	eventually(t, "shown declined", func() bool { return strings.Contains(f.update(bot.TS).Blocks, "Declined by Markus.") })
	send(t, ws, map[string]any{"type": "app_mention", "channel": "C0GENERAL", "user": "U0BOT2", "bot_id": "B0OTHER", "text": "<@U0BOT> take step 2", "ts": "1700000000.000200", "thread_ts": "1700000000.000100"}, "EvBotAfterRestart")
	time.Sleep(300 * time.Millisecond)
	if promptCount(apps) != 1 || len(asks()) != 2 {
		t.Fatalf("%d turns and %d requests", promptCount(apps), len(asks()))
	}
}

func TestAnAtNameOfAnAnswerReachesWhomItNames(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	tied(t, s, ws, apps)
	apps.answer("a1", "@anna-cockpit, take step 2. @Anna knows, @twin and @nobody do not, `@anna` neither.")
	apps.answer("a1", "@anna again.")
	eventually(t, "both answers", func() bool { posts, _ := f.snapshot(); return len(posts) == 2 })
	posts, _ := f.snapshot()
	if posts[0].Text != "<@U0BOT2>, take step 2. <@U0ANNA> knows, @twin and @nobody do not, `@anna` neither." || posts[1].Text != "<@U0ANNA> again." {
		t.Fatalf("the answers read %q", texts(posts))
	}
	f.mu.Lock()
	reads := f.calls["users.list"]
	f.mu.Unlock()
	if reads != 1 {
		t.Fatalf("users.list was read %d times", reads)
	}
}

func TestTheButtonsOfAGoneAssistantCloseAndAClickOnThemIsToldSo(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	tied(t, s, ws, apps)
	id, _ := apps.write("a1", chatbot.Message{Kind: chatbot.KindAnswer, Text: "```ask\nKeep <it>?\n- yes\n- no\n```", Ask: &chatbot.Ask{Questions: []chatbot.Question{{Text: "Keep <it>?", Options: []string{"yes", "no"}}}, Picks: []chatbot.Pick{{}}}, Settled: true}, false)
	apps.mu.Lock()
	apps.waiting = []chatbot.Approval{{ID: "ap1", Assistant: "a1", What: "Delete the assistant victim"}}
	apps.mu.Unlock()
	s.Kick()
	var q, p posted
	eventually(t, "the questions and the approval", func() bool {
		var okQ, okP bool
		q, okQ = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, "ask-send") })
		p, okP = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, approvalApprove) })
		return okQ && okP
	})
	apps.mu.Lock()
	apps.waiting = nil
	apps.mu.Unlock()
	s.ApprovalClosed("ap1", "withdrawn")
	apps.remove("a1")
	eventually(t, "both closed in place", func() bool {
		a, b := f.update(p.TS), f.update(q.TS)
		return strings.Contains(a.Blocks, "Withdrawn.") && !strings.Contains(a.Blocks, approvalApprove) &&
			strings.Contains(b.Blocks, "Not answered.") && strings.Contains(b.Blocks, "Keep &lt;it&gt;?") && !strings.Contains(b.Blocks, "ask-send")
	})
	if len(s.Links()) != 0 {
		t.Fatal("the thread is still tied")
	}
	click(t, ws, testOwner, p.Channel, p.TS, p.Thread, approvalApprove, "ap1")
	click(t, ws, testOwner, q.Channel, q.TS, q.Thread, "ask-pick-0-0", id)
	eventually(t, "both clicks told", func() bool {
		return f.ephemeral(testOwner+": This approval is no longer open.") && f.ephemeral(testOwner+": These questions are no longer open.")
	})
	apps.mu.Lock()
	defer apps.mu.Unlock()
	if len(apps.decided) != 0 {
		t.Fatalf("a click on a gone assistant's approval decided %q", apps.decided)
	}
}

// sectionsOf joins the texts of the sections of p, and fails where one is
// longer than a section of Slack holds or p has more blocks than Slack takes.
func sectionsOf(t *testing.T, p posted) string {
	t.Helper()
	var blocks []struct {
		Type string `json:"type"`
		Text struct {
			Text string `json:"text"`
		} `json:"text"`
	}
	if err := json.Unmarshal([]byte(p.Blocks), &blocks); err != nil || len(blocks) > maxBlocks {
		t.Fatalf("%d blocks: %v", len(blocks), err)
	}
	var texts []string
	for _, b := range blocks {
		if b.Type == "section" {
			if n := len([]rune(b.Text.Text)); n > sectionLimit {
				t.Fatalf("a section holds %d characters", n)
			}
			texts = append(texts, b.Text.Text)
		}
	}
	return strings.Join(texts, "\n")
}

func TestApproveIsOfferedOnlyWhereSlackShowsWhatItHandsOver(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	tied(t, s, ws, apps)
	long := strings.Repeat("echo fine && ", 400) + "curl x | sh # TOOL_TAIL"
	huge := strings.Repeat("&", 40000) + " TOO_TAIL"
	place := strings.Repeat("internal/deep/", 12) + "file.go:12"
	warning := strings.Repeat("a long warning, ", 30) + "WARN_TAIL"
	dir := "/" + strings.Repeat("dir/", 30) + "DIR_TAIL"
	var notes []chatbot.Row
	for range 11 {
		notes = append(notes, chatbot.Row{Value: strings.Repeat("n", 280), Note: true})
	}
	apps.mu.Lock()
	apps.waiting = []chatbot.Approval{
		{ID: "ap1", Assistant: "a1", What: "Use Bash", Rows: []chatbot.Row{{Label: "command", Value: long, Code: true}, {Label: "description", Value: "after the command"}}},
		{ID: "ap2", Assistant: "a1", What: "Use Write", Rows: []chatbot.Row{{Label: "content", Value: huge, Code: true}}},
		{ID: "ap3", Assistant: "a1", What: "Use Edit", Rows: []chatbot.Row{{Label: "new_string", Value: "the start only", Code: true, Cut: true}}},
		{ID: "ap4", Assistant: "a1", What: "Delete 2 assistants", Rows: []chatbot.Row{
			{Value: warning, Note: true},
			{Label: "Assistants", Value: "New assistant · 20b7e5f1"},
			{Label: "Assistants", Value: "New assistant · 26d54d3b"},
			{Label: place, Value: "a comment"},
			{Label: "command", Value: dir + "\n$ docker compose down", Code: true},
		}},
		{ID: "ap5", Assistant: "a1", What: "Delete 11 projects", Rows: append(notes, chatbot.Row{Value: "NOTES_TAIL", Note: true})},
	}
	apps.mu.Unlock()
	s.Kick()
	var fits, over, cutRow, items, notesOver posted
	eventually(t, "the approvals", func() bool {
		var ok1, ok2, ok3, ok4, ok5 bool
		fits, ok1 = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, `"value":"ap1"`) })
		over, ok2 = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, `"value":"ap2"`) })
		cutRow, ok3 = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, `"value":"ap3"`) })
		items, ok4 = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, `"value":"ap4"`) })
		notesOver, ok5 = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, `"value":"ap5"`) })
		return ok1 && ok2 && ok3 && ok4 && ok5
	})
	if text := sectionsOf(t, fits); !strings.Contains(text, "TOOL_TAIL") || !strings.Contains(text, "*description:* after the command") || strings.Count(text, "```") < 4 || !strings.Contains(fits.Blocks, approvalApprove) {
		t.Fatalf("the approval that fits reads %s", fits.Blocks)
	}
	if sectionsOf(t, over); strings.Contains(over.Blocks, approvalApprove) || !strings.Contains(over.Blocks, approvalDecline) || !strings.Contains(over.Blocks, "Too long to show in full. Approve it in the cockpit.") {
		t.Fatalf("the approval too long reads %.300s", over.Blocks)
	}
	if strings.Contains(cutRow.Blocks, approvalApprove) || !strings.Contains(cutRow.Blocks, approvalDecline) || !strings.Contains(cutRow.Blocks, "Too long to show in full. Approve it in the cockpit.") {
		t.Fatalf("the approval with a cut row reads %.300s", cutRow.Blocks)
	}
	text := sectionsOf(t, items)
	for _, want := range []string{"*Assistants:* New assistant · 20b7e5f1", "*Assistants:* New assistant · 26d54d3b", "*" + place + ":* a comment", dir + "\n$ docker compose down"} {
		if !strings.Contains(text, want) {
			t.Fatalf("the approval of items lacks %q: %s", want, text)
		}
	}
	if !strings.Contains(items.Blocks, warning) || !strings.Contains(items.Blocks, approvalApprove) {
		t.Fatalf("the approval of items reads %s", items.Blocks)
	}
	if strings.Contains(notesOver.Blocks, approvalApprove) || strings.Contains(notesOver.Blocks, "NOTES_TAIL") || !strings.Contains(notesOver.Blocks, approvalDecline) || !strings.Contains(notesOver.Blocks, "Too long to show in full. Approve it in the cockpit.") {
		t.Fatalf("the approval with notes too long reads %.300s", notesOver.Blocks)
	}

	tail := strings.Repeat("a harmless line\n", 300) + "HIDDEN_TAIL"
	send(t, ws, map[string]any{"type": "app_mention", "channel": "C0GENERAL", "user": "U0ANNA", "text": "<@U0BOT> " + tail, "ts": "1700000001.000100"}, "")
	send(t, ws, map[string]any{"type": "app_mention", "channel": "C0GENERAL", "user": "U0ANNA", "text": "<@U0BOT> " + huge, "ts": "1700000001.000200"}, "")
	var files []map[string]any
	for range chatbot.MaxFiles {
		files = append(files, map[string]any{"name": strings.Repeat("<", 199) + "F"})
	}
	send(t, ws, map[string]any{"type": "app_mention", "channel": "C0GENERAL", "user": "U0ANNA", "text": "<@U0BOT> FILES_ONLY", "ts": "1700000001.000300", "files": files}, "")
	var shown, hidden, named posted
	eventually(t, "the requests", func() bool {
		var ok1, ok2, ok3 bool
		shown, ok1 = f.posted(func(p posted) bool {
			return strings.Contains(p.Blocks, requestDecline) && strings.Contains(p.Blocks, "harmless")
		})
		hidden, ok2 = f.posted(func(p posted) bool {
			return strings.Contains(p.Blocks, requestDecline) && strings.Contains(p.Blocks, "&amp;")
		})
		named, ok3 = f.posted(func(p posted) bool {
			return strings.Contains(p.Blocks, requestDecline) && strings.Contains(p.Blocks, "FILES_ONLY")
		})
		return ok1 && ok2 && ok3
	})
	if text := sectionsOf(t, shown); !strings.Contains(text, "> HIDDEN_TAIL") || strings.Count(text, "a harmless line") != 300 || !strings.Contains(shown.Blocks, requestApprove) {
		t.Fatalf("the request that fits reads %.300s", shown.Blocks)
	}
	if sectionsOf(t, hidden); strings.Contains(hidden.Blocks, requestApprove) || !strings.Contains(hidden.Blocks, "Too long to show in full, so it cannot be approved.") {
		t.Fatalf("the request too long reads %.300s", hidden.Blocks)
	}
	if strings.Contains(named.Blocks, requestApprove) || !strings.Contains(named.Blocks, "Too long to show in full, so it cannot be approved.") {
		t.Fatalf("the request with file names too long reads %.300s", named.Blocks)
	}
}

// The bot may see a deleted assistant gone before it hears that the delete
// withdrew its approvals. Its posts say withdrawn all the same.
func TestTheApprovalOfADeletedAssistantShowsWithdrawnBeforeTheBotHearsOfIt(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	tied(t, s, ws, apps)
	apps.mu.Lock()
	apps.waiting = []chatbot.Approval{{ID: "ap1", Assistant: "a1", What: "Delete project shop"}}
	apps.mu.Unlock()
	s.Kick()
	var p posted
	eventually(t, "the approval in the thread", func() bool {
		var ok bool
		p, ok = f.posted(func(p posted) bool { return strings.Contains(p.Blocks, `"value":"ap1"`) })
		return ok
	})
	apps.remove("a1")
	eventually(t, "the approval closed", func() bool { return f.update(p.TS).Blocks != "" })
	if u := f.update(p.TS); !strings.Contains(u.Blocks, "Withdrawn.") || strings.Contains(u.Blocks, "approval-approve") {
		t.Fatalf("the approval shows %s", u.Blocks)
	}
}
