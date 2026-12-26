package assistant

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/clirun"
)

// A condition decides whether the task of a trigger starts. It is a stage of
// its own between a fire and the reaction: the fire takes the events out of
// the window onto the turn as ever, and a trigger with a condition checks that
// turn before anything is bought for it. Every kind reads the same events
// (conditionInput) and answers the same way, text to start the task, which then
// reads it, nothing or NOTHING to leave it, and an error for a condition that
// did not work. What the answer does to the trigger is decided in one place,
// decide, whatever kind gave it.
//
// A no is no fire: it counts nothing, spends no one shot, writes no line into
// a log, a thread or a history and does not mark the trigger as changed, so a
// schedule that hears one every few minutes fills none of them. Its one trace
// is the trigger's ConditionRun, which the next answer replaces.

// The kinds of a condition. A trigger has one at most.
const (
	ConditionNone   = "none"
	ConditionScript = "script"
	ConditionAI     = "ai"
)

// Condition is what a trigger checks before its task starts. It holds only
// what somebody set, so two of them are the same where they are equal.
type Condition struct {
	// Script is a whole script, its interpreter in the first line.
	Script string `json:"script,omitempty"`
	// Question is what an AI answers. Model and Effort are its own, each empty
	// for what the task runs on, see Trigger.conditionPick.
	Question string `json:"question,omitempty"`
	Model    string `json:"model,omitempty"`
	Effort   string `json:"effort,omitempty"`
}

// Kind is the kind of this condition, ConditionNone for a trigger without one.
func (c *Condition) Kind() string {
	switch {
	case c == nil:
		return ConditionNone
	case c.Script != "":
		return ConditionScript
	case c.Question != "":
		return ConditionAI
	}
	return ConditionNone
}

// ConditionName is a kind of condition as a sentence names it.
func ConditionName(kind string) string {
	if kind == ConditionAI {
		return "AI"
	}
	return kind
}

// same reports whether two triggers check the same condition.
func (c *Condition) same(other *Condition) bool {
	if c == nil || other == nil {
		return c == other
	}
	return *c == *other
}

// The outcomes of a condition.
const (
	ConditionMet    = "met"
	ConditionNotMet = "notMet"
	ConditionFailed = "failed"
)

// ConditionRun is when a trigger's condition last answered and what came out.
// Why says in a line what a failed one failed of.
type ConditionRun struct {
	At      time.Time `json:"at"`
	Outcome string    `json:"outcome"`
	Why     string    `json:"why,omitempty"`
}

// Says is what came out, in the words every surface shows, empty while the
// condition was never asked.
func (r *ConditionRun) Says() string {
	if r == nil {
		return ""
	}
	switch r.Outcome {
	case ConditionMet:
		return "met"
	case ConditionNotMet:
		return "not met"
	}
	return "failed, " + r.Why
}

// The bounds of a condition: how long a script may be and may run, how long a
// question may be, and how much of what comes back is read. The text it finds
// goes into a prompt, what it wrote to stderr into the message about its
// failure.
const (
	MaxConditionScriptBytes   = 64 << 10
	MaxConditionQuestionRunes = 4000
	ConditionTimeout          = time.Minute
	conditionOutputCap        = 64 << 10
	maxConditionFoundRunes    = 8000
	maxConditionErrorRunes    = 2000
	maxConditionWhyRunes      = 300
)

// The parts a condition is made of.
const (
	ConditionPartScript   = "script"
	ConditionPartQuestion = "question"
	ConditionPartModel    = "model"
	ConditionPartEffort   = "effort"
)

// ConditionError refuses one part of a condition, so a form can say it at the
// field of that part.
type ConditionError struct {
	Part string
	Says string
}

func (e ConditionError) Error() string { return e.Says }

// cleanCondition is a condition as it is stored, nil for one of no kind, or
// why it is refused.
func cleanCondition(c Condition) (*Condition, error) {
	question := strings.TrimSpace(strings.ReplaceAll(c.Question, "\r\n", "\n"))
	switch {
	case question == "":
		return cleanScript(c.Script)
	case strings.TrimSpace(c.Script) != "":
		return nil, errors.New("A trigger takes one condition, a script or an AI.")
	case !isText(question):
		return nil, ConditionError{ConditionPartQuestion, "The question must be UTF-8 text."}
	case utf8.RuneCountInString(question) > MaxConditionQuestionRunes:
		return nil, ConditionError{ConditionPartQuestion, fmt.Sprintf("The question is too long, at most %d characters.", MaxConditionQuestionRunes)}
	}
	model, err := CleanModel(c.Model)
	if err != nil {
		return nil, ConditionError{ConditionPartModel, err.Error()}
	}
	effort, err := CleanEffort(c.Effort)
	if err != nil {
		return nil, ConditionError{ConditionPartEffort, err.Error()}
	}
	return &Condition{Question: question, Model: model, Effort: effort}, nil
}

