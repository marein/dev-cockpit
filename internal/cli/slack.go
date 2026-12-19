package cli

import (
	"os"
	"strings"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/slack"
	"github.com/marein/dev-cockpit/internal/web"
)

// slackAPIURLEnv points a dev build's Slack bot at a fake of Slack's Web
// API, the way the e2e suite runs it. A release build always speaks to Slack.
const slackAPIURLEnv = "DEV_COCKPIT_SLACK_API_URL"

// newSlackBot builds the Slack bot on the assistants as the page drives them.
// Every change of an assistant's thread kicks it, beside the open lists.
func newSlackBot(stateDir string, dev bool, srv *web.Server, conversations *assistant.Service, onDone func(string)) *slack.Service {
	api := slack.DefaultAPI
	if root := strings.TrimSpace(os.Getenv(slackAPIURLEnv)); dev && root != "" {
		api = root
	}
	bot := slack.New(stateDir, api, srv.SlackAssistants())
	srv.SetSlack(bot)
	conversations.SetHooks(func() {
		srv.PublishConversations()
		bot.Kick()
	}, onDone)
	return bot
}
