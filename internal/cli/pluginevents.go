package cli

import (
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/notify"
	"github.com/marein/dev-cockpit/plugin"
)

// pluginEvent is an event the way the plugins get it. The outbox gives it
// its ID and its Seq.
func pluginEvent(ev assistant.CockpitEvent) plugin.Event {
	return plugin.Event{
		Source: ev.Source, Kind: ev.Kind, Target: ev.Target, Time: ev.Time,
		Headline: ev.Headline, Body: ev.Body, Project: ev.Project, Branch: ev.Branch,
		Assistant: ev.Owner, Message: ev.Message,
	}
}

// pluginSkipped rings the bell for an event a compiled plugin's handler
// skipped, at the plugin, once per plugin and event: a process that died
// before the plugin's cursor moved past the event skips it again.
func pluginSkipped(notifier *notify.Service) func(id string, ev plugin.Event, failure string) {
	return func(id string, ev plugin.Event, failure string) {
		info := notify.TargetInfo{Name: id, URL: "/settings/plugins#plugin-" + id, Failed: true}
		info.Title, info.Detail = skipNews(id, ev, failure)
		notifier.AddResolvedOnce(notify.PluginTarget(id), info, "skipped "+id+" "+ev.ID)
	}
}

// targetStands is what the startup prune keeps of the targets that name no
// terminal: a plugin's while it is installed, a global trigger's while its
// directory stands and an assistant's until it is deleted for certain.
func targetStands(target string, installed, triggerGone, gone func(id string) bool) bool {
	if id, ok := notify.PluginTargetID(target); ok {
		return installed(id)
	}
	if id, ok := notify.TriggerTargetID(target); ok {
		return !triggerGone(id)
	}
	return !gone(target)
}
