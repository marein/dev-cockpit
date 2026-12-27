package web

import (
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/activity"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// assistantTriggerView is one row: what fires it, where, and where it stands.
func (s *Server) assistantTriggerView(trigger assistant.Trigger, owners bool) render.AssistantTriggerView {
	view := render.AssistantTriggerView{
		ID:       trigger.ID,
		Short:    trigger.ID,
		OwnerID:  trigger.Owner,
		Name:     trigger.Name,
		Source:   trigger.Source,
		Kind:     trigger.Kind,
		Label:    assistant.EventLabel(trigger.Source, trigger.Kind),
		Spec:     trigger.Spec,
		Timezone: trigger.Timezone,
		Task:     trigger.Task,
		Coder:    render.CoderLabel(trigger.CoderID),
		Model:    trigger.Model,
		Effort:   trigger.Effort,
		Once:     trigger.Once,
		State:    string(trigger.State),
		Open:     trigger.Open(),
		Paused:   trigger.Paused(),
		Fired:    trigger.Fired,
		Next:     triggerNextText(trigger),
		Until:    machineTime(trigger.ExpiresAt),
		Note:     trigger.Note,
		Pending:  trigger.Held(),
		Reacting: activity.Mark(trigger.ReactingSince),
		Broke:    trigger.Broke,

		Condition: conditionView(trigger),
	}
	if len(view.Short) > 8 {
		view.Short = view.Short[:8]
	}
	if trigger.Global() && trigger.Model == assistant.ModelCLI {
		view.Model = modelDefaultLabel("")
	}
	if view.Open {
		path := assistantTriggersPath
		if trigger.Global() {
			path = GlobalTriggersPath
		}
		view.EditURL = triggerFormURL(path, trigger.ID)
	}
	if owners {
		view.Owner = s.assistantName(trigger.Owner)
	}
	switch {
	case trigger.Source == assistant.EventCron:
		// The zone stands on the line with the cron fields, always, and not
		// only where it differs from the reader's own: a schedule is a
		// statement about a wall clock, the zone is half of that statement,
		// and a half that is sometimes there is read wrong when it is not.
		view.Where = strings.TrimSpace(trigger.Spec + " " + trigger.Timezone)
	case trigger.Source == assistant.EventCompose:
		// A compose event is about a run and never a terminal: it fires on
		// every compose command this assistant starts.
		view.Where = "any compose run of mine"
		if trigger.Global() {
			view.Where = "run by assistant or global trigger"
		}
	case trigger.Source == assistant.EventForge && trigger.Branch != "":
		view.Where = trigger.Branch + " in " + trigger.Project
	case trigger.Source == assistant.EventForge:
		view.Where = trigger.Project
	case len(trigger.Targets) == 0 && trigger.Source == assistant.EventJob:
		view.Where = "any job of mine"
		if trigger.Global() {
			view.Where = "any job"
		}
	case len(trigger.Targets) == 0:
		view.Where = "any coder"
	default:
		view.Where = triggerWhere(trigger)
		if len(trigger.Targets) == 1 && !trigger.Targets[0].Gone {
			// One terminal is one place to go; with several the row leads
			// nowhere, there is no such thing as opening three coders, and a
			// deleted one, which a spent trigger keeps naming, is no place.
			view.TargetURL = "/coders/" + trigger.Targets[0].Terminal
		}
	}
	// A name is the heading and pushes the event down a line; without one the
	// event is the heading, which is what a trigger always read by.
	switch {
	case view.Name != "":
		view.Heading = view.Name
	case view.Where != "":
		view.Heading = view.Label + ", " + view.Where
	default:
		view.Heading = view.Label
	}
	return view
}

// triggerNextText is the next tick of a schedule as the wall clock of its own
// zone reads it, with the zone named. It is rendered here and not handed to
// dc-time like every other moment in this app, because dc-time answers in the
// browser's zone: a schedule that says nine o'clock in Berlin would read as
// eight on a laptop in London, which is the very confusion the stored zone
// exists to end. Empty for every trigger but a schedule, which is the only
// kind that has a next tick at all.
func triggerNextText(trigger assistant.Trigger) string {
	next := triggerNext(trigger)
	if next.IsZero() {
		return ""
	}
	return next.In(trigger.Zone()).Format("2006-01-02 15:04") + " " + trigger.Timezone
}

// triggerNext is the next tick a trigger still fires on. The store works out a
// tick after every one it takes, also for a trigger that ends with the one it
// took, so a spent one and a one shot that holds its event have none. A
// condition may let that event go, so a one shot with one still has its tick. A
// paused one has none until the resume works it out again.
func triggerNext(trigger assistant.Trigger) time.Time {
	if !trigger.Standing() || (trigger.Once && trigger.Held() > 0 && trigger.Condition == nil) {
		return time.Time{}
	}
	return trigger.NextAt
}

// triggerWhere names the terminals a trigger waits for, and says which of them
// fires it: any one of them, or every one, which is the barrier. A target
// whose terminal was deleted says so, because a barrier counts it as arrived
// and the row would otherwise read as one still waiting for it.
func triggerWhere(trigger assistant.Trigger) string {
	names := make([]string, 0, len(trigger.Targets))
	for _, t := range trigger.Targets {
		name := t.Name
		if name == "" {
			name = t.Terminal
		}
		if t.Gone {
			name += " (deleted)"
		}
		names = append(names, name)
	}
	joined := strings.Join(names, ", ")
	if len(names) < 2 {
		return joined
	}
	if trigger.All {
		return "all of " + joined
	}
	return "any of " + joined
}

// triggerMode is the value the form's mode select carries for a barrier and
// for any of them.
func triggerMode(all bool) string {
	if all {
		return "all"
	}
	return "any"
}

// triggerTargets is what the JSON answer says about the terminals, one entry
// each, so `trigger-list` prints the same facts the row shows.
func triggerTargets(trigger assistant.Trigger) []gin.H {
	out := make([]gin.H, 0, len(trigger.Targets))
	for _, t := range trigger.Targets {
		out = append(out, gin.H{"terminal": t.Terminal, "name": t.Name, "met": t.Met, "gone": t.Gone})
	}
	return out
}
