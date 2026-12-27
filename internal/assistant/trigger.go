package assistant

import (
	"crypto/sha256"
	"encoding/base64"
	"slices"
	"strings"
	"time"
)

// A trigger is how an assistant reacts to something instead of waiting to be
// asked: an event filter, a task, and bounds. It belongs to one assistant like
// a job does, its note and its turn land in that thread, and deleting the
// assistant drops it. The bounds are a batch window, an optional expiry and
// the one shot, and what ends a standing trigger is somebody removing it.
//
// A global trigger is the same thing under GlobalOwner: it belongs to no
// assistant, hears every assistant's events, runs in a directory of its own
// and keeps its answers in its own history.

// TriggerState is where a trigger stands.
type TriggerState string

const (
	// TriggerStanding still fires.
	TriggerStanding TriggerState = "standing"
	// TriggerPaused takes no event until it is resumed.
	TriggerPaused TriggerState = "paused"
	// TriggerDone is a one shot that fired.
	TriggerDone TriggerState = "done"
	// TriggerExpired ran past its expiry.
	TriggerExpired TriggerState = "expired"
)

// The batch window a trigger starts on: half a minute, long enough that two
// jobs closing on one signal become one turn and short enough that a single
// event does not read as ignored. A schedule has none, a tick is never seconds
// from the next one and a window would only delay it.
const (
	DefaultTriggerBatch    = 30 * time.Second
	maxTriggerTaskRunes    = maxTaskRunes
	maxTriggersPerOwner    = 50
	maxTriggerPendingNotes = 20
)

// The bounds of what a trigger keeps of the events it took. One turn reads
// maxTriggerPendingNotes of them whole. The window holds one more turn's
// worth behind those, so a burst of reports is read whole by the turn after;
// what arrives at a window that full is folded: counted under its headline,
// without its text, see Trigger.hold. So is what the one turn of a one shot
// has no room for, see turnOf. A fold names maxTriggerPendingNotes
// headlines and counts every further one under what its kind is called, so
// the window is bounded on disk and in the prompt whatever arrives, and no
// event leaves it uncounted. maxTriggerTakenKeys is how many events of the
// sources that keep no record of their own a trigger remembers having taken.
const (
	maxTriggerWindowNotes  = 2 * maxTriggerPendingNotes
	maxFoldedHeadlineRunes = 200
	maxTriggerTakenKeys    = 100
)

// MaxTriggerNameRunes is how long a trigger's name may be. It is the 32 a
// coder's label is cut to (coder.TitleRunes) and it fits the row it stands
// in: what the head line leaves the name, after the icon in front of it and
// the fold control behind it, is 330px in the inline aside at its full 420px,
// 290px in the 380px one a 1280 window gives it, and 275px in the phone's
// sheet at 390px, which at the row's own 14px is over 40 runes of ordinary
// prose even on the narrowest screen that matters. It had 71px less while a
// state badge and a working icon still stood behind the name, and exactly 32
// fitted then; the room the icon gave back is slack and not a new cap, one
// number for a name wherever the cockpit shows one. A name past it is refused
// rather than cut, because a name a person typed is theirs; a label the
// cockpit picks for itself goes through FitTriggerName.
const MaxTriggerNameRunes = 32

// FitTriggerName answers a label the cockpit picked itself as a name a
// trigger may carry, empty where it is longer than one may be. The cockpit
// names the trigger it wires in `coder-new --then` after the coder that
// trigger waits for, and a session name past the cap must cost that sequel
// nothing: no name is what every trigger falls back to anyway, and the row
// then reads by the event. What a person types is refused instead, see
// applyTrigger: that name is theirs and cutting it would put words in their
// mouth.
func FitTriggerName(label string) string {
	label = strings.Join(strings.Fields(label), " ")
	if len([]rune(label)) > MaxTriggerNameRunes {
		return ""
	}
	return label
}

