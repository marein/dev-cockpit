package render

import (
	"strings"
	"testing"
)

// The icon alone says that a global trigger runs, a waiting approval keeps its
// badge. An assistant's trigger keeps its own word.
func TestTheIconOfAGlobalTriggerSaysItRuns(t *testing.T) {
	trigger := AssistantTriggerView{ID: "one", Heading: "Nightly", State: "open", Open: true, Coder: "Claude", Reacting: 1760443200123}
	row := renderPart(t, "global_trigger_row.gohtml", GlobalTriggerRow{Trigger: trigger, Asks: true})
	if strings.Contains(row, "Running</span>") || !strings.Contains(row, "data-trigger-asks>Asks</span>") {
		t.Errorf("the row reads %s", row)
	}
	card := renderPart(t, "global_trigger_parts.gohtml", GlobalTriggerData{Trigger: trigger})
	for name, html := range map[string]string{"row": row, "card": card} {
		if !strings.Contains(html, `role="img" title="Running" aria-label="Running"`) {
			t.Errorf("the icon of the %s does not say Running", name)
		}
	}
	trigger.Coder = ""
	own := renderPart(t, "assistant_triggers_list.gohtml", AssistantTriggersData{Triggers: []AssistantTriggerView{trigger}})
	if !strings.Contains(own, `title="Reacting" aria-label="Reacting"`) {
		t.Error("the icon of an assistant's trigger changed its word")
	}
}
