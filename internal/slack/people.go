package slack

import (
	"errors"
	"log"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/chatbot"
)

const (
	// peoplePages bounds how much of the workspace's member list is read,
	// 200 members a page.
	peoplePages = 50
	// peopleLife is how long the member list a search runs over is kept.
	peopleLife = 10 * time.Minute
	// faceLife is how long a member the settings name is kept, so a name
	// changed in Slack shows soon.
	faceLife = 30 * time.Second
	// pageWaits bounds how often one page of the list waits for Slack's rate
	// limit.
	pageWaits = 3
	// maxHits bounds what one search answers.
	maxHits = 20
)

// slackbot is Slack's own bot, which users.list names like a person.
const slackbot = "USLACKBOT"

// person is a member of a workspace as Slack lists them.
type person struct {
	ID      string
	Team    string
	Handle  string
	Display string
	Real    string
	Image   string
	Bot     bool
	Deleted bool
}

// offered says a member may be picked in the workspace team: a person who
// is active there, never a bot, an app or Slackbot.
func (p person) offered(team string) bool {
	return !p.Bot && !p.Deleted && p.ID != slackbot && (p.Team == "" || p.Team == team)
}

// name is what the cockpit calls a member: the display name, else the real
// name, the handle or the id.
func (p person) name() string {
	for _, n := range []string{p.Display, p.Real, p.Handle} {
		if n != "" {
			return n
		}
	}
	return p.ID
}

// slackUser is a member as users.list and users.info answer.
type slackUser struct {
	ID      string `json:"id"`
	TeamID  string `json:"team_id"`
	Name    string `json:"name"`
	Deleted bool   `json:"deleted"`
	IsBot   bool   `json:"is_bot"`
	IsApp   bool   `json:"is_app_user"`
	Profile struct {
		DisplayName string `json:"display_name"`
		RealName    string `json:"real_name"`
		Image       string `json:"image_48"`
	} `json:"profile"`
}

func (r *session) personOf(u slackUser) person {
	return person{ID: u.ID, Team: u.TeamID, Handle: chatbot.OneLine(u.Name, 80), Display: chatbot.OneLine(u.Profile.DisplayName, 80), Real: chatbot.OneLine(u.Profile.RealName, 80),
		Image: r.picture(u.Profile.Image), Bot: u.IsBot || u.IsApp, Deleted: u.Deleted}
}

// picture keeps the address of a member's picture where the page may load
// it: https, without credentials, and Slack's own host for a fake of Slack.
func (r *session) picture(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.User != nil || u.Host == "" {
		return ""
	}
	if u.Scheme == "https" || (r.svc.plain && r.api.fileHost(address)) {
		return u.String()
	}
	return ""
}

// people are the workspace's members as the bot read them, under their own
// lock: the list a search runs over, the names an @name of an answer may
// use, and the members the settings name, each read on its own.
type people struct {
	mu    sync.Mutex
	list  []person
	ids   map[string]string
	read  time.Time
	tried time.Time
	faces map[string]face
}

type face struct {
	who   person
	until time.Time
}

// mention answers the member an @name of an answer names, the handle or the
// display name where it has no space, read from Slack once an hour, and
// again for a name it does not know, at most every few minutes. A name two
// members share names nobody.
func (r *session) mention(handle string) (string, bool) {
	key := strings.ToLower(handle)
	r.people.mu.Lock()
	defer r.people.mu.Unlock()
	id, known := r.people.ids[key]
	if !(known && time.Since(r.people.read) < nameLife) && time.Since(r.people.tried) > missLife {
		_ = r.readPeople()
		id, known = r.people.ids[key]
	}
	return id, known && id != ""
}

