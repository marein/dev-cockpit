package assistant

import (
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
)

// An event is one thing that happened in the cockpit that an assistant may
// react to. The type is small on purpose and open on purpose: a source that
// wants to be reacted to publishes one line, and the reactor does the rest,
// the matching, the bounds, the reaction and its answer. The sources so far
// are a job's end, a coder's signal out of the notify inbox, a cron tick, the
// end of a compose run, and on a forge the end of a pipeline and a note on a
// change request.
type CockpitEvent struct {
	// ID names the event at its source, apart from every other event there
	// ever is: the entry of the notify inbox a coder's signal came in, a
	// compose run and how it ended, a pipeline and its final status, a review
	// note, a schedule and the tick that fell due. A source that cannot know
	// whether the reactor got an event hands it again under the same name, and
	// a trigger takes it once, see Trigger.hold. The time an event arrived is
	// no name. A job's end is named by its terminal and when it closed, and a
	// signal without a record behind it, a bell, by nothing: it is never handed
	// twice.
	ID     string `json:"id,omitempty"`
	Source string `json:"source"`
	Kind   string `json:"kind"`
	// Target is what the event is about: the terminal of a job or a coder, the
	// trigger of a cron tick.
	Target string    `json:"target,omitempty"`
	Time   time.Time `json:"time"`
	// Headline is the one line a reaction is read by, Body the rest of it.
	Headline string `json:"headline"`
	Body     string `json:"body,omitempty"`
	// Owner is the assistant the event belongs to, a job's owner, so only that
	// assistant's triggers see it. Empty is everybody's, a coder's signal is.
	Owner string `json:"owner,omitempty"`
	// Project is the project a job or a forge event is about, Branch the
	// branch of a forge event.
	Project string `json:"project,omitempty"`
	Branch  string `json:"branch,omitempty"`
	// Message is the report a job's end wrote into its owner's thread, under
	// the id the chat names it by. It is read off the job with the event and
	// never stored.
	Message string `json:"-"`
	// Facts are the event's fields for a condition, see eventfacts.go. The
	// source sets facts, and hold writes them down with the event. An event of
	// the release before has none.
	Facts json.RawMessage `json:"facts,omitempty"`
	facts any
	// Folded makes this entry a fold: the events a full window, or the one
	// turn of a one shot, had no room for, counted by their headline, see
	// fold. Headline and Body then say the same in words.
	Folded []FoldedEvents `json:"folded,omitempty"`
	// was is the key a job's terminal was steered under where it took another
	// id since, see Job.MovedFrom. It is read off the job with the event and
	// never stored.
	was string
}

// FoldedEvents counts the events of one headline that a fold took without
// their text. Type is what the CLI calls their kind and LastAt when the last of
// them happened, neither of which a fold of the release before carries.
type FoldedEvents struct {
	Headline string    `json:"headline"`
	Count    int       `json:"count"`
	Type     string    `json:"type,omitempty"`
	LastAt   time.Time `json:"lastAt,omitzero"`
}

// folds reports whether this entry is the fold of a window.
func (ev CockpitEvent) folds() bool { return len(ev.Folded) > 0 }

// count is how many events this entry stands for: itself, or what it folds.
func (ev CockpitEvent) count() int {
	if !ev.folds() {
		return 1
	}
	n := 0
	for _, f := range ev.Folded {
		n += f.Count
	}
	return n
}

// countEvents is how many events a window or a turn holds, the folded ones
// counted.
func countEvents(events []CockpitEvent) int {
	n := 0
	for _, ev := range events {
		n += ev.count()
	}
	return n
}

// written is the event with its facts written down, as it is stored.
func (ev CockpitEvent) written() CockpitEvent {
	if ev.facts == nil {
		return ev
	}
	facts, err := json.Marshal(ev.facts)
	if err != nil {
		log.Printf("assistant: the facts of %q cannot be stored: %v", ev.Headline, err)
	}
	ev.Facts, ev.facts = facts, nil
	return ev
}

