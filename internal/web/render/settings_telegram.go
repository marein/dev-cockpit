package render

// SettingsAssistantTelegramData is the Telegram tab: four steps from the bot
// made at BotFather to its owner bound by a link and the coder of new
// assistants. A refused save names the field in TokenError, OwnerError or
// CoderError and never carries the token back.
type SettingsAssistantTelegramData struct {
	Page
	SettingsNav SettingsNav
	Section     string
	Telegram    TelegramStatus
	Steps       TelegramSteps
	TokenError  string
	OwnerError  string
	Coder       BotCoder
	CoderError  string
}

// TelegramStatus is how the bot stands: At names what a stop belongs to
// (token or bot), NoTopics says Telegram reports its topic mode off. Link is
// the binding link while one waits, good until LinkUntil.
type TelegramStatus struct {
	Set       bool
	State     string
	Bot       string
	Error     string
	At        string
	NoTopics  bool
	Owner     *BotPerson
	Link      string
	LinkUntil string
}

// TelegramSteps are the four rows of the tab.
type TelegramSteps struct {
	Bot   BotStep
	Token BotStep
	Owner BotStep
	Coder BotStep
}

// SetTelegramSteps derives the rows from the status and the refused fields.
// Before the token is saved the cockpit cannot see the bot, so the bot and
// its token stand open together.
func (d *SettingsAssistantTelegramData) SetTelegramSteps() {
	st := d.Telegram
	connected := st.State == "connected"
	bot := BotStep{Number: 1}
	switch {
	case !st.Set:
		bot.State, bot.Badge, bot.Open = "todo", "To do", true
	case st.At == "bot":
		bot.State, bot.Badge, bot.Open = "failed", "Failed", true
	case st.Bot != "" && st.NoTopics:
		bot.State, bot.Badge, bot.Open = "update", "Update", true
	default:
		bot.State, bot.Badge = "done", "Done"
		if st.Bot != "" {
			bot.Summary = "@" + st.Bot
		}
	}
	token := BotStep{Number: 2, Open: d.TokenError != "", At: st.At}
	switch {
	case !st.Set:
		token.State, token.Badge, token.Open = "todo", "To do", true
	case st.At == "token" || (st.State == "stopped" && st.At == ""):
		token.State, token.Badge, token.Open = "failed", "Failed", true
	case connected:
		token.State, token.Badge = "done", "Connected"
	case st.At == "bot":
		token.State, token.Badge = "done", "Done"
	case st.State == "waiting":
		token.State, token.Badge, token.Open = "retry", "Not connected", true
	default:
		token.State, token.Badge, token.Open = "busy", "Connecting", true
	}
	owner := BotStep{Number: 3, Open: d.OwnerError != ""}
	switch {
	case st.Owner != nil:
		owner.State, owner.Badge, owner.Summary = "done", "Done", st.Owner.Name
	case connected || d.OwnerError != "":
		owner.State, owner.Badge, owner.Open = "todo", "To do", true
	default:
		owner.State, owner.Badge, owner.Summary = "later", "Waiting", "Connect first."
	}
	if st.Link != "" {
		owner.At = "link"
	}
	d.Steps = TelegramSteps{Bot: bot, Token: token, Owner: owner, Coder: d.Coder.Step(4, d.CoderError != "")}
}
