package slack

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/chatbot"
	"golang.org/x/net/websocket"
)

// holdPost lets the next post with part show and holds its answer until
// release.
func (f *fakeSlack) holdPost(t *testing.T, part string) (release func()) {
	t.Helper()
	held := make(chan struct{})
	f.mu.Lock()
	f.late, f.held = part, held
	f.mu.Unlock()
	open := true
	release = func() {
		if open {
			open = false
			close(held)
		}
	}
	t.Cleanup(release)
	return release
}

func (f *fakeSlack) shown(t *testing.T, part string) posted {
	t.Helper()
	var p posted
	eventually(t, "the post with "+part, func() bool {
		var ok bool
		p, ok = f.posted(func(p posted) bool { return strings.Contains(p.Text+p.Blocks, part) })
		return ok
	})
	return p
}

// valueOf is the id the button action of a post carries.
func valueOf(p posted, action string) string {
	var blocks []struct {
		Elements []struct {
			Action string `json:"action_id"`
			Value  string `json:"value"`
		} `json:"elements"`
	}
	_ = json.Unmarshal([]byte(p.Blocks), &blocks)
	for _, b := range blocks {
		for _, e := range b.Elements {
			if e.Action == action {
				return e.Value
			}
		}
	}
	return ""
}

func askYesNo(apps *fakeApps) string {
	id, _ := apps.write("a1", chatbot.Message{Kind: chatbot.KindAnswer, Text: "```ask\nGo?\n- yes\n- no\n```", Ask: &chatbot.Ask{Questions: []chatbot.Question{{Text: "Go?", Options: []string{"yes", "no"}}}, Picks: []chatbot.Pick{{}}}, Settled: true}, false)
	return id
}

func (a *fakeApps) ask(s *Service, id string) {
	a.mu.Lock()
	a.waiting = append(a.waiting, chatbot.Approval{ID: id, Assistant: "a1", What: "Delete project " + id})
	a.mu.Unlock()
	s.Kick()
}

func TestAClickRightAfterItsPostShowsCounts(t *testing.T) {
	for _, c := range []struct {
		name, action string
		raise        func(*testing.T, *Service, *websocket.Conn, *fakeApps)
		taken        func(*fakeSlack, *fakeApps, posted) bool
	}{
		{"questions", "ask-pick-0-1", func(t *testing.T, s *Service, ws *websocket.Conn, apps *fakeApps) { askYesNo(apps) },
			func(f *fakeSlack, _ *fakeApps, p posted) bool {
				return strings.Contains(f.update(p.TS).Blocks, "✓ no")
			}},
		{"approval", approvalApprove, func(t *testing.T, s *Service, ws *websocket.Conn, apps *fakeApps) { apps.ask(s, "shop") },
			func(_ *fakeSlack, apps *fakeApps, _ posted) bool {
				apps.mu.Lock()
				defer apps.mu.Unlock()
				return len(apps.decided) == 1
			}},
		{"request", requestApprove, func(t *testing.T, s *Service, ws *websocket.Conn, apps *fakeApps) {
			mention(t, ws, "U0ANNA", "<@U0BOT> run the tests", "1700000000.000300", "")
		}, func(f *fakeSlack, _ *fakeApps, p posted) bool {
			return strings.Contains(f.update(p.TS).Blocks, "Approved by Markus")
		}},
		{"coder", "coder-start-codex", func(t *testing.T, s *Service, ws *websocket.Conn, apps *fakeApps) {
			apps.mu.Lock()
			apps.coders = []chatbot.Coder{{ID: "claude", Name: "Claude"}, {ID: "codex", Name: "Codex"}}
			apps.mu.Unlock()
			dm(t, ws, testOwner, "another", "1700000000.000300", "", nil)
		}, func(f *fakeSlack, _ *fakeApps, p posted) bool {
			return strings.Contains(f.update(p.TS).Blocks, "Runs on Codex.")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, apps := newFakeSlack(t), newFakeApps()
			s := started(t, t.TempDir(), f, apps, true)
			ws := f.waitConnected(t)
			tied(t, s, ws, apps)
			release := f.holdPost(t, c.action)
			c.raise(t, s, ws, apps)
			p := f.shown(t, c.action)
			click(t, ws, testOwner, p.Channel, p.TS, p.Thread, c.action, valueOf(p, c.action))
			time.Sleep(150 * time.Millisecond)
			release()
			eventually(t, "the click taken", func() bool {
				f.mu.Lock()
				told := texts(f.ephemerals)
				f.mu.Unlock()
				if len(told) > 0 {
					t.Fatalf("the click was refused: %q", told)
				}
				return c.taken(f, apps, p)
			})
		})
	}
}

// What the bot posts while the process ends, or while the tokens change, is
// known to the next one: buttons are closed and nothing is posted twice.
func TestABotThatEndsKnowsThePostUnderWay(t *testing.T) {
	for name, end := range map[string]func(*testing.T, *Service, string) string{
		"process": func(t *testing.T, s *Service, dir string) string {
			release := s.Settle()
			defer release()
			// A file still being written is renamed away under the copy, and the
			// next start reads none.
			files, err := filepath.Glob(filepath.Join(dir, "slack", "*.json"))
			if err != nil || len(files) == 0 {
				t.Errorf("no state to copy: %v", err)
			}
			left := t.TempDir()
			if err := os.Mkdir(filepath.Join(left, "slack"), 0o700); err != nil {
				t.Error(err)
			}
			for _, file := range files {
				data, err := os.ReadFile(file)
				if err == nil {
					err = os.WriteFile(filepath.Join(left, "slack", filepath.Base(file)), data, 0o600)
				}
				if err != nil {
					t.Error(err)
				}
			}
			return left
		},
		"tokens": func(_ *testing.T, s *Service, dir string) string {
			halt(s)
			return dir
		},
	} {
		for part, raise := range map[string]func(*Service, *fakeApps){
			approvalApprove: func(s *Service, apps *fakeApps) { apps.ask(s, "shop") },
			"ask-pick-0-0":  func(_ *Service, apps *fakeApps) { askYesNo(apps) },
			"last words":    func(_ *Service, apps *fakeApps) { apps.answer("a1", "last words") },
		} {
			t.Run(name+" "+part, func(t *testing.T) {
				f, apps, dir := newFakeSlack(t), newFakeApps(), t.TempDir()
				s := started(t, dir, f, apps, true)
				tied(t, s, f.waitConnected(t), apps)
				release := f.holdPost(t, part)
				raise(s, apps)
				p := f.shown(t, part)
				ended := make(chan string, 1)
				go func() { ended <- end(t, s, dir) }()
				select {
				case <-ended:
					t.Fatal("the bot ended before it noted the post")
				case <-time.After(150 * time.Millisecond):
				}
				release()
				dir = <-ended
				halt(s)
				apps.mu.Lock()
				apps.waiting = nil
				apps.mu.Unlock()
				again := New(dir, f.root(), apps)
				apps.kick = again.Kick
				again.Start()
				t.Cleanup(func() { halt(again) })
				f.waitConnected(t)
				apps.answer("a1", "after the start")
				f.shown(t, "after the start")
				if part == approvalApprove {
					eventually(t, "the approval closed", func() bool { return strings.Contains(f.update(p.TS).Blocks, "No longer open.") })
				}
				posts, _ := f.snapshot()
				if n := len(slices.DeleteFunc(posts, func(q posted) bool { return !strings.Contains(q.Text+q.Blocks, part) })); n != 1 {
					t.Fatalf("posted %d times", n)
				}
			})
		}
	}
}
