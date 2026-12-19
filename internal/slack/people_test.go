package slack

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeMember(id, handle, display, real string, extra map[string]any) map[string]any {
	m := map[string]any{"id": id, "team_id": testTeam, "name": handle, "profile": map[string]any{"display_name": display, "real_name": real, "image_48": "https://avatars.example/" + id + ".png"}}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

// workspace is a fake workspace of 450 people over three pages of 200, and
// the members no pick may offer: bots, an app, Slackbot, a deactivated user
// and one of another workspace.
func workspace(f *fakeSlack) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.members = []map[string]any{
		fakeMember(testOwner, "marein", "Markus", "Markus Reinhold", nil),
		fakeMember("U0ANNA", "anna", "Anna", "Anna Berg", nil),
		fakeMember("U0BEN", "ben", "Ben", "Ben Cole", nil),
		fakeMember("U0BOT2", "anna-cockpit", "anna-cockpit", "", map[string]any{"is_bot": true}),
		fakeMember("U0APP", "appy", "Appy", "Appy the app", map[string]any{"is_app_user": true}),
		fakeMember(slackbot, "slackbot", "Slackbot", "Slackbot", nil),
		fakeMember("U0GONE", "gone", "Gone", "Gone Person", map[string]any{"deleted": true}),
		fakeMember("U0EXT", "ext", "Ext", "Ext Person", map[string]any{"team_id": "T0ELSE"}),
		fakeMember("U0BADPIC", "badpic", "Badpic", "Bad Picture", map[string]any{"profile": map[string]any{"display_name": "Badpic", "real_name": "Bad Picture", "image_48": "javascript:alert(1)"}}),
	}
	for i := range 441 {
		f.members = append(f.members, fakeMember(fmt.Sprintf("U0P%03d", i), fmt.Sprintf("p%03d", i), fmt.Sprintf("Person %03d", i), fmt.Sprintf("Real Person %03d", i), nil))
	}
}

func TestASearchOffersPeopleOfTheWorkspaceAloneAndReadsTheListOncePageByPage(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	workspace(f)
	f.mu.Lock()
	f.limited = 1
	f.mu.Unlock()
	s := started(t, t.TempDir(), f, apps, true)
	f.waitConnected(t)
	connected(t, s)

	hits, err := s.Search("p440")
	if err != nil || len(hits) != 1 || hits[0] != (Person{User: "U0P440", Name: "Person 440", Real: "Real Person 440", Handle: "p440", Image: "https://avatars.example/U0P440.png"}) {
		t.Fatalf("a member of the last page reads %+v %v", hits, err)
	}
	f.mu.Lock()
	lists := f.calls["users.list"]
	f.mu.Unlock()
	if lists != 4 {
		t.Fatalf("users.list was called %d times, not three pages and one wait", lists)
	}
	for _, query := range []string{"cockpit", "appy", "slackbot", "gone", "ext"} {
		if hits, err := s.Search(query); err != nil || len(hits) != 0 {
			t.Fatalf("%q offers %+v %v", query, hits, err)
		}
	}
	if hits, _ := s.Search("REAL person 00"); len(hits) != 14 || hits[0].Handle != "p000" || hits[13].Handle != "p400" {
		t.Fatalf("a search by real name reads %d hits, first %+v", len(hits), hits)
	}
	if hits, _ := s.Search(""); len(hits) != maxHits {
		t.Fatalf("an empty search answers %d", len(hits))
	}
	if hits, _ := s.Search("badpic"); len(hits) != 1 || hits[0].Image != "" {
		t.Fatalf("a picture that is no web address reads %+v", hits)
	}
	if hits, _ := s.Search("mar"); len(hits) != 1 || hits[0].Role != "owner" {
		t.Fatalf("the owner reads %+v", hits)
	}
	f.mu.Lock()
	again := f.calls["users.list"]
	f.mu.Unlock()
	if again != lists {
		t.Fatalf("searches read the list again: %d calls", again)
	}
}

