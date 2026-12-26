package assistant

import (
	"encoding/json"
	"log"
	"strings"
	"time"
)

// The facts of an event are what its source knows, field by field, for a
// condition to read: the headline and the text are written for a model and
// cannot be taken apart again. A source sets them with the event, hold writes
// them down with it, so they last through a batch window and a restart, and
// conditionInput puts them behind the type and the time. Every field stands in
// every event of its kind, empty or null where there is nothing, so a script
// never asks for one that is missing. Fields are only ever added.

// maxFactRunes bounds one text among the facts, far past what the event's own
// text quotes of it, and maxFactJobs the failed jobs of a pipeline.
const (
	maxFactRunes = 16000
	maxFactJobs  = 100
)

func factText(s string) string { return truncateRunes(strings.TrimSpace(s), maxFactRunes) }

// jobFacts is the end of a job. Result is done, blocked or expired, Coder the
// coder's CLI and Assistant who steered it.
type jobFacts struct {
	Name      string    `json:"name"`
	Project   string    `json:"project"`
	Result    string    `json:"result"`
	Report    string    `json:"report"`
	Task      string    `json:"task"`
	DoneWhen  string    `json:"doneWhen"`
	Terminal  string    `json:"terminal"`
	Coder     string    `json:"coder"`
	Assistant string    `json:"assistant"`
	Checks    int       `json:"checks"`
	SteeredAt time.Time `json:"steeredAt"`
}

func factsOfJob(job Job, verdict Verdict, report string) jobFacts {
	return jobFacts{
		Name:      job.Name,
		Project:   job.Project,
		Result:    string(verdict),
		Report:    factText(report),
		Task:      factText(job.Task),
		DoneWhen:  factText(job.DoneWhen),
		Terminal:  job.Terminal,
		Coder:     job.CoderID,
		Assistant: job.Owner,
		Checks:    job.Wakes,
		SteeredAt: job.CreatedAt.UTC(),
	}
}

// coderSignalDeleted is the signal of a coder that was deleted, beside the
// two its hooks are read as, CoderKindEnded and CoderKindAsks.
const coderSignalDeleted = "deleted"

// coderFacts is a coder's signal.
type coderFacts struct {
	Name     string `json:"name"`
	Project  string `json:"project"`
	Signal   string `json:"signal"`
	Terminal string `json:"terminal"`
	Coder    string `json:"coder"`
}

// composeFacts is the end of a compose run, or of the question about one that
// never ran. Exit is null where no command exited, Run empty where none was
// started, StartedBy the assistant or the global trigger that asked for it.
type composeFacts struct {
	Project     string      `json:"project"`
	Stack       string      `json:"stack"`
	Command     string      `json:"command"`
	CommandLine string      `json:"commandLine"`
	Directory   string      `json:"directory"`
	Result      string      `json:"result"`
	Reason      string      `json:"reason"`
	Exit        *int        `json:"exit"`
	Output      string      `json:"output"`
	Links       []linkFacts `json:"links"`
	Run         string      `json:"run"`
	Page        string      `json:"page"`
	StartedBy   string      `json:"startedBy"`
	Cancelled   bool        `json:"cancelledByUser"`
}

type linkFacts struct {
	Address string `json:"address"`
	URL     string `json:"url"`
}

func factsOfCompose(report ComposeReport, result string) composeFacts {
	facts := composeFacts{
		Project:     report.Project,
		Stack:       report.Stack,
		Command:     strings.TrimSpace(report.Action),
		CommandLine: factText(report.CommandLine),
		Directory:   report.Dir,
		Result:      result,
		Reason:      factText(report.Reason),
		Output:      factText(report.Output),
		Links:       []linkFacts{},
		Run:         report.Run,
		Page:        report.URL,
		StartedBy:   report.Owner,
		Cancelled:   report.ByUser,
	}
	if report.Exited {
		facts.Exit = &report.Exit
	}
	for _, link := range report.Links {
		facts.Links = append(facts.Links, linkFacts(link))
	}
	return facts
}

