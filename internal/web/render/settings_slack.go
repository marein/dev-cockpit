package render

import (
	"strconv"
	"strings"
)

// SettingsAssistantSlackData is the Slack tab: four steps from the Slack app
// to the people the owner invites, the manifest and the link that creates the
// app from it. A refused save names the field in BotError, AppError,
// OwnerError or InviteError and never carries a token back.
type SettingsAssistantSlackData struct {
	Page
	SettingsNav SettingsNav
	Section     string
	Slack       SlackStatus
	Steps       SlackSteps
	Manifest    string
	CreateLink  string
	BotError    string
	AppError    string
	OwnerError  string
	InviteError string
}

// SlackStatus is how the bot stands: At names what a stop belongs to (bot,
// app or settings), Lacks the scopes for group DMs the bot token lacks.
type SlackStatus struct {
	Set     bool
	State   string
	Team    string
	Bot     string
	Error   string
	At      string
	Lacks   string
	Owner   *SlackPerson
	Invited []SlackPerson
}

// SlackPerson is the owner or an invited user as Slack names them now, by
// their Slack id, which a removal posts.
type SlackPerson struct {
	User   string
	Name   string
	Real   string
	Handle string
	Image  string
}

// Initial is the letter that stands for a person without a picture.
func (p SlackPerson) Initial() string {
	for _, r := range p.Name {
		return strings.ToUpper(string(r))
	}
	return "?"
}

// SlackStep is one row of the tab. State is todo, busy, retry, failed,
// update, done, optional or later (waits for a step before it). Open says the
// row stands unfolded: the step to do now and a row with a problem. At is
// what a failure belongs to. Shape changes whenever the row's body does, so a
// pull keeps a body of the same shape with what is typed and unfolded in it.
type SlackStep struct {
	Number  int
	State   string
	Badge   string
	Summary string
	Open    bool
	At      string
}

// Shape is what decides the row's body.
func (s SlackStep) Shape() string {
	return s.State + " " + strconv.FormatBool(s.Open) + " " + s.At
}

// SlackSteps are the four rows of the tab.
type SlackSteps struct {
	App    SlackStep
	Tokens SlackStep
	Owner  SlackStep
	People SlackStep
}

// SetSlackSteps derives the rows from the status and the refused fields.
// Before the tokens are saved the cockpit cannot see the app, so the app and
// its tokens stand open together.
func (d *SettingsAssistantSlackData) SetSlackSteps() {
	st := d.Slack
	connected := st.State == "connected"
	app := SlackStep{Number: 1}
	switch {
	case !st.Set:
		app.State, app.Badge, app.Open = "todo", "To do", true
	case st.At == "settings":
		app.State, app.Badge, app.Open = "failed", "Failed", true
	case st.Lacks != "":
		app.State, app.Badge, app.Open = "update", "Update", true
	default:
		app.State, app.Badge = "done", "Done"
		if st.Bot != "" {
			app.Summary = st.Bot + " in " + st.Team
		}
	}
	tokens := SlackStep{Number: 2, Open: d.BotError != "" || d.AppError != "", At: st.At}
	switch {
	case !st.Set:
		tokens.State, tokens.Badge, tokens.Open = "todo", "To do", true
	case st.At == "bot" || st.At == "app" || (st.State == "stopped" && st.At == ""):
		tokens.State, tokens.Badge, tokens.Open = "failed", "Failed", true
	case connected:
		tokens.State, tokens.Badge = "done", "Connected"
	case st.At == "settings":
		tokens.State, tokens.Badge = "done", "Done"
	case st.State == "waiting":
		tokens.State, tokens.Badge, tokens.Open = "retry", "Not connected", true
	default:
		tokens.State, tokens.Badge, tokens.Open = "busy", "Connecting", true
	}
	owner := SlackStep{Number: 3, Open: d.OwnerError != ""}
	switch {
	case st.Owner != nil:
		owner.State, owner.Badge, owner.Summary = "done", "Done", st.Owner.Name
	case connected || d.OwnerError != "":
		owner.State, owner.Badge, owner.Open = "todo", "To do", true
	default:
		owner.State, owner.Badge, owner.Summary = "later", "Waiting", "Connect first."
	}
	people := SlackStep{Number: 4, Badge: "Optional", Open: d.InviteError != ""}
	switch {
	case st.Owner == nil && d.InviteError == "":
		people.State, people.Summary = "later", "Needs the owner."
	case len(st.Invited) == 0:
		people.State = "optional"
	default:
		people.State, people.Badge = "done", strconv.Itoa(len(st.Invited))+" invited"
		var names []string
		for _, p := range st.Invited {
			names = append(names, p.Name)
		}
		people.Summary = strings.Join(names, ", ")
	}
	if st.Owner != nil && tokens.State == "done" && app.State != "failed" {
		people.Open = true
	}
	d.Steps = SlackSteps{App: app, Tokens: tokens, Owner: owner, People: people}
}