// TriggerTarget is one terminal a trigger waits for. The id is the key; the
// name is what that terminal was called when the trigger was made, for the row
// on the page, because a deleted terminal has no name left to look up.
type TriggerTarget struct {
	Terminal string `json:"terminal"`
	Name     string `json:"name,omitempty"`
	// Met says this target produced an event inside the open window, Gone that
	// its terminal was deleted. A barrier counts both as arrived: nothing can
	// ever come from a deleted terminal again, so waiting for it is waiting
	// for nothing.
	Met  bool `json:"met,omitempty"`
	Gone bool `json:"gone,omitempty"`
}

// Trigger is one standing arrangement.
type Trigger struct {
	ID string `json:"id"`
	// Owner is the assistant this trigger belongs to, GlobalOwner for none.
	// Like a job's it is the directory the entry was read from, never stored.
	Owner string `json:"-"`
	// Name is what the user calls this trigger, optional and short. With one
	// the row in the aside reads by it, and the event, the target or the
	// schedule moves to the line under it; without one that line is the
	// heading, which is what every trigger looked like before names existed.
	// Nothing is ever derived from the task: a trigger nobody named has none.
	Name string `json:"name,omitempty"`
	// Source and Kind say which events fire it, see the event kinds; Targets
	// narrow a job or coder source to those terminals, none is any of them (a
	// job source: any job of this assistant). Spec is a cron source's
	// schedule.
	Source  string          `json:"source"`
	Kind    string          `json:"kind"`
	Targets []TriggerTarget `json:"targets,omitempty"`
	// All makes several targets a barrier: the trigger fires once every one of
	// them produced an event, and the batch window folds those events into
	// that one turn. Without it any of them fires it, which is what one target
	// always did.
	All  bool   `json:"all,omitempty"`
	Spec string `json:"spec,omitempty"`
	// Project and Branch narrow a forge event: the project it is about, which
	// every forge trigger names, and one branch of it, none for whichever one
	// the project has checked out.
	Project string `json:"project,omitempty"`
	Branch  string `json:"branch,omitempty"`
	// Timezone is the IANA name a schedule's wall clock times are read in,
	// "Europe/Berlin". Every cron trigger carries one, resolved when it is
	// written and never left to whatever the host happens to be set to: a
	// stored default that moves later must not move the schedules that already
	// stand, and nine o'clock has to keep meaning nine o'clock.
	Timezone string `json:"timezone,omitempty"`
	// Target and TargetName are the one target of a file written before
	// several were possible. They are read once and folded into Targets, and
	// the next write drops them. TODO(v2.0.0)
	Target     string `json:"target,omitempty"`
	TargetName string `json:"targetName,omitempty"`
	// Task is what the bought turn is asked to do.
	Task string `json:"task"`
	// Model is the model the reaction runs on, empty for the owner's own at
	// fire time, its Triggers pick at the ring, else its chat: that one is read
	// when the reaction starts (ModelFor) and never copied here, so a pick
	// that moves later moves the reactions with it. Effort is the level beside
	// it, read the same way (EffortFor).
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	// CoderID is the coder a global trigger runs on, which always names one
	// and a model, ModelCLI for the CLI's own. An assistant's trigger has none.
	CoderID string `json:"coder,omitempty"`
	// The bounds: a one shot ends after its first turn, ExpiresAt ends it by
	// the clock (zero is no expiry, which is what a trigger nobody bounded
	// carries), and BatchSeconds is how long it waits after an event for more
	// of them before it buys one turn for all of them.
	Once         bool      `json:"once,omitempty"`
	ExpiresAt    time.Time `json:"expiresAt,omitempty"`
	BatchSeconds int       `json:"batchSeconds"`

	// Condition is asked before the task starts, nil starts it on every fire,
	// see condition.go. ConditionRun is what it last answered, nil until it did
	// and after it was replaced.
	Condition    *Condition    `json:"condition,omitempty"`
	ConditionRun *ConditionRun `json:"conditionRun,omitempty"`

	State     TriggerState `json:"state"`
	CreatedAt time.Time    `json:"createdAt"`
	UpdatedAt time.Time    `json:"updatedAt"`
	// Fired counts the turns this trigger bought, LastFiredAt when the last
	// one was.
	Fired       int       `json:"fired,omitempty"`
	LastFiredAt time.Time `json:"lastFiredAt,omitempty"`
	// LastRun is when the last turn began whose task came through, an answer of
	// NOTHING included, zero before the first. LastFiredAt is not that time: it
	// is later than the condition and moves whatever becomes of the task.
	LastRun time.Time `json:"lastRun,omitzero"`
	// NextAt is a cron trigger's next tick, on disk so a restart does not lose
	// it: a tick that was due while the cockpit was down is due when it comes
	// back, once.
	NextAt time.Time `json:"nextAt,omitempty"`
	// SeenAt is the watermark the release before Ends recovered by: no job
	// written to after it is published again. It is kept for a binary rolled
	// back to that release, which reads nothing else, and raised past every
	// end that is settled for this trigger, taken or not its kind, so that
	// binary publishes none of them again. TODO(v2.0.0): drop with settle.
	SeenAt time.Time `json:"seenAt,omitempty"`
	// Since and Ends are a job trigger's account of the job ends it took, so a
	// restart hands it the ones it missed and no other, see Reactor.Recover.
	// Since is where the account begins: an end at or before it is none of
	// the trigger's, it closed before the trigger was made. Ends are the ends
	// it took, each written in the same write that puts the event into the
	// window. A watermark alone cannot say it: two jobs close at almost the
	// same time and the later end is taken first. An end whose job the store
	// let go leaves the list, see settle.
	Since time.Time `json:"since,omitempty"`
	// ResumedAt is when the last pause ended, zero without one, see slept.
	ResumedAt time.Time `json:"resumedAt,omitzero"`
	Ends      []JobEnd  `json:"ends,omitempty"`
	// Taken is the account of every other source: the events this trigger
	// took, the newest maxTriggerTakenKeys of them, each as the key of the
	// identity its source gave it and written in the same write that takes the
	// event. A source that cannot tell whether the reactor got an event before
	// the process died hands it again, and the trigger that holds its key
	// passes it over. No store stands behind these events the way the jobs
	// stand behind Ends, so the bound is a number: a source hands again what
	// was on its way when the process died, never what is that many events
	// old.
	Taken []string `json:"taken,omitempty"`
	// TakenFolded is how many of the newest keys of Taken belong to events
	// the fold of the window counts. The fold keeps no event apart, so this
	// is what says that one of them still waits there, see waits. It goes
	// with the fold, on the fire that spends it.
	TakenFolded int `json:"takenFolded,omitempty"`
	// Pending are the events waiting in the open batch window, BatchDue when
	// that window closes. Both on disk, so a window survives a restart.
	Pending  []CockpitEvent `json:"pending,omitempty"`
	BatchDue time.Time      `json:"batchDue,omitempty"`
	// Note is the last thing that happened to the trigger, one line the page
	// shows: what it fired for, what refused a turn.
	Note   string    `json:"note,omitempty"`
	NoteAt time.Time `json:"noteAt,omitempty"`
	// Broke says the last reaction ended without arriving, the turn that broke
	// off and the one a restart took. It is what the row reads red for, next
	// to the note that says it in words, and the next reaction that comes back
	// whole clears it.
	Broke bool `json:"broke,omitempty"`
	// ReactingSince is set while the reaction it bought runs, so the page can
	// say so: nothing streams in the thread for it, the reaction runs in a
	// session of its own. A restart leaves it standing; the recovery clears
	// it where no run is left.
	ReactingSince time.Time `json:"reactingSince,omitempty"`
	// CheckingSince is set while the condition is asked about the turn, before
	// a reaction runs for it. A restart leaves it standing and asks again, see
	// Reactor.adopt.
	CheckingSince time.Time `json:"checkingSince,omitzero"`
	// Turn is the reaction that runs, from the fire that bought it to its
	// conclusion: the events it reads, which left the window with that fire.
	// On disk, so a restart finds them whatever became of the turn, see
	// Reactor.adopt.
	Turn *TriggerTurn `json:"turn,omitempty"`
}

