package slack

import (
	"net/url"
	"os"
	"strings"
)

// CreateLink opens Slack's new app from a manifest with Manifest filled in.
// A space goes as %20, which every reader of a query decodes, a plus sign
// only a form decoder does.
func CreateLink() string {
	return "https://api.slack.com/apps?new_app=1&manifest_yaml=" + strings.ReplaceAll(url.QueryEscape(Manifest()), "+", "%20")
}

// Manifest is the Slack app every developer makes for their own cockpit:
// a bot user, Socket Mode, and the scopes and events of what the bot does,
// a direct message, a mention in a channel or a group DM, the name of a
// channel, the files of a thread, a working mark and buttons. It is named
// after this host, so the bots of a team tell apart.
func Manifest() string {
	// commands is asked for before anything uses it, so a shortcut or a
	// slash command a later version adds needs no reinstall of the app.
	const commands = "commands"
	name := appName()
	return `display_information:
  name: ` + name + `
  description: Talks to the assistants of a Dev Cockpit.
features:
  app_home:
    home_tab_enabled: false
    messages_tab_enabled: true
    messages_tab_read_only_enabled: false
  bot_user:
    display_name: ` + name + `
    always_online: true
oauth_config:
  scopes:
    bot:
      - app_mentions:read
      - channels:history
      - channels:read
      - chat:write
      - ` + commands + `
      - files:read
      - files:write
      - groups:history
      - groups:read
      - im:history
      - im:write
      - mpim:history
      - mpim:read
      - reactions:write
      - users:read
settings:
  event_subscriptions:
    bot_events:
      - app_mention
      - message.im
      - message.mpim
  interactivity:
    is_enabled: true
  org_deploy_enabled: false
  socket_mode_enabled: true
  token_rotation_enabled: false
`
}

// appName is the host's name in what Slack takes for one: lower case
// letters, digits and dashes, with -cockpit behind it, at most 35 long.
func appName() string {
	host, _ := os.Hostname()
	host, _, _ = strings.Cut(strings.ToLower(host), ".")
	var b strings.Builder
	for _, r := range host {
		if b.Len() == 26 {
			break
		}
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
		case r == '-' || r == '_':
			b.WriteByte('-')
		}
	}
	name := strings.Trim(b.String(), "-")
	if name == "" {
		return "dev-cockpit"
	}
	return name + "-cockpit"
}
