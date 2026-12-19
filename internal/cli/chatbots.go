package cli

import (
	"os"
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

// newChatBots builds the Slack and the Telegram bot on the assistants as the
// page drives them. Every change of an assistant's thread kicks both, beside
// the open lists.
func newChatBots(stateDir string, dev bool, srv *web.Server, conversations *assistant.Service, onDone func(string)) (*slack.Service, *telegram.Service) {
	slackBot := slack.New(stateDir, apiRoot(slackAPIURLEnv, slack.DefaultAPI, dev), srv.ChatAssistants(assistant.FromSlack))
	srv.SetSlack(slackBot)
	telegramBot := telegram.New(stateDir, apiRoot(telegramAPIURLEnv, telegram.DefaultAPI, dev), srv.ChatAssistants(assistant.FromTelegram))
	srv.SetTelegram(telegramBot)
	conversations.SetHooks(func() {
		srv.PublishConversations()
		slackBot.Kick()
		telegramBot.Kick()
	}, onDone)
	return slackBot, telegramBot
}