// TriggerTurn is one reaction on its way. MessageID is the id its answer is
// pushed into the thread under, so an answer lands once however often it is
// concluded. Started says the turn got into the register of runs: before
// that it waits for a wake slot and nothing but this entry knows of it. Found
// is what the condition found that let it start. Began is the fire, before the
// condition was asked, and stays when a restart or an edit asks it again: what
// appeared since is newer. A turn of a release before has none.
type TriggerTurn struct {
	MessageID string         `json:"messageId"`
	Events    []CockpitEvent `json:"events"`
	Started   bool           `json:"started,omitempty"`
	Found     string         `json:"found,omitempty"`
	Began     time.Time      `json:"began,omitzero"`
}

// JobEnd names one end of a job: its terminal and when it closed. The time
// tells the ends of one terminal apart, a terminal steered again and a blocked
// job taken up again both end once more. Folded says the fold of the window
// counts this end, which is the only place that still knows it waits there,
// see Trigger.TakenFolded. Owner is the assistant whose job it was, on a
// global trigger alone, whose account spans all of them.
type JobEnd struct {
	Terminal string    `json:"terminal"`
	ClosedAt time.Time `json:"closedAt"`
	Folded   bool      `json:"folded,omitempty"`
	Owner    string    `json:"owner,omitempty"`
}