func isText(s string) bool { return utf8.ValidString(s) && !strings.ContainsRune(s, 0) }

func cleanScript(raw string) (*Condition, error) {
	if len(raw) > MaxConditionScriptBytes {
		return nil, ConditionError{ConditionPartScript, fmt.Sprintf("The script is too long, at most %d KB.", MaxConditionScriptBytes>>10)}
	}
	if !isText(raw) {
		return nil, ConditionError{ConditionPartScript, "The script must be UTF-8 text."}
	}
	script, err := clirun.NormalizeScript(raw)
	if err != nil {
		return nil, ConditionError{ConditionPartScript, "The first line of the script must name its interpreter, like #!/usr/bin/env bash or #!/usr/bin/env python3."}
	}
	if script == "" {
		return nil, nil
	}
	return &Condition{Script: script}, nil
}

// conditionAnswer is what a condition came back with: the text it found, empty
// for a no, or why it failed and what it wrote to stderr on the way.
type conditionAnswer struct {
	found  string
	err    error
	stderr string
}

// why is the line a failed condition leaves on its trigger.
func (a conditionAnswer) why() string {
	why := a.err.Error()
	if last := lastLine(a.stderr); last != "" {
		why += ": " + last
	}
	return truncateRunes(why, maxConditionWhyRunes)
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return oneLine(lines[len(lines)-1])
}

// conditionFound reads what a condition wrote. NOTHING on the first line is
// the no of an answer, read by the pattern a verdict is read by, and what
// stands under it is dropped. Only the first line counts: the text may quote
// strangers, and a NOTHING further down is theirs.
func conditionFound(text string) string {
	text = strings.TrimSpace(strings.ToValidUTF8(text, "\uFFFD"))
	first, _, _ := strings.Cut(text, "\n")
	if match := verdictPattern.FindStringSubmatch(first); match != nil && verdictOf(match[1]) == VerdictNothing && len(match[0]) == len(first) {
		return ""
	}
	return truncateRunes(text, maxConditionFoundRunes)
}

// Checking reports whether this trigger's condition is asked right now.
func (s Trigger) Checking() bool { return !s.CheckingSince.IsZero() }

// conditionFailing reports whether the condition failed the last time it was
// asked, which the user was told then.
func (s Trigger) conditionFailing() bool {
	return s.ConditionRun != nil && s.ConditionRun.Outcome == ConditionFailed
}

// busy reports whether a turn of this trigger is on its way, its condition or
// its reaction. One trigger has one at a time, see Reactor.fire.
func (s Trigger) busy() bool { return s.Checking() || s.Reacting() }

// begin starts the reaction on the turn this trigger holds: from here on it
// counts as fired, and a one shot is spent.
func (s *Trigger) begin(now time.Time) {
	s.CheckingSince = time.Time{}
	s.Fired++
	s.LastFiredAt = now
	s.ReactingSince = now
	if s.Once {
		s.State = TriggerDone
	}
	s.Note = "Fired for " + eventsHeadline(s.Turn.Events) + "."
	s.NoteAt = now
	s.UpdatedAt = now
}

// drop lets go of a turn no reaction starts for.
func (s *Trigger) drop() {
	s.CheckingSince = time.Time{}
	s.Turn = nil
}

// conditionRun is one check that runs in this process. done closes once it
// ended with everything it started and its answer is on the trigger.
type conditionRun struct {
	owner string
	ctx   context.Context
	end   context.CancelFunc
	done  chan struct{}
}

// startCheck asks the condition of a trigger whose turn is to be checked, off
// the reactor's lock. A script stays off the wake slots too: it is no AI turn,
// neither holds the other up. Under the reactor's lock, so there is one check
// of a trigger at a time and whoever removes the trigger finds it. left is the
// AI turn of a check the last process did not end, nil for none.
func (r *Reactor) startCheck(trigger Trigger, left *activeRun) {
	run := &conditionRun{owner: trigger.Owner, done: make(chan struct{})}
	run.ctx, run.end = context.WithCancel(context.Background())
	r.checksMu.Lock()
	r.checks[trigger.ID] = run
	r.checksMu.Unlock()
	go func() {
		defer close(run.done)
		answer := r.service.askCondition(run.ctx, trigger, left)
		if answer.err != nil {
			r.tellConditionFailed(run, trigger, answer)
		}
		r.decide(run, trigger, answer)
		r.checksMu.Lock()
		if r.checks[trigger.ID] == run {
			delete(r.checks, trigger.ID)
		}
		r.checksMu.Unlock()
		run.end()
	}()
}

