package render

import (
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/pluginhost"
)

// The rows of the Telegram tab follow what is set up: the bot and its token
// open before the token is saved, a refusal opens the row it belongs to, the
// owner's row opens once Telegram answers, and every done row folds.
func TestTheTelegramStepsFollowWhatIsSetUp(t *testing.T) {
	owner := &BotPerson{User: "1001", Name: "Markus"}
	cases := []struct {
		name string
		data SettingsAssistantTelegramData
		want string
	}{
		{"fresh", SettingsAssistantTelegramData{}, "bot todo open, token todo open, owner later"},
		{"connecting", SettingsAssistantTelegramData{Telegram: TelegramStatus{Set: true, State: "connecting"}}, "bot done, token busy open, owner later"},
		{"token refused", SettingsAssistantTelegramData{Telegram: TelegramStatus{Set: true, State: "stopped", At: "token"}}, "bot done, token failed open, owner later"},
		{"webhook", SettingsAssistantTelegramData{Telegram: TelegramStatus{Set: true, State: "stopped", At: "bot", Bot: "cockpit_bot"}}, "bot failed open, token done, owner later"},
		{"topics off", SettingsAssistantTelegramData{Telegram: TelegramStatus{Set: true, State: "connected", Bot: "cockpit_bot", NoTopics: true}}, "bot update open, token done, owner todo open"},
		{"unreachable", SettingsAssistantTelegramData{Telegram: TelegramStatus{Set: true, State: "waiting", Bot: "cockpit_bot"}}, "bot done, token retry open, owner later"},
		{"unbound", SettingsAssistantTelegramData{Telegram: TelegramStatus{Set: true, State: "connected", Bot: "cockpit_bot"}}, "bot done, token done, owner todo open"},
		{"done", SettingsAssistantTelegramData{Telegram: TelegramStatus{Set: true, State: "connected", Bot: "cockpit_bot", Owner: owner}}, "bot done, token done, owner done"},
	}
	for _, c := range cases {
		c.data.SetTelegramSteps()
		row := func(name string, s BotStep) string {
			out := name + " " + s.State
			if s.Open {
				out += " open"
			}
			return out
		}
		s := c.data.Steps
		if got := strings.Join([]string{row("bot", s.Bot), row("token", s.Token), row("owner", s.Owner)}, ", "); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	d := SettingsAssistantTelegramData{Telegram: TelegramStatus{Set: true, State: "connected", Bot: "cockpit_bot", Owner: owner}}
	d.SetTelegramSteps()
	if d.Steps.Bot.Summary != "@cockpit_bot" || d.Steps.Owner.Summary != "Markus" {
		t.Fatalf("the summaries read %q and %q", d.Steps.Bot.Summary, d.Steps.Owner.Summary)
	}
}

// The bot row says Threaded Mode is on only for a bot Telegram named: a
// token it refused or that never reached it says nothing of the topics. The
// line is a live part, so a pull brings it to a tab that stood before.
func TestTheBotRowClaimsThreadedModeOnlyForABotTelegramNamed(t *testing.T) {
	tmpl := HTMLTemplate(func(p string) string { return p }, "test", "test", pluginhost.NewSet(nil, nil), nil)
	for _, c := range []struct {
		name string
		st   TelegramStatus
		on   bool
	}{
		{"token refused", TelegramStatus{Set: true, State: "stopped", At: "token", Error: "Telegram refused the token."}, false},
		{"connecting", TelegramStatus{Set: true, State: "connecting"}, false},
		{"unreachable", TelegramStatus{Set: true, State: "waiting", Error: "Telegram cannot be reached."}, false},
		{"connected", TelegramStatus{Set: true, State: "connected", Bot: "cockpit_bot"}, true},
	} {
		d := SettingsAssistantTelegramData{Telegram: c.st}
		d.SetTelegramSteps()
		var b strings.Builder
		if err := tmpl.ExecuteTemplate(&b, "settings_assistant_telegram_steps", d); err != nil {
			t.Fatalf("%s: render: %v", c.name, err)
		}
		if got := strings.Contains(b.String(), "Threaded Mode is on."); got != c.on {
			t.Errorf("%s: the bot row claims Threaded Mode on: %v, want %v", c.name, got, c.on)
		}
		if !strings.Contains(b.String(), `data-telegram-live="topics"`) {
			t.Errorf("%s: the bot row has no live part for its topics", c.name)
		}
	}
}