// is reports whether this is the end a job event stands for. A terminal that
// took another id since the end was taken is still that terminal: the end
// stands on the account under the key and in the store under the id, and the
// two files are never written as one, so neither is renamed after the other.
func (e JobEnd) is(ev CockpitEvent) bool {
	return (e.Terminal == ev.Target || e.Terminal == ev.was) && e.ClosedAt.Equal(ev.Time)
}

// since is where this trigger's account of job ends begins. A trigger the
// release before Ends wrote carries none, and its watermark is the answer:
// that release took nothing past it. TODO(v2.0.0): read Since alone.
func (s Trigger) since() time.Time {
	if s.Since.IsZero() {
		return s.SeenAt
	}
	return s.Since
}

// took reports whether this trigger already took that event: the end of a job
// by its account of ends, an event of another source by the key of its
// identity. An event its source gave no identity was never taken before.
func (s Trigger) took(ev CockpitEvent) bool {
	if ev.Source == EventJob {
		return slices.ContainsFunc(s.Ends, func(e JobEnd) bool { return e.is(ev) })
	}
	return ev.ID != "" && slices.Contains(s.Taken, eventKey(ev.ID))
}

// eventKey is what an account keeps of an event's identity: a digest, so an
// entry is the same few bytes whatever a source names its events by.
func eventKey(id string) string {
	sum := sha256.Sum256([]byte(id))
	return base64.RawURLEncoding.EncodeToString(sum[:12])
}

// hold takes one event into this trigger's window and onto its account, and
// reports whether the entry moved. It is the whole of a take that has to be
// one write, so it runs inside the store's update and nowhere else: the
// window, the account and the arrival of a target are on disk together or not
// at all.
//
// An event is taken once. The same one comes several ways, a job's end from
// the report that closed it, from the recovery reading the store and from the
// seed of a barrier, an event of another source from a source that hands it
// again after a crash, and the caller's copy of the trigger can be older than
// what another of them wrote a moment ago. So the question is asked here,
// inside the write, of the account that is written with every event and of
// nothing else: an event that never got onto it is taken whenever it comes.
//
// No event is refused for want of room, whatever its source. The window keeps
// maxTriggerWindowNotes events whole, and one that arrives past that is
// folded into the last entry of the window, see fold. Once a fold stands,
// everything after it is folded too, so the fold stays the last entry and the
// events in front of it stay in the order they came.
func (s *Trigger) hold(ev CockpitEvent, now time.Time) bool {
	if !s.Standing() {
		return false
	}
	if s.took(ev) {
		// It is not taken again, and where it still waits in the window its
		// target has arrived: a barrier named that terminal after the event
		// was taken.
		return s.waits(ev) && s.mark(ev.Target, func(t *TriggerTarget) { t.Met = true })
	}
	ev = ev.written()
	folded := len(s.Pending) >= maxTriggerWindowNotes
	if folded {
		s.Pending = foldInto(s.Pending, ev)
	} else {
		s.Pending = append(s.Pending, ev)
	}
	s.mark(ev.Target, func(t *TriggerTarget) { t.Met = true })
	switch {
	case ev.Source == EventJob:
		// The account is written with the event, in one write, so there is no
		// moment in which the trigger holds one without the other. Since is
		// pinned before the watermark moves: on a trigger of the release
		// before, the watermark still is it.
		s.Since = s.since()
		end := JobEnd{Terminal: ev.Target, ClosedAt: ev.Time, Folded: folded}
		if s.Global() {
			end.Owner = ev.Owner
		}
		s.Ends = append(s.Ends, end)
	case ev.ID != "":
		s.Taken = append(s.Taken, eventKey(ev.ID))
		if over := len(s.Taken) - maxTriggerTakenKeys; over > 0 {
			s.Taken = slices.Clone(s.Taken[over:])
		}
		if folded {
			s.TakenFolded++
		}
	}
	if ev.Time.After(s.SeenAt) {
		s.SeenAt = ev.Time
	}
	if s.BatchDue.IsZero() {
		s.BatchDue = now.Add(s.Batch())
	}
	s.moved(now)
	return true
}

