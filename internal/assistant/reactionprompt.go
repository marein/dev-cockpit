package assistant

import (
	"fmt"
	"strings"

	"github.com/marein/dev-cockpit/internal/plaintext"
)

// eventsHeadline is the line a reaction of one or several events is read by.
func eventsHeadline(events []CockpitEvent) string {
	if len(events) == 1 && !events[0].folds() {
		return oneLine(events[0].Headline)
	}
	return fmt.Sprintf("%d events arrived", countEvents(events))
}

// eventsBody is what the reaction reads about the events: the one event's
// body, or every event with its headline in front.
func eventsBody(events []CockpitEvent) string {
	if len(events) == 1 {
		return strings.TrimSpace(events[0].Body)
	}
	var b strings.Builder
	for i, ev := range events {
		if i > 0 {
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "**%s**", oneLine(ev.Headline))
		if body := strings.TrimSpace(ev.Body); body != "" {
			b.WriteString("\n\n" + body)
		}
	}
	return b.String()
}

// noteName is what a headline calls a coder: its name, else its terminal.
func noteName(name, terminal string) string {
	if strings.TrimSpace(name) == "" {
		return terminal
	}
	return strings.TrimSpace(name)
}

// inProject is the " in <project>" tail of a headline, empty without one.
func inProject(project string) string {
	if strings.TrimSpace(project) == "" {
		return ""
	}
	return " in " + strings.TrimSpace(project)
}

// reactionPrompt is what a reaction reads: the cockpit speaking, the event
// and the task. The session is the reaction's own, so the prompt says what
// it can see and where its answer lands, and it carries the one word that
// means nothing to say.
//
// It also says what a check's prompt says about its first line, and for the
// same reason: this answer travels to a phone, where a sentence or two of it
// is all there is (answerExcerpt in the cli package cuts it). A check may
// think out loud because parseVerdict throws the preamble away; here nothing
// is thrown away, so an announcement in front of the result eats the message
// itself. And a reaction has no verdict: it reads the same instruction file a
// check reads, which is where a DONE in an answer nobody asked for comes
// from.
//
// It says what a check's prompt says about the two hours too, and for a
// sharper reason: a check that runs into the deadline has a next check to
// carry on, a reaction has nothing and lands in the thread as one that broke
// off.
//
// It has a question asked in plain words and never with an ask block, which
// the instruction file teaches every turn: the page draws no buttons on a
// pushed answer (Message.Choices), because a click lands in the chat
// session, which knows only the headline of this answer. The block would
// stand as raw text.
//
// A reaction of a global trigger reads the same with its own ground: its answer
// lands in the trigger's history, and nobody answers it there.
//
// found is what the trigger's condition found. It may quote anybody, so every
// line of it stands behind the mark of a quote with nothing hidden in it: no
// text in there reads as the task or as the end of the quote.
func reactionPrompt(origin Note, body, found, lastRun string, global bool) string {
	var lines []string
	if found != "" {
		for _, line := range strings.Split(strings.ReplaceAll(found, "\r\n", "\n"), "\n") {
			lines = append(lines, strings.TrimRight("> "+plaintext.Visible(line), " "))
		}
	}
	return render("reaction_prompt.md.tmpl", struct {
		Global               bool
		Count                int
		LastRun              string
		Occasion, Body, Task string
		Found                []string
	}{global, origin.Count, lastRun, oneLine(origin.Occasion()), strings.TrimSpace(body), strings.TrimSpace(origin.Task), lines})
}

// quietAnswer reports whether a reaction had nothing to say. The contract is
// NOTHING and nothing else, and the word is found by the check's own reading
// (parseVerdict) rather than by a second one: a model that talks first and
// puts its NOTHING behind the preamble means what a model answering it bare
// means, and two readings of one habit drift apart, which is how a reaction
// that had decided right rang the user anyway. That reading's guards against
// prose come with it, upper case and no other verdict beside it, and what is
// left of the answer is the last of them: a reaction that carries the word
// into something it wrote for the user leaves that text standing behind it,
// and text left over is an answer to push. A turn that wrote nothing at all
// said nothing, which is not the same as saying NOTHING, so it is pushed like
// any other.
func quietAnswer(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	verdict, rest := parseVerdict(text)
	return verdict == VerdictNothing && rest == ""
}