// repositoryFacts say where a forge event happened.
type repositoryFacts struct {
	Forge         string `json:"forge"`
	Host          string `json:"host"`
	Repository    string `json:"repository"`
	RepositoryURL string `json:"repositoryUrl"`
	Project       string `json:"project"`
	Branch        string `json:"branch"`
	Commit        string `json:"commit"`
}

func factsOfRepository(r ForgeRepository, project, branch, commit string) repositoryFacts {
	return repositoryFacts{Forge: r.Kind, Host: r.Host, Repository: r.Path, RepositoryURL: r.URL, Project: project, Branch: branch, Commit: commit}
}

// changeFacts is a change request, a merge request or a pull request.
type changeFacts struct {
	Number int    `json:"number"`
	Ref    string `json:"ref"`
	Title  string `json:"title"`
	State  string `json:"state"`
	Draft  bool   `json:"draft"`
	Target string `json:"target"`
	URL    string `json:"url"`
}

func factsOfChange(c ChangeRequest) *changeFacts {
	return &changeFacts{Number: c.Number, Ref: c.Ref, Title: factText(c.Title), State: c.State, Draft: c.Draft, Target: c.Target, URL: c.URL}
}

// pipelineFacts is the end of a pipeline. The change request is null on a
// branch without one, Pipeline the forge's number, empty where it has none.
type pipelineFacts struct {
	repositoryFacts
	ChangeRequest *changeFacts `json:"changeRequest"`
	Pipeline      string       `json:"pipeline"`
	URL           string       `json:"url"`
	Status        string       `json:"status"`
	FailedJobs    []jobOfForge `json:"failedJobs"`
}

type jobOfForge struct {
	Name  string `json:"name"`
	Stage string `json:"stage"`
	URL   string `json:"url"`
}

func factsOfPipeline(report PipelineReport) pipelineFacts {
	facts := pipelineFacts{
		repositoryFacts: factsOfRepository(report.Repository, report.Project, report.Branch, report.Head),
		Pipeline:        report.ID,
		URL:             report.URL,
		Status:          pipelineSaid[report.Kind].word,
		FailedJobs:      []jobOfForge{},
	}
	if report.Change != nil {
		facts.ChangeRequest = factsOfChange(*report.Change)
	}
	for _, job := range report.Failing[:min(len(report.Failing), maxFactJobs)] {
		facts.FailedJobs = append(facts.FailedJobs, jobOfForge(job))
	}
	return facts
}

// reviewFacts is a note on a change request. File is empty on the
// conversation and Line null there and on a whole file, Quote the line's text
// where the forge hands it with the note.
type reviewFacts struct {
	repositoryFacts
	ChangeRequest *changeFacts `json:"changeRequest"`
	Note          string       `json:"note"`
	URL           string       `json:"url"`
	WrittenAt     *time.Time   `json:"writtenAt"`
	Author        string       `json:"author"`
	Text          string       `json:"text"`
	File          string       `json:"file"`
	Line          *int         `json:"line"`
	Side          string       `json:"side"`
	Quote         string       `json:"quote"`
	Outdated      bool         `json:"outdated"`
	Thread        threadFacts  `json:"thread"`
}

// threadFacts is the thread a note stands in. ID is what forge-thread-reply
// takes, empty where the forge takes no reply, Opener who began it where the
// note is a reply.
type threadFacts struct {
	ID         string `json:"id"`
	Reply      bool   `json:"reply"`
	Opener     string `json:"opener"`
	Resolved   bool   `json:"resolved"`
	Resolvable bool   `json:"resolvable"`
}

func factsOfReview(report ReviewReport) reviewFacts {
	facts := reviewFacts{
		repositoryFacts: factsOfRepository(report.Repository, report.Project, report.Branch, report.Head),
		ChangeRequest:   factsOfChange(report.Change),
		Note:            report.Note,
		URL:             report.URL,
		Author:          report.Author,
		Text:            factText(report.Body),
		File:            report.Path,
		Side:            report.Side,
		Quote:           factText(report.Quote),
		Outdated:        report.Outdated,
		Thread:          threadFacts{ID: report.Thread, Reply: report.Reply, Opener: report.Opener, Resolved: report.Resolved, Resolvable: report.Resolvable},
	}
	if !report.Written.IsZero() {
		written := report.Written.UTC()
		facts.WrittenAt = &written
	}
	if report.Line > 0 {
		facts.Line = &report.Line
	}
	return facts
}

