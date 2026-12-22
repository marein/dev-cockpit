package render

import (
	"strconv"
	"strings"
)

type DisabledBotData struct {
	Page
	SettingsNav SettingsNav
	Section     string
	Label       string
}

// BotPerson is the owner or an invited user of a chat bot as its platform
// names them now, by their id there, which a removal posts.
type BotPerson struct {
	User   string
	Name   string
	Real   string
	Handle string
	Image  string
}

// Initial is the letter that stands for a person without a picture.
func (p BotPerson) Initial() string {
	for _, r := range p.Name {
		return strings.ToUpper(string(r))
	}
	return "?"
}

// BotStep is one row of a chat bot's settings tab. State is todo, busy,
// retry, failed, update, warn, done, optional or later (waits for a step
// before it). Open says the row stands unfolded: the step to do now and a
// row with a problem. At is what a failure belongs to. Shape changes
// whenever the row's body does, so a pull keeps a body of the same shape
// with what is typed and unfolded in it.
type BotStep struct {
	Number  int
	State   string
	Badge   string
	Summary string
	Open    bool
	At      string
}

// Shape is what decides the row's body.
func (s BotStep) Shape() string {
	return s.State + " " + strconv.FormatBool(s.Open) + " " + s.At
}

// BotCoder is the coder a chat bot's new assistants run on: Fixed the one
// picked, empty where the bot asks every time, Options the installed coders
// the page's New offers. Gone says the fixed one is not installed or not one
// the cockpit can run, Reason why for the latter, Name is what the page calls
// it.
type BotCoder struct {
	Fixed   string
	Name    string
	Gone    bool
	Reason  string
	Options []AssistantCoderOption
}

// NewBotCoder reads the fixed coder against the coders served. unusable is why
// the fixed one is installed and still not served, empty otherwise.
func NewBotCoder(fixed string, options []AssistantCoderOption, unusable string) BotCoder {
	c := BotCoder{Fixed: fixed, Name: CoderLabel(fixed), Gone: fixed != "", Reason: unusable, Options: options}
	for _, o := range options {
		if o.ID == fixed {
			c.Gone, c.Name = false, o.Label
		}
	}
	return c
}

// Runs is the coder every new assistant runs on without a question, empty
// where the bot asks.
func (c BotCoder) Runs() string {
	switch {
	case c.Fixed != "" && !c.Gone:
		return c.Name
	case len(c.Options) == 1:
		return c.Options[0].Label
	}
	return ""
}

// Missing is the state of a fixed coder that is gone.
func (c BotCoder) Missing() string {
	if c.Reason != "" {
		return "not usable"
	}
	return "not installed"
}

func (c BotCoder) missingSentence() string {
	if c.Reason != "" {
		return c.Reason
	}
	return c.Name + " is not installed."
}

// Hint says what the setting does now.
func (c BotCoder) Hint() string {
	switch {
	case len(c.Options) == 0:
		return "No coder is installed."
	case c.Gone && len(c.Options) == 1:
		return c.missingSentence() + " New assistants run on " + c.Options[0].Label + ", the only coder available."
	case c.Gone:
		return c.missingSentence() + " Until it is back, the bot asks for the coder."
	case len(c.Options) == 1:
		return "Only " + c.Options[0].Label + " is available. New assistants run on it."
	case c.Fixed != "":
		return "New assistants run on " + c.Name + "."
	}
	return "The bot asks for the coder of each new assistant, with a button per coder."
}

// Step is the coder's row of the tab. A fixed coder that is gone stands open.
func (c BotCoder) Step(number int, refused bool) BotStep {
	step := BotStep{Number: number, Open: refused}
	switch {
	case c.Gone:
		step.State, step.Badge, step.Summary, step.Open = "warn", "Not installed", c.Name, true
		if c.Reason != "" {
			step.Badge = "Not usable"
		}
	case c.Runs() != "":
		step.State, step.Badge, step.Summary = "done", "Done", c.Runs()
	case len(c.Options) == 0:
		step.State, step.Badge, step.Summary = "optional", "Optional", "No coder is installed"
	default:
		step.State, step.Badge, step.Summary = "optional", "Optional", "Ask every time"
	}
	return step
}
