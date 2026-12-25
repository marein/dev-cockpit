package web

import (
	"net/url"
	"slices"
	"strings"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// triggerExample is a schedule the empty area of the global triggers offers.
// It runs in any cockpit as it stands, so it names no project and no coder.
type triggerExample struct {
	id, icon, name, gives, spec string
}

var triggerExamples = []triggerExample{
	{"morning", "sun", "Morning summary", "Every day at 8:00: what got done in the last 24 hours and what waits for you.", "0 8 * * *"},
	{"evening", "power", "Evening shutdown", "Every day at 20:00: stops your Compose stacks that still run. A stop command set to ask first asks you.", "0 20 * * *"},
	{"week", "calendar-week", "Weekly review", "Every Friday at 16:00: what you worked on this week, and what it cost if the cockpit knows.", "0 16 * * 5"},
}

// triggerExampleRows are the examples as links to the form they fill in.
func triggerExampleRows() []render.GlobalTriggerExample {
	rows := make([]render.GlobalTriggerExample, 0, len(triggerExamples))
	for _, e := range triggerExamples {
		rows = append(rows, render.GlobalTriggerExample{Name: e.name, Gives: e.gives, Icon: e.icon, URL: triggerFormURL(GlobalTriggersPath, "") + "&example=" + url.QueryEscape(e.id)})
	}
	return rows
}

// fillTriggerExample puts an example on the form of a new global trigger. An
// id that names none leaves the form empty.
func fillTriggerExample(data *render.AssistantTriggerFormData, id string) {
	i := slices.IndexFunc(triggerExamples, func(e triggerExample) bool { return e.id == strings.TrimSpace(id) })
	if i < 0 {
		return
	}
	e := triggerExamples[i]
	data.Name, data.Spec, data.Task = e.name, e.spec, assistant.TriggerExampleTask(e.id)
	data.Event = assistant.EventOption{Source: assistant.EventCron, Kind: assistant.CronKindTick}.Name()
}