// cronFacts is a tick of a schedule, LocalTime the tick on its own clock.
type cronFacts struct {
	Schedule  string `json:"schedule"`
	Timezone  string `json:"timezone"`
	LocalTime string `json:"localTime"`
}

// eventHead opens every event a condition reads.
type eventHead struct {
	Type     string    `json:"type"`
	Time     time.Time `json:"time"`
	Headline string    `json:"headline"`
}

// writtenFacts stand in for the facts of an event that was stored without
// any, by the release before them: what that release kept of it.
type writtenFacts struct {
	Text     string `json:"text"`
	Project  string `json:"project,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Terminal string `json:"terminal,omitempty"`
	Run      string `json:"run,omitempty"`
}

// countFacts is what is left of the events a full window only counted: Count
// of them came under this headline, and nothing else of them is known.
type countFacts struct {
	Count int `json:"count"`
}

// conditionInput is what a condition reads: a JSON object, so that more can
// stand beside the events later without breaking a script. lastRun is
// Trigger.lastRun, left out before the first run that came through. Its events
// are those of the turn, always a list, the oldest first, those a full window
// only counted behind them, one entry for each headline. trigger names the type
// of a counted event that was stored without its own.
func conditionInput(trigger Trigger, events []CockpitEvent) []byte {
	list := []json.RawMessage{}
	add := func(head eventHead, facts any) {
		entry, err := joined(head, facts)
		if err != nil {
			log.Printf("assistant: the facts of an event of trigger %s are left out: %v", trigger.ID, err)
			entry, _ = json.Marshal(head)
		}
		list = append(list, entry)
	}
	for _, ev := range events {
		head := eventHead{Type: eventTypeName(ev.Source, ev.Kind), Time: ev.Time.UTC(), Headline: oneLine(ev.Headline)}
		switch {
		case ev.folds():
			for _, f := range ev.Folded {
				name, last := f.Type, f.LastAt
				if name == "" {
					name = eventTypeName(trigger.Source, trigger.Kind)
				}
				if last.IsZero() {
					last = ev.Time
				}
				add(eventHead{Type: name, Time: last.UTC(), Headline: f.Headline}, countFacts{Count: f.Count})
			}
		case len(ev.Facts) > 0:
			add(head, ev.Facts)
		default:
			facts := writtenFacts{Text: ev.Body, Project: ev.Project, Branch: ev.Branch}
			switch ev.Source {
			case EventJob, EventCoder:
				facts.Terminal = ev.Target
			case EventCompose:
				facts.Run = ev.Target
			}
			add(head, facts)
		}
	}
	data, err := json.Marshal(struct {
		LastRun string            `json:"lastRun,omitempty"`
		Events  []json.RawMessage `json:"events"`
	}{trigger.lastRun(), list})
	if err != nil {
		return []byte(`{"events":[]}` + "\n")
	}
	return append(data, '\n')
}

// joined writes two objects as one, the fields of head first.
func joined(head, facts any) (json.RawMessage, error) {
	front, err := json.Marshal(head)
	if err != nil {
		return nil, err
	}
	rest, err := json.Marshal(facts)
	if err != nil {
		return nil, err
	}
	if len(rest) <= len("{}") {
		return front, nil
	}
	return append(append(front[:len(front)-1], ','), rest[1:]...), nil
}

// eventTypeName is the name the CLI has for an event's kind. A kind no trigger
// can name has the one of the kind that stands over it: a coder's every
// signal is coder-news, a canceled pipeline forge-pipeline-ended.
func eventTypeName(source, kind string) string {
	for _, k := range []string{kind, umbrellaKind(source, kind)} {
		for _, option := range EventOptions {
			if option.Source == source && option.Kind == k {
				return option.Name()
			}
		}
	}
	return EventOption{Source: source, Kind: kind}.Name()
}