// endCheck ends the check of a trigger and answers what waits for its end. A
// trigger that still stands with that turn is asked again, see decide.
func (r *Reactor) endCheck(id string) (wait func()) {
	r.checksMu.Lock()
	run := r.checks[id]
	r.checksMu.Unlock()
	if run == nil {
		return func() {}
	}
	run.end()
	return func() { <-run.done }
}

// endChecksOf ends the checks of an assistant that was deleted.
func (r *Reactor) endChecksOf(owner string) {
	r.checksMu.Lock()
	defer r.checksMu.Unlock()
	for _, run := range r.checks {
		if run.owner == owner {
			run.end()
		}
	}
}

// decide puts the answer of a condition onto its trigger. Text begins the
// reaction and stands on the turn, so a restart hands it to the task too.
// A no and a failure let the turn go and leave the trigger standing, and what
// arrived meanwhile gets its own turn once its window closed.
//
// The turn is still the trigger's until this write, so a process that dies
// before it leaves a turn to be checked, see adopt, and one that dies after it
// a reaction to be started, never both. A check that was ended from outside,
// or whose condition an edit replaced meanwhile, answers for nothing: the turn
// is checked again. One whose condition was taken away starts.
//
// The one shot that starts here gets no turn after this one, so what arrived
// while it was checked rides along, the way turnOf lets it.
func (r *Reactor) decide(run *conditionRun, checked Trigger, answer conditionAnswer) {
	now := r.now().UTC()
	r.mu.Lock()
	defer r.mu.Unlock()
	starts, again, late := false, false, false
	fresh, ok := r.triggers.Of(checked.Owner).Update(checked.ID, func(s *Trigger) bool {
		if !s.Checking() || s.Turn == nil || s.Turn.MessageID != checked.Turn.MessageID {
			return false
		}
		switch {
		case !s.ExpiresAt.IsZero() && now.After(s.ExpiresAt):
			late = true
			return false
		case s.Condition == nil:
			starts = true
		case run.ctx.Err() != nil || !s.Condition.same(checked.Condition):
			again = true
			return false
		case answer.err != nil:
			if !s.conditionFailing() {
				s.UpdatedAt = now
			}
			s.ConditionRun = &ConditionRun{At: now, Outcome: ConditionFailed, Why: answer.why()}
		case answer.found == "":
			s.ConditionRun = &ConditionRun{At: now, Outcome: ConditionNotMet}
		default:
			s.ConditionRun = &ConditionRun{At: now, Outcome: ConditionMet}
			s.Turn.Found = answer.found
			starts = true
		}
		if !starts {
			s.drop()
			return true
		}
		if s.Once {
			s.Turn.Events = joinTurns(s.Turn.Events, s.spend())
			s.BatchDue = time.Time{}
		}
		s.begin(now)
		return true
	})
	switch {
	case late:
		r.expire(fresh, now)
		return
	case again:
		r.startCheck(fresh, nil)
		return
	case !ok:
		return
	}
	r.service.changed()
	if starts {
		go r.react(fresh)
		return
	}
	r.fireDue(fresh, now)
	r.retire(fresh.Owner, fresh.ID)
}

// joinTurns puts what a one shot took after its turn left the window onto that
// turn: whole while there is room, counted past that.
func joinTurns(turn, later []CockpitEvent) []CockpitEvent {
	for _, ev := range later {
		last := turn[len(turn)-1]
		if ev.folds() || last.folds() || len(turn) >= maxTriggerPendingNotes {
			turn = foldInto(turn, ev)
			continue
		}
		turn = append(turn, ev)
	}
	return turn
}

// tellConditionFailed hands the user the message about a condition that
// failed, once until it worked again. It goes where an answer of the trigger
// goes, as one that did not arrive, and lands before the failure is on the
// trigger: a process that dies between the two fails again and finds the
// message standing under its id.
func (r *Reactor) tellConditionFailed(run *conditionRun, checked Trigger, answer conditionAnswer) {
	fresh, ok := r.triggers.Of(checked.Owner).Get(checked.ID)
	if !ok || run.ctx.Err() != nil || !fresh.Checking() || !fresh.Condition.same(checked.Condition) || fresh.conditionFailing() {
		return
	}
	if !fresh.ExpiresAt.IsZero() && r.now().After(fresh.ExpiresAt) {
		return
	}
	origin := turnOrigin(fresh)
	origin.ConditionFailed = true
	r.push(RunRecord{
		Instance:  fresh.actor(),
		Global:    fresh.Global(),
		MessageID: conditionFailureID(fresh.Turn.MessageID),
		Origin:    &origin,
	}, conditionStderr(answer.stderr), StateFailed, "The condition failed, so the task did not start: "+answer.err.Error()+". You get no more messages about it until the condition works again or is changed.")
}