// moved marks the trigger as changed by an event it took. With a condition an
// event changes nothing until the task starts for it.
func (s *Trigger) moved(now time.Time) {
	if s.Condition == nil {
		s.UpdatedAt = now
	}
}

// waits reports whether an event this trigger took still waits in its window:
// whole, or counted by the fold. The fold is only names and a count, so for
// what it counts the account answers: a window that folds takes nothing whole
// until it is spent, which makes the events of the fold the last ones the
// account took.
func (s Trigger) waits(ev CockpitEvent) bool {
	if ev.Source == EventJob {
		if slices.ContainsFunc(s.Ends, func(e JobEnd) bool { return e.Folded && e.is(ev) }) {
			return true
		}
	} else if at := slices.Index(s.Taken, eventKey(ev.ID)); at >= 0 && at >= len(s.Taken)-s.TakenFolded {
		return true
	}
	return slices.ContainsFunc(s.Pending, func(p CockpitEvent) bool {
		switch {
		case p.folds():
			return false
		case ev.Source != EventJob:
			return p.ID == ev.ID
		}
		return JobEnd{Terminal: p.Target, ClosedAt: p.Time}.is(ev)
	})
}

// spend empties the window for a fire: the events go, and with them the
// arrivals of a barrier's targets, so a standing one waits for every target
// again, and what the account said of the fold. A gone target stays gone.
func (s *Trigger) spend() []CockpitEvent {
	events := s.Pending
	s.Pending = nil
	s.TakenFolded = 0
	for i := range s.Ends {
		s.Ends[i].Folded = false
	}
	for i := range s.Targets {
		s.Targets[i].Met = false
	}
	return events
}

// Held is how many events the window holds, the folded ones counted.
func (s Trigger) Held() int { return countEvents(s.Pending) }

// missed reports whether a job end the store holds is one this trigger is
// still owed: it fires on it, the job closed after the account began, and the
// trigger never took it.
func (s Trigger) missed(ev CockpitEvent) bool {
	return s.matches(ev) && ev.Time.After(s.since()) && !s.slept(ev) && !s.took(ev)
}

// lastRun is LastRun as a condition and a task read it, empty before the first:
// whole seconds in UTC, the way GitHub writes its times, one second before the
// one the run began in. What appeared in that very second is newer as text
// then, also as GitLab writes it, whose 10:00:00.950Z sorts before 10:00:00Z.
func (s Trigger) lastRun() string {
	if s.LastRun.IsZero() {
		return ""
	}
	return s.LastRun.UTC().Add(-time.Second).Format(time.RFC3339)
}

// Reacting reports whether a reaction of this trigger runs right now.
func (s Trigger) Reacting() bool { return !s.ReactingSince.IsZero() }

// Zone is the location a schedule's times are read in. Every cron trigger is
// written with a name that loads, so the fallback is for a file somebody
// edited by hand: reading such a schedule in the server's zone is what it did
// before zones existed, and answering nil would be a panic.
func (s Trigger) Zone() *time.Location {
	if loc, err := LoadZone(s.Timezone); err == nil {
		return loc
	}
	return time.Local
}

