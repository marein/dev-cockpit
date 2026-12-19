package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/slack"
	"github.com/marein/dev-cockpit/internal/telegram"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// installed are the coders a test installs, by id.
type installed []string

func (c installed) Available() []assistant.CoderInfo {
	var out []assistant.CoderInfo
	for _, id := range c {
		out = append(out, assistant.CoderInfo{ID: id, Label: render.CoderLabel(id)})
	}
	return out
}

// Each bot's tab has a Coder row: Ask every time until a coder the page's
// New offers is saved, a coder that is not installed refused at its field.
// A fixed coder that is gone stays picked, the row stands open and says the
// bot asks, or runs on the only coder left.
func TestTheBotTabsKeepTheCoderOfNewAssistants(t *testing.T) {
	r, s := modelSettingsServer(t)
	s.bus = eventbus.New()
	use := func(coders installed) {
		dir := t.TempDir()
		conversations, _, err := assistant.New(dir, coders, assistant.Cockpit{StateDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		s.assistants = conversations
	}
	use(installed{"claude", "codex", "copilot"})
	s.SetSlack(slack.New(s.cfg.StateDir, "http://127.0.0.1:1", s.ChatAssistants(assistant.FromSlack)))
	s.SetTelegram(telegram.New(s.cfg.StateDir, "http://127.0.0.1:1", s.ChatAssistants(assistant.FromTelegram)))
	r.GET(slackSettingsPath, s.handleSettingsAssistantSlack)
	r.POST(slackSettingsPath, s.handleSettingsAssistantSlackSave)
	r.GET(telegramSettingsPath, s.handleSettingsAssistantTelegram)
	r.POST(telegramSettingsPath, s.handleSettingsAssistantTelegramSave)
	r.GET(telegramSettingsPath+"/status", s.handleSettingsAssistantTelegramStatus)

	for _, path := range []string{slackSettingsPath, telegramSettingsPath} {
		prefix := strings.TrimPrefix(path, "/settings/assistant/")
		page := getPage(t, r, path)
		for _, want := range []string{`data-` + prefix + `-step="coder" data-` + prefix + `-state="optional"`, `<option value="">Ask every time</option>`, `<option value="codex">Codex</option>`, "The bot asks for the coder of each new assistant"} {
			if !strings.Contains(page, want) {
				t.Fatalf("%s lacks %q", path, want)
			}
		}
		rec := postForm(t, r, path, url.Values{"form": {"coder"}, "coder": {"gemini"}})
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "That coder is not installed.") || !strings.Contains(rec.Body.String(), `id="`+prefix+`-coder-error"`) {
			t.Fatalf("%s took a coder that is not installed: %d", path, rec.Code)
		}
	}
	if rec := postForm(t, r, slackSettingsPath, url.Values{"form": {"coder"}, "coder": {"codex"}}); rec.Code != http.StatusSeeOther || s.slack.Coder() != "codex" {
		t.Fatalf("a save answered %d, the coder is %q", rec.Code, s.slack.Coder())
	}
	if s.telegram.Coder() != "" {
		t.Fatal("Slack's coder changed Telegram's")
	}
	if page := getPage(t, r, slackSettingsPath); !strings.Contains(page, `<option value="codex" selected>Codex</option>`) || !strings.Contains(page, `data-slack-state="done"`) || !strings.Contains(page, "New assistants run on Codex.") {
		t.Fatal("the saved coder does not show")
	}
	if rec := postForm(t, r, telegramSettingsPath, url.Values{"form": {"coder"}, "coder": {"copilot"}}); rec.Code != http.StatusSeeOther || s.telegram.Coder() != "copilot" {
		t.Fatalf("a save answered %d", rec.Code)
	}

	use(installed{"claude", "codex"})
	fragment := getPage(t, r, telegramSettingsPath+"/status")
	for _, want := range []string{`data-telegram-step="coder" data-telegram-state="warn"`, `<option value="copilot" selected>Copilot, not installed</option>`, "Copilot is not installed. Until it is back, the bot asks for the coder.", `class="collapse show" id="telegram-step-coder"`} {
		if !strings.Contains(fragment, want) {
			t.Fatalf("the gone coder lacks %q", want)
		}
	}
	if rec := postForm(t, r, telegramSettingsPath, url.Values{"form": {"coder"}, "coder": {"copilot"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("keeping the gone coder answered %d", rec.Code)
	}
	use(installed{"claude"})
	if page := getPage(t, r, telegramSettingsPath); !strings.Contains(page, "Copilot is not installed. New assistants run on Claude, the only coder installed.") {
		t.Fatal("one coder left does not say it is used")
	}
	if rec := postForm(t, r, telegramSettingsPath, url.Values{"form": {"coder"}, "coder": {""}}); rec.Code != http.StatusSeeOther || s.telegram.Coder() != "" {
		t.Fatalf("Ask every time answered %d", rec.Code)
	}
	if page := getPage(t, r, telegramSettingsPath); !strings.Contains(page, "Only Claude is installed. New assistants run on it.") || !strings.Contains(page, `data-telegram-state="done"`) {
		t.Fatal("one coder does not say it is used")
	}
}
