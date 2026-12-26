package web

import (
	"net/http"
	"net/http/httptest"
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
		prefix := strings.TrimPrefix(path, "/settings/messengers/")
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
	if page := getPage(t, r, telegramSettingsPath); !strings.Contains(page, "Copilot is not installed. New assistants run on Claude, the only coder available.") {
		t.Fatal("one coder left does not say it is used")
	}
	if rec := postForm(t, r, telegramSettingsPath, url.Values{"form": {"coder"}, "coder": {""}}); rec.Code != http.StatusSeeOther || s.telegram.Coder() != "" {
		t.Fatalf("Ask every time answered %d", rec.Code)
	}
	if page := getPage(t, r, telegramSettingsPath); !strings.Contains(page, "Only Claude is available. New assistants run on it.") || !strings.Contains(page, `data-telegram-state="done"`) {
		t.Fatal("one coder does not say it is used")
	}
}

// An installed coder the cockpit cannot run says why wherever it is missed:
// in the read only assistant, in a bot's Coder row, to a start and to the
// model list.
func TestAnUnusableCoderSaysWhyWhereItIsMissed(t *testing.T) {
	r, s := modelSettingsServer(t)
	s.bus = eventbus.New()
	const reason = "OpenCode 1.19.0 is too old."
	s.SetUnusableCoders(map[string]string{"opencode": reason})
	dir := t.TempDir()
	conversations, _, err := assistant.New(dir, installed{"claude", "codex"}, assistant.Cockpit{StateDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	s.assistants = conversations

	if got := s.assistantBlockedReason(assistant.Instance{Summary: assistant.Summary{CoderID: "opencode"}}); got != reason+" Until then this assistant is read-only." {
		t.Fatalf("the assistant reads %q", got)
	}
	if got := s.assistantBlockedReason(assistant.Instance{Summary: assistant.Summary{CoderID: "copilot"}}); got != "The coder of this assistant is not available right now, so it is read-only." {
		t.Fatalf("a coder that is not installed reads %q", got)
	}
	coder := render.NewBotCoder("opencode", s.assistantCoderOptions(), s.unusable["opencode"])
	if got := coder.Hint(); got != reason+" Until it is back, the bot asks for the coder." {
		t.Fatalf("the bot's row reads %q", got)
	}
	if step := coder.Step(1, false); step.Badge != "Not usable" || !step.Open {
		t.Fatalf("the bot's row stands as %+v", step)
	}
	r.GET("/assistants/models", s.handleAssistantModels)
	if page := getStatus(t, r, "/assistants/models?coder=opencode", http.StatusNotFound); !strings.Contains(page, reason) {
		t.Fatalf("the model list answers %s", page)
	}
}

func getStatus(t *testing.T, r http.Handler, path string, want int) string {
	t.Helper()
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != want {
		t.Fatalf("GET %s answered %d, want %d", path, rec.Code, want)
	}
	return rec.Body.String()
}
