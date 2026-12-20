package cli

import (
	"os"
	"slices"
	"strings"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/slack"
	"github.com/marein/dev-cockpit/internal/telegram"
	"github.com/marein/dev-cockpit/internal/web"
)

// slackAPIURLEnv and telegramAPIURLEnv point a dev build's bots at a fake of
// Slack's Web API and of Telegram's Bot API, the way the e2e suite runs them.
// A release build always speaks to Slack and Telegram.
const (
	slackAPIURLEnv    = "DEV_COCKPIT_SLACK_API_URL"
	telegramAPIURLEnv = "DEV_COCKPIT_TELEGRAM_API_URL"
)

// apiRoot is the root of a platform's API, the one env names in a dev build.
func apiRoot(env, fallback string, dev bool) string {
	if root := strings.TrimSpace(os.Getenv(env)); dev && root != "" {
		return root
	}
	return fallback
}

type chatBot interface {
	Start()
	Kick()
}

func newChatBots(stateDir string, dev bool, disabled []string, srv *web.Server, conversations *assistant.Service, onDone func(string)) []chatBot {
	var bots []chatBot
	if !slices.Contains(disabled, assistant.FromSlack) {
		bot := slack.New(stateDir, apiRoot(slackAPIURLEnv, slack.DefaultAPI, dev), srv.ChatAssistants(assistant.FromSlack))
		srv.SetSlack(bot)
		bots = append(bots, bot)
	}
	if !slices.Contains(disabled, assistant.FromTelegram) {
		bot := telegram.New(stateDir, apiRoot(telegramAPIURLEnv, telegram.DefaultAPI, dev), srv.ChatAssistants(assistant.FromTelegram))
		srv.SetTelegram(bot)
		bots = append(bots, bot)
	}
	conversations.SetHooks(func() {
		srv.PublishConversations()
		for _, bot := range bots {
			bot.Kick()
		}
	}, onDone)
	return bots
}