// Batch is the batch window as a duration.
func (s Trigger) Batch() time.Duration { return time.Duration(s.BatchSeconds) * time.Second }

// Standing reports whether an event fires the trigger.
func (s Trigger) Standing() bool { return s.State == TriggerStanding }

// Paused reports whether the trigger takes no event until it is resumed.
func (s Trigger) Paused() bool { return s.State == TriggerPaused }

// Open reports whether the trigger is standing or paused, so not over.
func (s Trigger) Open() bool { return s.Standing() || s.Paused() }

// Terminals are the terminals this trigger names, none for any of them.
func (s Trigger) Terminals() []string {
	out := make([]string, 0, len(s.Targets))
	for _, t := range s.Targets {
		out = append(out, t.Terminal)
	}
	return out
}

// takesTerminals reports whether a trigger of that source waits for
// terminals, a job's or a coder's, and so whether any and all mean anything.
func takesTerminals(source string) bool {
	return source == EventJob || source == EventCoder
}

// holds reports whether this trigger names that terminal.
func (s Trigger) holds(terminal string) bool {
	return slices.ContainsFunc(s.Targets, func(t TriggerTarget) bool { return t.Terminal == terminal })
}

// Waiting reports whether a barrier still misses a target: it fires once every
// terminal it names produced an event, and a deleted one counts as arrived
// because nothing can come from it any more.
func (s Trigger) Waiting() bool {
	if !s.All {
		return false
	}
	for _, t := range s.Targets {
		if !t.Met && !t.Gone {
			return true
		}
	}
	return false
}

// Vanished reports whether every terminal this trigger names is deleted, so
// nothing can ever fire it again. One without targets is never vanished: a job
// of the assistant, any coder or a schedule still reaches it.
func (s Trigger) Vanished() bool {
	if len(s.Targets) == 0 {
		return false
	}
	for _, t := range s.Targets {
		if !t.Gone {
			return false
		}
	}
	return true
}

// mark sets a flag on one target and reports whether that changed anything.
func (s *Trigger) mark(terminal string, set func(*TriggerTarget)) bool {
	for i := range s.Targets {
		if s.Targets[i].Terminal != terminal {
			continue
		}
		before := s.Targets[i]
		set(&s.Targets[i])
		return s.Targets[i] != before
	}
	return false
}

// matches reports whether an event fires this trigger. A job event belongs to
// the assistant whose job it is, so only that assistant's triggers and the
// global ones see it; a cron tick names the trigger it is for. A trigger on its
// source's umbrella kind takes every kind of that source.
func (s Trigger) matches(ev CockpitEvent) bool {
	if !s.Standing() || s.Source != ev.Source {
		return false
	}
	if !s.hears(ev.Owner) {
		return false
	}
	if s.Source == EventCron {
		return ev.Target == s.ID
	}
	if s.Kind != ev.Kind && s.Kind != umbrellaKind(ev.Source, ev.Kind) {
		return false
	}
	if s.Source == EventForge {
		return ev.Project == s.Project && (s.Branch == "" || ev.Branch == s.Branch)
	}
	return len(s.Targets) == 0 || s.holds(ev.Target)
}

// umbrellaKind is the kind that stands for an event's kind among others of
// its source: closed for every way a job ends, news for every signal a coder
// sends, however it was classified, ended for every end of a compose run and
// of a pipeline. A kind under none answers empty, which no stored kind ever
// equals: a review comment is no end of a pipeline. For a coder it is the
// only kind a trigger may name, so every coder trigger goes through this
// rule, and the event it is fired by still carries the kind it was read as.
func umbrellaKind(source, kind string) string {
	switch source {
	case EventJob:
		return JobKindClosed
	case EventCoder:
		return CoderKindNews
	case EventCompose:
		return ComposeKindEnded
	case EventForge:
		if slices.Contains(pipelineEnds, kind) {
			return PipelineKindEnded
		}
	}
	return ""
}

// pipelineEnds are the kinds of the ways a pipeline ends, which ended
// stands for.
var pipelineEnds = []string{PipelineKindSucceeded, PipelineKindFailed, PipelineKindCanceled, PipelineKindSkipped}