// readPeople reads the workspace's member list page by page, waiting where
// Slack asks to. The caller holds people.mu.
func (r *session) readPeople() error {
	r.people.tried = time.Now()
	var list []person
	cursor := ""
	for range peoplePages {
		fields := url.Values{"limit": {"200"}}
		if cursor != "" {
			fields.Set("cursor", cursor)
		}
		var page struct {
			Members []slackUser `json:"members"`
			Meta    struct {
				Next string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		err := r.api.call(r.ctx, "users.list", r.tokens.Bot, fields, &page)
		for waits := 0; err != nil && waits < pageWaits; waits++ {
			var slow *limited
			if !errors.As(err, &slow) || !r.wait(min(slow.wait, backoffCeil)) {
				break
			}
			err = r.api.call(r.ctx, "users.list", r.tokens.Bot, fields, &page)
		}
		if err != nil {
			log.Printf("slack: the workspace's members could not be read: %v", err)
			return err
		}
		for _, m := range page.Members {
			if slackID(m.ID) {
				list = append(list, r.personOf(m))
			}
		}
		if cursor = page.Meta.Next; cursor == "" {
			break
		}
	}
	ids := map[string]string{}
	add := func(name, id string) {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" || strings.ContainsAny(name, " \t") {
			return
		}
		if other, ok := ids[name]; ok && other != id {
			id = ""
		}
		ids[name] = id
	}
	for _, p := range list {
		if !p.Deleted {
			add(p.Handle, p.ID)
			add(p.Display, p.ID)
		}
	}
	r.people.list, r.people.ids, r.people.read = list, ids, time.Now()
	return nil
}

// who is a member as Slack has them now, read again after faceLife, the
// list's entry where Slack cannot be asked.
func (r *session) who(user string) (person, bool) {
	r.people.mu.Lock()
	defer r.people.mu.Unlock()
	if f, ok := r.people.faces[user]; ok && time.Now().Before(f.until) {
		return f.who, true
	}
	var answer struct {
		User slackUser `json:"user"`
	}
	if err := r.api.call(r.ctx, "users.info", r.tokens.Bot, url.Values{"user": {user}}, &answer); err == nil && answer.User.ID == user {
		if r.people.faces == nil || len(r.people.faces) >= maxNames {
			r.people.faces = map[string]face{}
		}
		p := r.personOf(answer.User)
		r.people.faces[user] = face{who: p, until: time.Now().Add(faceLife)}
		return p, true
	}
	if i := slices.IndexFunc(r.people.list, func(p person) bool { return p.ID == user }); i >= 0 {
		return r.people.list[i], true
	}
	return person{}, false
}

// Person is a member of the bot's workspace as the settings offer them, by
// their Slack id, with Role "owner" or "invited" where they act already.
type Person struct {
	User   string
	Name   string
	Real   string
	Handle string
	Image  string
	Role   string
}

// Search answers the members of the bot's workspace whose handle or names
// hold every word of query, at most maxHits, sorted by name. The list is
// read from Slack at most every peopleLife, so typing asks Slack nothing.
// Bots, apps, Slackbot and deactivated members are never offered.
func (s *Service) Search(query string) ([]Person, error) {
	r, err := s.connected()
	if err != nil {
		return nil, err
	}
	team := r.Team()
	o := s.core.Owner()
	r.people.mu.Lock()
	if r.people.list == nil || time.Since(r.people.read) > peopleLife {
		if err := r.readPeople(); err != nil && r.people.list == nil {
			r.people.mu.Unlock()
			return nil, errors.New("The members of the workspace could not be read. " + err.Error())
		}
	}
	list := r.people.list
	r.people.mu.Unlock()
	words := strings.Fields(strings.ToLower(query))
	var hits []Person
	for _, p := range list {
		text := strings.ToLower(p.Handle + " " + p.Display + " " + p.Real)
		if !p.offered(team) || slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
			continue
		}
		hit := Person{User: p.ID, Name: p.name(), Real: p.Real, Handle: p.Handle, Image: p.Image}
		if _, member := o.May(p.ID, team); member {
			hit.Role = "invited"
			if p.ID == o.User {
				hit.Role = "owner"
			}
		}
		hits = append(hits, hit)
	}
	slices.SortStableFunc(hits, func(a, b Person) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return hits[:min(len(hits), maxHits)], nil
}

// Faces are members as Slack has them now: name, real name, handle and
// picture, the id alone as the name of one it cannot name. Slack is asked
// only while the bot is connected.
func (s *Service) Faces(users []string) []Person {
	out := make([]Person, 0, len(users))
	r := s.run.Load()
	live := r != nil && s.Status().State == StateConnected
	for _, u := range users {
		face := Person{User: u, Name: u}
		if live {
			if p, ok := r.who(u); ok {
				face = Person{User: u, Name: p.name(), Real: p.Real, Handle: p.Handle, Image: p.Image}
			}
		}
		out = append(out, face)
	}
	return out
}

// nameOf is a member's name as Slack has it now, the id where it cannot.
func (s *Service) nameOf(user string) string { return s.Faces([]string{user})[0].Name }

// connected is the session that reads the workspace, a refusal in plain
// words while there is none.
func (s *Service) connected() (*session, error) {
	st := s.Status()
	r := s.run.Load()
	switch {
	case !st.Set || r == nil:
		return nil, errors.New("Save both tokens first.")
	case st.State != StateConnected:
		return nil, errors.New("Slack is not connected.")
	}
	return r, nil
}

// pickable is the session where user may be made the owner or invited: a
// person of the bot's workspace, active, never a bot or an app.
func (s *Service) pickable(user string) (*session, error) {
	r, err := s.connected()
	if err != nil {
		return nil, err
	}
	noPick := errors.New("Pick a member of the workspace.")
	if !slackID(user) {
		return nil, noPick
	}
	p, ok := r.who(user)
	if !ok {
		return nil, errors.New("That member could not be read from Slack.")
	}
	if !p.offered(r.Team()) {
		return nil, noPick
	}
	return r, nil
}
