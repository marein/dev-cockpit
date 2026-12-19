package render

import (
	"fmt"
	"testing"
)

// The rows of the Slack tab follow what is set up, never a flag of the
// browser: before the tokens the app and its tokens stand open, a failure
// opens the row it belongs to, the owner's row opens once Slack is
// connected, and with everything done only People stands open.
func TestTheSlackStepsFollowWhatIsSetUp(t *testing.T) {
	owner := &SlackPerson{User: "U0OWNER", Name: "Markus"}
	cases := []struct {
		name string
		data SettingsAssistantSlackData
		want string
	}{
		{"fresh", SettingsAssistantSlackData{}, "app todo open, tokens todo open, owner later, people later"},
		{"connecting", SettingsAssistantSlackData{Slack: SlackStatus{Set: true, State: "connecting"}}, "app done, tokens busy open, owner later, people later"},
		{"app token refused", SettingsAssistantSlackData{Slack: SlackStatus{Set: true, State: "stopped", At: "app", Bot: "eax-cockpit", Team: "Acme"}}, "app done, tokens failed open, owner later, people later"},
		{"bot token refused", SettingsAssistantSlackData{Slack: SlackStatus{Set: true, State: "stopped", At: "bot", Owner: owner}}, "app done, tokens failed open, owner done, people optional"},
		{"socket mode off", SettingsAssistantSlackData{Slack: SlackStatus{Set: true, State: "stopped", At: "settings"}}, "app failed open, tokens done, owner later, people later"},
		{"unreachable", SettingsAssistantSlackData{Slack: SlackStatus{Set: true, State: "waiting"}}, "app done, tokens retry open, owner later, people later"},
		{"owner to pick", SettingsAssistantSlackData{Slack: SlackStatus{Set: true, State: "connected"}}, "app done, tokens done, owner todo open, people later"},
		{"done", SettingsAssistantSlackData{Slack: SlackStatus{Set: true, State: "connected", Owner: owner, Invited: []SlackPerson{{Name: "Anna"}, {Name: "Ben"}}}}, "app done, tokens done, owner done, people done open"},
		{"update", SettingsAssistantSlackData{Slack: SlackStatus{Set: true, State: "connected", Lacks: "mpim:history", Owner: owner}}, "app update open, tokens done, owner done, people optional open"},
		{"refused pick", SettingsAssistantSlackData{Slack: SlackStatus{Set: true, State: "waiting"}, OwnerError: "Slack is not connected."}, "app done, tokens retry open, owner todo open, people later"},
		{"refused token", SettingsAssistantSlackData{Slack: SlackStatus{Set: true, State: "connected", Owner: owner}, AppError: "Paste the app token, it starts with xapp-."}, "app done, tokens done open, owner done, people optional open"},
	}
	for _, c := range cases {
		c.data.SetSlackSteps()
		row := func(name string, s SlackStep) string {
			if s.Open {
				return fmt.Sprintf("%s %s open", name, s.State)
			}
			return name + " " + s.State
		}
		st := c.data.Steps
		got := row("app", st.App) + ", " + row("tokens", st.Tokens) + ", " + row("owner", st.Owner) + ", " + row("people", st.People)
		if got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	d := SettingsAssistantSlackData{Slack: SlackStatus{Set: true, State: "connected", Bot: "eax-cockpit", Team: "Acme", Owner: owner, Invited: []SlackPerson{{Name: "Anna"}, {Name: "Ben"}}}}
	d.SetSlackSteps()
	if d.Steps.App.Summary != "eax-cockpit in Acme" || d.Steps.Owner.Summary != "Markus" || d.Steps.People.Badge != "2 invited" || d.Steps.People.Summary != "Anna, Ben" {
		t.Fatalf("summaries %+v", d.Steps)
	}
	off := SettingsAssistantSlackData{Slack: SlackStatus{Set: true, State: "stopped", At: "settings"}}
	off.SetSlackSteps()
	if d.Steps.Tokens.Badge != "Connected" || off.Steps.Tokens.Badge != "Done" {
		t.Fatalf("the tokens read %q while connected and %q with Socket Mode off", d.Steps.Tokens.Badge, off.Steps.Tokens.Badge)
	}
}
