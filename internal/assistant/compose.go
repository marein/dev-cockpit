package assistant

import (
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/approval"
	"github.com/marein/dev-cockpit/internal/statefile"
)

// ComposeReport is the end of a compose run an assistant started, as the
// docker layer reports it and the web layer hands it here: which run, what
// it ran where, how it ended, and the page that shows the whole of it. The
// assistant knows no routes, so the URL is the caller's.
type ComposeReport struct {
	Owner string
	Run   string
	// Project is the project the stack belongs to, Stack the stack's label
	// inside it, empty for the project root, Action the command's label.
	Project string
	Stack   string
	Action  string
	URL     string
	// CommandLine is what the command ran, Dir where.
	CommandLine string
	Dir         string
	// Failed covers every way the run did not go through, Reason is the
	// sentence that says why.
	Failed bool
	Reason string
	Exited bool
	Exit   int
	// Output is the tail of what the run wrote, already bounded by the
	// docker layer; the note cuts it once more to what a thread carries.
	Output string
	// Links are the addresses the stack answers on, route first and ports
	// after, handed over only for a start or a restart that went through.
	Links []ComposeLink
	// ByUser says the user ended the run themselves, a Cancel on the run
	// page: the note and the event stand, the ring does not.
	ByUser bool
}

// ComposeLink is one address a stack answers on: what a person reads and
// what the link opens. A published port's URL names no host (http://:8080), the
// thread completes it in the browser with the host the page was reached on,
// the way the compose menu does.
type ComposeLink struct {
	Address string
	URL     string
}

// markdown is the address as a link in the note. The address is escaped so
// a character Markdown reads as markup stays text, and the URL stands in
// angle brackets, which take it whole; one that cannot stand there leaves
// the address as plain text rather than a broken link.
func (l ComposeLink) markdown() string {
	label := markdownEscaper.Replace(strings.TrimSpace(l.Address))
	if l.URL == "" || strings.ContainsAny(l.URL, "<>\n\r") {
		return label
	}
	return "[" + label + "](<" + l.URL + ">)"
}

var markdownEscaper = strings.NewReplacer(
	"\\", "\\\\", "[", "\\[", "]", "\\]", "*", "\\*", "_", "\\_", "`", "\\`", "<", "\\<", ">", "\\>",
)

// composeOutputRunes bounds what a compose note quotes of the run's output.
// The docker layer hands over two kilobytes, which is a wall in a thread;
// the last lines are where a failure says its reason, and the run page has
// the rest.
const composeOutputRunes = 600

// Kind is the event kind this end publishes under, the same words the trigger
// options list.
func (r ComposeReport) Kind() string {
	if r.Failed {
		return ComposeKindFailed
	}
	return ComposeKindDone
}

// composeNoteData is what the note template is handed.
type composeNoteData struct {
	Action string
	Where  string
	Failed bool
	Reason string
	Exited bool
	Exit   int
	Output string
	Links  []string
	URL    string
}

// composeWhere is what the note calls the place a run ran: the stack inside
// its project, or the project alone for a stack at its root.
func composeWhere(project, stack string) string {
	project = strings.TrimSpace(project)
	stack = strings.TrimSpace(stack)
	switch {
	case project == "" && stack == "":
		return "the project"
	case stack == "":
		return project
	case project == "":
		return stack
	}
	return stack + " in " + project
}

// composeHeadline is the one line a compose note is read by: what happened,
// the command and where, "Compose done: Compose up on shop". The note's text
// says where with the same preposition and leaves the command out, the
// headline and the notification's identifier already name it.
func composeHeadline(report ComposeReport) string {
	word := "done"
	if report.Failed {
		word = "failed"
	}
	return "Compose " + word + ": " + strings.TrimSpace(report.Action) + " on " + composeWhere(report.Project, report.Stack)
}

// composeNote is the text of the note, rendered like the reports a check
// ends in.
func composeNote(report ComposeReport) string {
	output := strings.TrimSpace(report.Output)
	if utf8.RuneCountInString(output) > composeOutputRunes {
		runes := []rune(output)
		output = "…" + string(runes[len(runes)-composeOutputRunes:])
	}
	// A fence inside the quoted output would end the block early; the
	// output is a quote and never markup, so its fences are blunted.
	output = strings.ReplaceAll(output, "```", "` ` `")
	// Addresses belong to a run that went through; the caller decides which
	// intents bring a stack up.
	var links []string
	if !report.Failed {
		for _, link := range report.Links {
			links = append(links, link.markdown())
		}
	}
	return strings.TrimSuffix(render("compose_note.md.tmpl", composeNoteData{
		Action: strings.TrimSpace(report.Action),
		Where:  composeWhere(report.Project, report.Stack),
		Failed: report.Failed,
		Reason: report.Reason,
		Exited: report.Exited,
		Exit:   report.Exit,
		Output: output,
		Links:  links,
		URL:    report.URL,
	}), "\n")
}

