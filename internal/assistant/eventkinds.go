package assistant

import (
	"fmt"
	"strings"
)

// The event sources, and the kinds each one has. A trigger names one source
// and one kind of it, and two of those kinds are umbrellas, see umbrellaKind:
// JobKindClosed stands for every way a job ends, CoderKindNews for every
// signal a coder sends.
//
// CoderKindEnded and CoderKindAsks are the two readings of a coder's signal,
// and they stay exactly that: an event carries the one it was read as, its
// headline says which, and a reaction therefore still reads what happened.
// What no trigger may name is one of them alone, see EventOptions.
//
// The umbrella over them is called news and not signal, although a signal is
// what notify passes around: signal is the installation's word for the
// mechanism, and it earned its place while it meant "whichever of the two this
// was". With nothing under it left to choose from it no longer says that,
// while news is what the cockpit already calls this very event where the user
// reads it, "Coder has news". One thing, one word, in both places.
//
// A compose run an assistant started ends in one of three ways, and ended is
// the umbrella over them the way closed is over a job's: done is a command
// that went through, failed one that started and did not, whether it exited
// non zero, timed out or was cancelled while it ran, or one approved that
// could not start, and declined a command that asked the user first and was
// never run: denied, unanswered past the bound, or lost in a restart. The
// event's target is the run, empty where none was ever started, so a terminal
// is no filter on it.
//
// A forge event is about the branch the forge service polls of a bound
// project, the one it has checked out. The end of its pipeline: done is a
// pipeline that passed, failed one that failed, and ended the umbrella over
// them and over a pipeline canceled or skipped, which no narrow kind takes.
// A review comment is a note somebody else wrote on its change request, and
// no umbrella takes it. The kinds carry what they are about in their own
// name, a forge holds more than its pipelines, and their source in front, so
// the kind is the name a surface passes, read like those of the other
// sources. The event names its project and its branch, and a trigger names
// the project it waits for.
const (
	EventJob     = "job"
	EventCoder   = "coder"
	EventCron    = "cron"
	EventCompose = "compose"
	EventForge   = "forge"

	JobKindClosed       = "closed"
	CoderKindEnded      = "ended"
	CoderKindAsks       = "asks"
	CoderKindNews       = "news"
	CronKindTick        = "tick"
	ComposeKindDone     = "done"
	ComposeKindFailed   = "failed"
	ComposeKindDeclined = "declined"
	ComposeKindEnded    = "ended"

	PipelineKindSucceeded = "forge-pipeline-succeeded"
	PipelineKindFailed    = "forge-pipeline-failed"
	PipelineKindCanceled  = "forge-pipeline-canceled"
	PipelineKindSkipped   = "forge-pipeline-skipped"
	PipelineKindEnded     = "forge-pipeline-ended"
	ReviewKindComment     = "forge-review-comment"
)

