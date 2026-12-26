package render

import (
	"html/template"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/forge"
)

// SetupData is the Setup page. Tips stand below the items and are never
// counted.
type SetupData struct {
	Page
	SettingsNav SettingsNav
	Items       []SetupItem
	Tips        []SetupTip
}

// SetupItem is one item. Messages or Projects are the example its picture
// shows.
type SetupItem struct {
	ID       string
	Name     string
	Icon     string
	Title    string
	Text     string
	URL      string
	Done     bool
	Hidden   bool
	Messages []ChatMessageView
	Projects []SetupProject
}

func (i SetupItem) State() string {
	switch {
	case i.Done:
		return "done"
	case i.Hidden:
		return "hidden"
	}
	return "open"
}

// SetupTip is one tip. Tag names the kind of device it is for, empty for all.
type SetupTip struct {
	ID       string
	Icon     string
	Title    string
	Text     template.HTML
	Tag      string
	Ways     []SetupTipWay
	Link     string
	LinkText string
	Read     bool
}

// SetupTipWay is how to follow a tip on one kind of device.
type SetupTipWay struct {
	Name string
	Text template.HTML
}

// SetupLink leads to the settings of an item.
type SetupLink struct {
	ID   string
	Name string
	Icon string
	URL  string
}

// SetupStatus is the setup on every page: how many items are done and which
// are open, a hidden one is neither.
type SetupStatus struct {
	Done int
	Open []SetupLink
}

func (s SetupStatus) All() int { return s.Done + len(s.Open) }

func (s SetupStatus) Percent() int {
	if s.All() == 0 {
		return 100
	}
	return 100 * s.Done / s.All()
}

// SetupWay is the line on the settings pages of an item. State is open or done,
// empty while no line shows. Next is the open item a done one links.
type SetupWay struct {
	SetupLink
	State string
	Next  *SetupLink
}

type SetupProject struct {
	Name   string
	Branch string
	Badge  ForgeBadge
}

// SetupChat is a question asked from a messenger and its answer.
func SetupChat(source assistant.MessageSource) []ChatMessageView {
	return []ChatMessageView{
		{ID: "setup-ask", User: true, From: &ChatFromView{Label: source.Label, Author: "Anna", Line: "From " + source.Label + ", by Anna", Icon: source.Icon}, HTML: "Is the login fix ready?"},
		{ID: "setup-answer", Author: "Assistant", HTML: template.HTML("<p>Yes, all tests pass.</p>")},
	}
}

// SetupPicked is a message the browser extension sent.
func SetupPicked() []ChatMessageView {
	return []ChatMessageView{{
		ID: "setup-picked", User: true, Author: "You", HTML: "Make this button wider.",
		Picked: &ChatPickedView{Via: "Chrome", Picked: assistant.Picked{
			Title: "Checkout", Address: "shop.example.com/checkout", Pages: 1,
			Chips: []assistant.PickedChip{{Kind: "element", Text: "button.pay"}, {Kind: "error", Text: "1 error"}},
		}},
	}}
}

// SetupForge is two projects with an open pull request, one with a passed and
// one with a failed pipeline.
func SetupForge(kinds []forge.Kind) []SetupProject {
	project := func(name, branch string, number int, status forge.Status) SetupProject {
		badge := ForgeBadge{Change: &forge.Change{Number: number, State: forge.Open}, Pipeline: &forge.Pipeline{Status: status}}
		if len(kinds) > 0 {
			badge.Kind = kinds[0]
		}
		return SetupProject{Name: name, Branch: branch, Badge: badge}
	}
	return []SetupProject{project("shop", "login-fix", 128, forge.Success), project("docs", "new-start", 41, forge.Failed)}
}