// RecordCompose writes the end of a compose run into the thread of the
// assistant that started it, the way recordWake writes a check's report: one
// note, announced on the thread's own frame so an open page appends it, and
// published as an event so a trigger on it fires, in the owner's thread and
// nowhere else. It rings the user through onDone like a check's report does,
// as news of the assistant's thread: the run went on in the background and
// its end is what the user waits for. An end the user made themselves
// (ByUser) rings nobody, it is news only to the thread. The project's docker
// notification stays off for it, the thread's is the one. Returns the message
// id, empty when the owner is gone.
//
// The docker layer reports an end again that it could not write down as
// reported before the process died. The note is then in the thread already
// and stays the one, and the event goes out under the same name, so a trigger
// that took it passes it over and one that did not takes it now.
func (s *Service) RecordCompose(report ComposeReport) string {
	text := composeNote(report)
	note := Note{
		Source:   NoteCompose,
		Headline: composeHeadline(report),
		Verdict:  report.Kind(),
		Name:     strings.TrimSpace(report.Action),
		Project:  strings.TrimSpace(report.Project),
		Run:      report.Run,
	}
	eventID, noteID := "", ""
	if report.Run != "" {
		// A run ends once, so the run and how it ended name the event, and
		// the run alone its note.
		eventID = "compose " + report.Run + " " + report.Kind()
		noteID = statefile.DerivedID(nil, "compose", report.Run)
	}
	id, now := s.recordNote(report.Owner, noteID, note, text, report.ByUser)
	if id == "" {
		log.Printf("assistant: whoever started compose run %s is gone, dropping its report", report.Run)
		return ""
	}
	s.publishEvent(composeEvent(report, CockpitEvent{ID: eventID, Kind: report.Kind(), Time: now, Headline: note.Headline, Body: text}))
	return id
}

// composeEvent makes ev the event of that run, or of the question about one
// that never ran.
func composeEvent(report ComposeReport, ev CockpitEvent) CockpitEvent {
	ev.Source, ev.Target, ev.Owner = EventCompose, report.Run, report.Owner
	ev.facts = factsOfCompose(report, ev.Kind)
	return ev
}

// recordNote appends one note of the cockpit to the owner's thread, announces
// it on the thread's own frame and rings the user through onDone unless the
// user made the outcome themselves (byUser). It is what every end of an
// action the assistant waited on in the background writes, a compose run and
// an approval alike. Returns the message id and its stamp, an empty id
// when the owner is gone.
//
// id is the id the note is written under, derived from what ended, empty for
// a fresh one. An end that is reported a second time finds its note standing
// under that id and writes, announces and rings nothing: the answer is the
// note that stands, with the stamp it was written at.
//
// An owner that is a global trigger has no thread, its note lands in the
// trigger's history, see keepNote.
func (s *Service) recordNote(owner, id string, note Note, text string, byUser bool) (string, time.Time) {
	if id == "" {
		id = statefile.NewID()
	}
	now := s.now().UTC()
	message := Message{
		ID:        id,
		Role:      RoleCockpit,
		Content:   text,
		CreatedAt: now,
		State:     StateComplete,
		Note:      &note,
	}
	if s.events != nil {
		if kept, ok := s.events.keepNote(owner, message, byUser); ok {
			return kept.ID, kept.CreatedAt
		}
	}
	s.mu.Lock()
	c, ok := s.store.Load(owner)
	if !ok {
		s.mu.Unlock()
		return "", time.Time{}
	}
	for _, existing := range c.Messages {
		if existing.ID == id {
			s.mu.Unlock()
			return existing.ID, existing.CreatedAt
		}
	}
	c.Messages = append(c.Messages, message)
	c.UpdatedAt = now
	s.store.Save(c)
	s.mu.Unlock()

	s.hub.publish(c.ID, StreamEvent{Kind: FrameMessage, MessageID: message.ID})
	s.changed()
	if s.onDone != nil && !byUser {
		s.onDone(c.ID)
	}
	return message.ID, now
}

// ComposeApprovalEvent is what a compose approval's end publishes: failed
// where the approved run could not start, declined where it never ran. A run
// that started publishes its own end through RecordCompose.
var ComposeApprovalEvent = ApprovalEvent{
	Source: EventCompose,
	Kinds: map[string]string{
		approval.Failed:   ComposeKindFailed,
		approval.Declined: ComposeKindDeclined,
	},
}

// ComposeStarted is the outcome an approved compose command reads in the
// thread, or with history in the history of a global trigger: the run it
// started and where.
func ComposeStarted(run, action, project, stack string, history bool) string {
	return strings.TrimSuffix(render("approval_compose_started.md.tmpl", struct {
		Run, Action, Where string
		History            bool
	}{run, strings.TrimSpace(action), composeWhere(project, stack), history}), "\n")
}