// EventOptions are the kinds a trigger may name, per source, in the order the
// CLI lists them, the page's form groups them. Every kind here is one the page
// and the CLI both offer, nothing is page only.
//
// A coder has one entry, the umbrella, and the two narrow kinds are
// deliberately not on this list. Which of the two a signal was is read off the
// coder's own hook name, and that reading does not hold everywhere: copilot
// has no hook path at all, only the terminal bell, and a bell is read as ended
// whatever it rang for. A trigger on ended alone would be a promise the
// cockpit cannot keep for every coder, so while that is so, one that fires on
// every signal is the honest answer. The classification is not dropped with
// the choice, it still decides the kind an event carries and the headline it
// is read by; it only stops deciding what a trigger may wait for. The way back
// to a choice is a bell that is classified from the coder's own record instead
// of from a hook name it never had.
var EventOptions = []EventOption{
	{Source: EventJob, Kind: string(JobDone), Label: "Job done", Help: "a job of yours closed done",
		globalHelp: "a job closed done"},
	{Source: EventJob, Kind: string(JobBlocked), Label: "Job blocked", Help: "a job of yours closed blocked",
		globalHelp: "a job closed blocked"},
	{Source: EventJob, Kind: string(JobExpired), Label: "Job expired", Help: "a job of yours ran out of checks or time",
		globalHelp: "a job ran out of checks or time"},
	{Source: EventJob, Kind: JobKindClosed, Label: "Job closed", Help: "a job of yours ended, done, blocked or expired",
		globalHelp: "a job ended, done, blocked or expired"},
	{Source: EventCoder, Kind: CoderKindNews, Label: "Coder has news", Help: "a coder's turn ended or it asks, every signal either way"},
	{Source: EventCompose, Kind: ComposeKindDone, Label: "Compose done", Help: "a compose command you started went through",
		globalHelp: "a compose command of an assistant or a global trigger went through"},
	{Source: EventCompose, Kind: ComposeKindFailed, Label: "Compose failed", Help: "a compose command you started ran and failed, timed out or was cancelled, or could not start once the user approved it",
		globalHelp: "a compose command of an assistant or a global trigger ran and failed, timed out or was cancelled, or could not start once the user approved it"},
	{Source: EventCompose, Kind: ComposeKindDeclined, Label: "Compose declined", Help: "a compose command you started never ran: the user denied it, left it unanswered, or a restart took the question",
		globalHelp: "a compose command of an assistant or a global trigger never ran: the user denied it, left it unanswered, or a restart took the question"},
	{Source: EventCompose, Kind: ComposeKindEnded, Label: "Compose ended", Help: "a compose command you started ended, done, failed or declined",
		globalHelp: "a compose command of an assistant or a global trigger ended, done, failed or declined"},
	{Source: EventForge, Kind: PipelineKindSucceeded, Label: "Pipeline succeeded", Help: "the pipeline of a project's checked out branch passed"},
	{Source: EventForge, Kind: PipelineKindFailed, Label: "Pipeline failed", Help: "the pipeline of a project's checked out branch failed"},
	{Source: EventForge, Kind: PipelineKindEnded, Label: "Pipeline ended", Help: "the pipeline of a project's checked out branch ended, passed, failed, canceled or skipped"},
	{Source: EventForge, Kind: ReviewKindComment, Label: "Review comment", Help: "somebody else commented on the change request of a project's checked out branch"},
	{Source: EventCron, Kind: CronKindTick, Label: "Schedule", Help: "a cron schedule ticks"},
}

// EventOption is one entry of that list, with what a surface calls it.
type EventOption struct {
	Source string
	Kind   string
	Label  string
	Help   string
	// globalHelp is the Help of a global trigger where that one hears more
	// than an assistant's.
	globalHelp string
}

// HelpFor is what fires the kind, for a global trigger or an assistant's.
func (k EventOption) HelpFor(global bool) string {
	if global && k.globalHelp != "" {
		return k.globalHelp
	}
	return k.Help
}

// Name is the one word the CLI and the page pass for a kind: source and kind
// joined by a dash, "job-done", the bare "cron" for the schedule, and a forge
// kind alone, "forge-pipeline-succeeded" or "forge-review-comment", which already
// carries its source.
func (k EventOption) Name() string {
	switch k.Source {
	case EventCron:
		return EventCron
	case EventForge:
		return k.Kind
	}
	return k.Source + "-" + k.Kind
}

// ParseEventOption reads the word back. It takes the joined form and, for the
// page's selects, the source and kind apart.
func ParseEventOption(name string) (EventOption, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, k := range EventOptions {
		if k.Name() == name {
			return k, nil
		}
	}
	names := make([]string, 0, len(EventOptions))
	for _, k := range EventOptions {
		names = append(names, k.Name())
	}
	return EventOption{}, fmt.Errorf("No event is called %q. The events are %s.", name, strings.Join(names, ", "))
}

// EventLabel is what a surface calls a source and kind.
func EventLabel(source, kind string) string {
	for _, k := range EventOptions {
		if k.Source == source && k.Kind == kind {
			return k.Label
		}
	}
	return source + " " + kind
}