func TestTheOwnerIsPickedByIDAloneAndToldAndAnOldCodeIsJustAMessage(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	workspace(f)
	s := started(t, t.TempDir(), f, apps, false)
	ws := f.waitConnected(t)
	connected(t, s)
	dm(t, ws, "U0ANNA", "ABCD-EFGH", "1700000000.000100", "", nil)
	time.Sleep(200 * time.Millisecond)
	if s.Status().Owner != "" || promptCount(apps) != 0 {
		t.Fatal("a code shaped message bound somebody or started a turn")
	}
	for _, user := range []string{"U0BOT2", "U0APP", slackbot, "U0GONE", "U0EXT", "U0NOBODY", "not an id"} {
		if err := s.SetOwner(user); err == nil {
			t.Fatalf("%s became the owner", user)
		}
	}
	if err := s.SetOwner(testOwner); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(s.dir, "owner.json"))
	if !strings.Contains(string(data), testOwner) || strings.Contains(string(data), "Markus") {
		t.Fatalf("owner.json holds %s", data)
	}
	if st := s.Status(); st.Owner != testOwner || s.Names([]string{testOwner})[testOwner] != "Markus" {
		t.Fatalf("status %+v", st)
	}
	if _, ok := f.posted(func(p posted) bool {
		return p.Channel == "D0"+testOwner && p.Thread == "" && strings.HasPrefix(p.Text, "You own this bot now.")
	}); !ok {
		t.Fatal("the owner heard nothing")
	}
	if err := s.SetOwner(testOwner); err == nil {
		t.Fatal("the owner was picked twice")
	}
	dm(t, ws, testOwner, "WXYZ-2345", "1700000000.000200", "", nil)
	eventually(t, "the owner's code shaped message starts a turn", func() bool { return promptCount(apps) == 1 })
	if lastPrompt(apps).Text != "WXYZ-2345" {
		t.Fatalf("the turn got %+v", lastPrompt(apps))
	}
}

func TestInvitesAndAChangedOwnerTellEachMemberOnceAndNamesStayFresh(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	workspace(f)
	s, _, _ := withMembers(t, f, apps)
	told := func(user, prefix string) int {
		f.mu.Lock()
		defer f.mu.Unlock()
		n := 0
		for _, p := range f.posts {
			if p.Channel == "D0"+user && p.Thread == "" && strings.HasPrefix(p.Text, prefix) {
				n++
			}
		}
		return n
	}
	if err := s.Remove("U0ANNA"); err != nil {
		t.Fatal(err)
	}
	if told("U0ANNA", "You no longer use this bot with the rights of Markus.") != 1 {
		t.Fatal("Anna was not told she was removed")
	}
	if err := s.Invite("U0ANNA"); err != nil {
		t.Fatal(err)
	}
	if told("U0ANNA", "You now use this bot with the rights of its owner, Markus.") != 1 {
		t.Fatal("Anna was not told she was invited")
	}
	for user, want := range map[string]string{"U0ANNA": "That member is already invited.", testOwner: "That member is the owner.", "U0BOT2": "Pick a member of the workspace."} {
		if err := s.Invite(user); err == nil || err.Error() != want {
			t.Fatalf("inviting %s answered %v", user, err)
		}
	}
	f.mu.Lock()
	f.members[1]["profile"] = map[string]any{"display_name": "Anna B.", "real_name": "Anna Berg"}
	f.mu.Unlock()
	s.run.Load().people.mu.Lock()
	clear(s.run.Load().people.faces)
	s.run.Load().people.mu.Unlock()
	if got := s.Invited(); len(got) != 2 || got[1].User != "U0ANNA" || got[1].Name != "Anna B." || got[1].Real != "Anna Berg" {
		t.Fatalf("invited %+v", got)
	}

	if err := s.SetOwner("U0BEN"); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); st.Owner != "U0BEN" {
		t.Fatalf("status %+v", st)
	}
	if got := s.Invited(); len(got) != 1 || got[0].User != "U0ANNA" {
		t.Fatalf("the invited after the change: %+v", got)
	}
	if told("U0BEN", "You own this bot now.") != 1 || told(testOwner, "You no longer own this bot.") != 1 {
		t.Fatal("the change was not told to both")
	}

	if err := s.Unbind(); err != nil {
		t.Fatal(err)
	}
	if told("U0BEN", "You no longer own this bot.") != 1 || told("U0ANNA", "You no longer use this bot with the rights of Ben.") != 1 {
		t.Fatal("the unbind was not told")
	}
}