// lines are the counts this entry adds to a fold: its own where it is one
// already, else the one of the event it is.
func (ev CockpitEvent) lines() []FoldedEvents {
	if ev.folds() {
		return ev.Folded
	}
	return []FoldedEvents{{
		Headline: truncateRunes(oneLine(ev.Headline), maxFoldedHeadlineRunes),
		Count:    1,
		Type:     eventTypeName(ev.Source, ev.Kind),
		LastAt:   ev.Time,
	}}
}

// label is what the kind of a line's events is called. A line of a fold that is
// itself counted knows its kind by its type alone.
func (f FoldedEvents) label(from CockpitEvent) string {
	if !from.folds() {
		return EventLabel(from.Source, from.Kind)
	}
	if option, err := ParseEventOption(f.Type); err == nil {
		return option.Label
	}
	return "More events"
}

// fold counts one more event on a fold, under its headline: a coder that
// reports forty times is one line that says so. The lines are
// bounded like everything a trigger keeps, so past maxTriggerPendingNotes
// headlines an event is counted under what its kind is called, of which a
// trigger takes a handful at most. The fold is written out in words on every
// change, as an event like any other with a headline and a text: that is what
// a turn reads of it, and what a binary of the release before reads, which
// knows no folds and spends the entry as the event it looks like.
func (ev *CockpitEvent) fold(taken CockpitEvent) {
	line := func(name string) int {
		return slices.IndexFunc(ev.Folded, func(f FoldedEvents) bool { return f.Headline == name })
	}
	for _, more := range taken.lines() {
		at := line(more.Headline)
		if at < 0 && len(ev.Folded) >= maxTriggerPendingNotes {
			more.Headline = more.label(taken)
			at = line(more.Headline)
		}
		if at < 0 {
			ev.Folded = append(ev.Folded, more)
			continue
		}
		ev.Folded[at].Count += more.Count
		if more.LastAt.After(ev.Folded[at].LastAt) {
			ev.Folded[at].LastAt = more.LastAt
		}
	}

	total := ev.count()
	ev.Headline = fmt.Sprintf("%d more event%s arrived than there was room for, counted here without their text", total, plural(total))
	var b strings.Builder
	for i, f := range ev.Folded {
		if i > 0 {
			b.WriteString("\n")
		}
		if f.Count == 1 {
			b.WriteString("- " + f.Headline)
		} else {
			fmt.Fprintf(&b, "- %d times: %s", f.Count, f.Headline)
		}
	}
	ev.Body = b.String()
}

// foldInto counts one more event on the fold of a window or a turn. The fold
// is the last entry, and is made here where there is none yet.
func foldInto(events []CockpitEvent, ev CockpitEvent) []CockpitEvent {
	if n := len(events); n == 0 || !events[n-1].folds() {
		events = append(events, CockpitEvent{Source: ev.Source, Time: ev.Time})
	}
	events[len(events)-1].fold(ev)
	return events
}

// maxEventBodyRunes bounds what one event carries into a prompt. A job's
// report is a few sentences; the bound is for the day a source hands over a
// screen.
const maxEventBodyRunes = 4000

func eventBody(body string) string {
	return truncateRunes(strings.TrimSpace(body), maxEventBodyRunes)
}

// Names are what tell this event apart from every other, the way the
// account of a trigger does, see Trigger.took: a job's end by its terminal
// and when it closed, also under the key the terminal was steered under
// where it took another id since, a job's start by its terminal and when it
// was steered, every other event by the ID its source gave it. An event its
// source named nothing has no name, it is never handed twice.
func (ev CockpitEvent) Names() []string {
	if ev.Source != EventJob {
		if ev.ID == "" {
			return nil
		}
		return []string{ev.ID}
	}
	at := " " + ev.Time.UTC().Format(time.RFC3339Nano)
	if ev.Kind == JobKindSteered {
		return []string{"job " + JobKindSteered + " " + ev.Target + at}
	}
	names := []string{"job " + ev.Target + at}
	if ev.was != "" {
		names = append(names, "job "+ev.was+at)
	}
	return names
}
