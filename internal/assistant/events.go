package assistant

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/statefile"
)

// Reactor turns events into reactions. There is one for the whole cockpit,
// built with the service: it holds every assistant's triggers and the global
// ones, which it treats alike but for where they run and where their answer
// lands (see globaltrigger.go), matches an event against them, collects what
// arrives inside a batch window, enforces the bounds, and spends the reaction.
// A reaction runs the way a check runs, in a provider session of its own with
// the owner's instruction file, the memory and the workspace files, on the wake
// slot and through the run register, so a restart recovers it; nothing is
// written into the owner's chat session for it. Its answer is pushed into the
// owner's thread as an answer started without the user, and an answer of
// NOTHING pushes nothing. Everything the reactor decides is on disk in the
// trigger itself, so a restart picks up an open batch window, a due cron tick
// and the cap where they stood, see Recover.
type Reactor struct {
	service  *Service
	triggers *Triggers
	history  *triggerHistory
	jobs     *Jobs
	now      func() time.Time
	// coderName answers what a terminal is called and which project it works
	// in, for the headline of a coder's event, and the CLI its coder runs on.
	// Wired in main, where the coder managers are; nil names the terminal by
	// its id.
	coderName func(terminal string) (name, project, coder string)
	// published sees every event before any trigger takes it, see
	// OnPublish. Wired in main before the first event, nil for none.
	published func(ev CockpitEvent, stored bool)

	// mu serializes a fire with the tick: both read a trigger, decide and
	// write it back, and two of them at once could spend two reactions for one
	// event.
	mu sync.Mutex

	// checks are the conditions asked right now, by trigger, see startCheck.
	// They have a lock of their own: a deleted assistant ends its checks under
	// the service's lock.
	checksMu sync.Mutex
	checks   map[string]*conditionRun
}

func newReactor(service *Service, triggers *Triggers, jobs *Jobs) *Reactor {
	r := &Reactor{service: service, triggers: triggers, history: &triggerHistory{store: triggers.store}, jobs: jobs, now: time.Now, checks: map[string]*conditionRun{}}
	service.events = r
	return r
}

// Events is the reactor of this service: where the triggers live and where an
// event goes.
func (s *Service) Events() *Reactor { return s.events }

// publishEvent hands an event to the reactor, and is a no-op on a service
// without one.
func (s *Service) publishEvent(ev CockpitEvent) {
	if s.events != nil {
		s.events.Publish(ev)
	}
}

// terminalGone hands a deleted terminal to the reactor the same way, and
// answers what that dropped.
func (s *Service) terminalGone(terminal, name, project string) []Trigger {
	if s.events == nil {
		return nil
	}
	return s.events.TerminalGone(terminal, name, project)
}

// SetCoderNamer installs the lookup a coder event's headline is worded with.
func (r *Reactor) SetCoderNamer(fn func(terminal string) (name, project, coder string)) {
	r.coderName = fn
}

// Add stores a new trigger for its owner. A terminal target of a job trigger
// has to carry a job of that owner: any other job's end never reaches this
// assistant, and a trigger that can never fire would stand there as a promise.
// Open is what one target needs, because its end is still to come; a barrier
// takes a job that already closed, see seedArrived. A trigger carries a model
// only where somebody set one on it, the form's select or `--model`: nothing
// is copied onto one made without, so it follows the owner's Triggers pick at
// the ring, else the owner's chat, as they stand when it fires, see ModelFor.
// A global one always carries a coder and a model, see pickGlobal.
//
// It runs under the reactor's lock from the moment the trigger is dated: a job
// that closes after that date finds the trigger stored when its report gets
// here, so no end falls between the two.
func (r *Reactor) Add(spec TriggerSpec) (Trigger, error) {
	staged, err := r.service.store.stageFiles(spec)
	if err != nil {
		return Trigger{}, err
	}
	defer staged.drop()
	r.mu.Lock()
	defer r.mu.Unlock()
	if spec.Owner == GlobalOwner {
		coder, model := r.CallerPick(spec.By)
		if err := r.service.pickGlobal(&spec, coder, model); err != nil {
			return Trigger{}, err
		}
	}
	trigger, err := newTrigger(spec, r.now().UTC())
	if err != nil {
		return Trigger{}, err
	}
	if err := r.service.checkOwnEffort(trigger); err != nil {
		return Trigger{}, err
	}
	if err := r.service.checkConditionEffort(trigger); err != nil {
		return Trigger{}, err
	}
	if err := r.nameJobTargets(&trigger, nil); err != nil {
		return Trigger{}, err
	}
	store := r.triggers.Of(trigger.Owner)
	open := 0
	for _, existing := range store.List() {
		if existing.Open() {
			open++
		}
	}
	if open >= maxTriggersPerOwner && trigger.Global() {
		return Trigger{}, fmt.Errorf("There are already %d open global triggers. Remove one first.", open)
	}
	if open >= maxTriggersPerOwner {
		return Trigger{}, fmt.Errorf("This assistant already holds %d open triggers. Remove one first.", open)
	}
	if trigger.Global() {
		if err := r.placeFiles(trigger.ID, staged); err != nil {
			_ = os.RemoveAll(r.service.store.TriggerDir(trigger.ID))
			return Trigger{}, err
		}
	}
	store.Save(trigger)
	r.seedArrivedLocked(trigger, nil)
	r.service.changed()
	return trigger, nil
}

// nameJobTargets checks the terminals of a job trigger and fills the name its
// row shows. A target has to carry a job this trigger hears, one of its
// assistant or any for a global one: any other job's end never reaches it, and
// a trigger that can never fire would stand there as a promise. Open is what
// one target needs, because its end is still to come; a barrier takes a job
// that already closed, see seedArrivedLocked, but not while it is paused. A
// terminal in stood was named before and is left alone: it was checked when it
// was named, and its job may well have closed since.
func (r *Reactor) nameJobTargets(trigger *Trigger, stood []TriggerTarget) error {
	if trigger.Source != EventJob {
		return nil
	}
	for i := range trigger.Targets {
		if slices.ContainsFunc(stood, func(t TriggerTarget) bool { return t.Terminal == trigger.Targets[i].Terminal }) {
			continue
		}
		job, ok := r.jobs.Find(trigger.Targets[i].Terminal)
		if ok = ok && trigger.hears(job.Owner) && (job.State.Open() || trigger.All && !trigger.Paused()); !ok && trigger.Global() {
			return fmt.Errorf("Terminal %s carries no open job. Steer it first, or leave the terminal out to react to any job.", trigger.Targets[i].Terminal)
		}
		if !ok {
			return fmt.Errorf("Terminal %s carries no open job of yours. Steer it first, or leave the terminal out to react to any job of yours.", trigger.Targets[i].Terminal)
		}
		if trigger.Targets[i].Name == "" {
			trigger.Targets[i].Name = job.Name
		}
	}
	return nil
}

// Edit changes a trigger that is not over: its task, the terminals it waits for
// with their mode, a schedule and the bounds. by is the assistant asking, empty
// for the user, the rule Remove follows, and a global one takes a change from
// any of them. What the spec does not name stands, the event never moves, and
// neither does what the trigger already did: the count, when it was made, the
// events waiting in its window and a reaction that runs right now, which keeps
// the task it was given because it has it. It runs under the reactor's lock,
// the one a fire and the tick take, so a change and an arrival cannot write
// over each other. It answers the stored trigger and the line naming what
// moved, which is what both surfaces say afterwards: neither works that line
// out for itself.
func (r *Reactor) Edit(id, by string, spec TriggerSpec) (Trigger, string, error) {
	staged, err := r.service.store.stageFiles(spec)
	if err != nil {
		return Trigger{}, "", err
	}
	defer staged.drop()
	r.mu.Lock()
	defer r.mu.Unlock()
	trigger, ok := r.triggers.Find(strings.TrimSpace(id))
	if !ok {
		return Trigger{}, "", errors.New("No trigger has that id.")
	}
	if err := r.foreign(trigger, by, "changes"); err != nil {
		return Trigger{}, "", err
	}
	if trigger.Global() && trigger.Open() {
		if err := r.service.pickGlobal(&spec, trigger.CoderID, trigger.Model); err != nil {
			return Trigger{}, "", err
		}
	}
	next, err := editTrigger(trigger, spec, r.now().UTC())
	repicked := next.Effort != trigger.Effort || next.Model != trigger.Model || next.CoderID != trigger.CoderID
	if err == nil && repicked {
		err = r.service.checkOwnEffort(next)
	}
	if err == nil && (repicked || !next.Condition.same(trigger.Condition)) {
		err = r.service.checkConditionEffort(next)
	}
	if err != nil {
		return Trigger{}, "", err
	}
	if err := r.nameJobTargets(&next, trigger.Targets); err != nil {
		return Trigger{}, "", err
	}
	if len(spec.Files) > 0 {
		if err := r.placeFiles(next.ID, staged); err != nil {
			return Trigger{}, "", err
		}
	}
	r.triggers.Of(trigger.Owner).Save(next)
	// A target named for the first time is caught up the way a fresh barrier
	// is: its job may have closed before it was ever waited for.
	r.seedArrivedLocked(next, trigger.Targets)
	if next.Checking() && !next.Condition.same(trigger.Condition) {
		// The condition asked right now is not the trigger's any more.
		r.endCheck(next.ID)
	}
	r.service.changed()
	return next, triggerChanges(trigger, next, CopiedFiles(spec.Files)), nil
}

// seedArrivedLocked takes the ends a barrier already missed. Three coders are
// started one after another, and the first can be finished before the third
// exists, so a barrier made afterwards would wait for a report nobody will
// send again. A job that is closed at this moment therefore counts as arrived
// right away, with its own report in the window, so the one turn reads about
// every target. The filter still decides: a job that closed blocked is no
// arrival for a trigger on job-done, which is why a barrier belongs on
// job-closed. An end the trigger already took is not taken again, see take. A
// terminal in stood was named before and is passed over: the trigger took its
// end already or lost it to a pause. Under the reactor's lock.
func (r *Reactor) seedArrivedLocked(trigger Trigger, stood []TriggerTarget) {
	if !trigger.All || trigger.Source != EventJob {
		return
	}
	for _, target := range trigger.Targets {
		// A target that arrived is not taken twice: an edit keeps what a
		// target reached, and seeding it again would put its end into the
		// window a second time.
		if target.Met || target.Gone || slices.ContainsFunc(stood, func(t TriggerTarget) bool { return t.Terminal == target.Terminal }) {
			continue
		}
		job, ok := r.jobs.Find(target.Terminal)
		if !trigger.Global() {
			job, ok = r.jobs.Of(trigger.Owner).Get(target.Terminal)
		}
		if !ok || job.State.Open() {
			continue
		}
		if ev, ok := jobEvent(job); ok && trigger.matches(ev) {
			r.stored(ev)
			r.take(trigger, ev)
		}
	}
}

// Remove takes one trigger away. by is the assistant asking, empty for the
// user: the user removes any, an assistant its own and the global ones. A
// reaction of it that runs right now runs to its end, its answer still lands.
// A global one takes its history along, so nothing is left for an answer to
// land in, and its reaction ends with it, see dropGlobal. A condition that is
// asked right now ends with either. Under the reactor's lock like every other
// change of a trigger: an edit reads the entry and stores it whole, and one
// removed in between would stand again.
func (r *Reactor) Remove(id, by string) error {
	trigger, err := r.remove(strings.TrimSpace(id), by)
	if err != nil {
		return err
	}
	r.endCheck(trigger.ID)()
	if trigger.Global() {
		r.service.dropGlobal(trigger.ID)
	}
	r.service.changed()
	return nil
}

func (r *Reactor) remove(id, by string) (Trigger, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	trigger, ok := r.triggers.Find(id)
	if !ok {
		return Trigger{}, errors.New("No trigger has that id.")
	}
	if err := r.foreign(trigger, by, "removes"); err != nil {
		return Trigger{}, err
	}
	r.triggers.Of(trigger.Owner).Delete(trigger.ID)
	return trigger, nil
}

// List returns every assistant's triggers, the open ones first and the
// global ones left out; ListOf narrows that to one assistant. Get is one by
// id, whoever owns it.
func (r *Reactor) List() []Trigger {
	out := slices.DeleteFunc(r.triggers.All(), Trigger.Global)
	SortTriggers(out)
	return out
}

func (r *Reactor) ListOf(owner string) []Trigger {
	if !ValidID(owner) {
		return nil
	}
	return r.triggers.Of(owner).List()
}

func (r *Reactor) Get(id string) (Trigger, bool) { return r.triggers.Find(id) }

// Dropped is what happens to the triggers of an assistant that was deleted:
// the entries went with the directory, the store is forgotten, and a reaction
// of that assistant that still runs is killed, its answer would land nowhere.
func (r *Reactor) Dropped(owner string) {
	r.triggers.Forget(owner)
	r.endChecksOf(owner)
	s := r.service
	var doomed []*activeRun
	for _, a := range s.running {
		if a.rec.Kind == RunReaction && a.rec.Instance == owner {
			doomed = append(doomed, a)
		}
	}
	for _, a := range doomed {
		a.cancelled.Store(true)
		s.runs.Update(a.rec.ID, func(rec *RunRecord) { rec.Cancelled = true })
		if a.launched {
			a.proc.Kill()
		}
	}
}

// TerminalGone is what a deleted terminal does to the triggers that name it. A
// deletion is the last thing that can ever come from that terminal, so a coder
// trigger on it fires once for the deletion: a task that waits for that coder
// hears about it instead of standing until its expiry, and a barrier counts
// the target as arrived, which is why the event says it was deleted and not
// that it was finished. A trigger every target of which is gone can never fire
// again, so the entry goes, and its window is spent on the way out rather than
// waiting for something that cannot come; where a reaction of it runs, the
// entry goes when that ends, see retire. Answers what was dropped, which is
// the sentence the user reads. That is only ever a trigger that still stood:
// a spent one, a fired sequel or an expired wait, keeps its entry with its
// outcome in the spent list, its target merely marked gone, because it is
// history and nothing was lost with the terminal. A global one keeps its entry
// the same way, its history hangs on it, and is over, see retire.
//
// The job of that terminal is closed before this runs, see
// Watcher.TerminalDeleted, so a job trigger already has that report in its
// window. Only a deletion comes here: a stopped coder keeps its identifier and
// can be resumed under it, so its arrangements stand.
func (r *Reactor) TerminalGone(terminal, name, project string) []Trigger {
	terminal = strings.TrimSpace(terminal)
	if terminal == "" {
		return nil
	}
	now := r.now().UTC()
	r.mu.Lock()
	defer r.mu.Unlock()
	var dropped []Trigger
	moved := false
	for _, trigger := range r.triggers.All() {
		if !trigger.holds(terminal) {
			continue
		}
		store := r.triggers.Of(trigger.Owner)
		fresh, ok := store.Update(trigger.ID, func(s *Trigger) bool {
			return s.mark(terminal, func(t *TriggerTarget) { t.Gone = true })
		})
		if ok {
			moved = true
		} else {
			fresh = trigger
		}
		if !trigger.Open() {
			continue
		}
		if fresh.Source == EventCoder {
			r.take(fresh, CockpitEvent{
				Source:   EventCoder,
				Kind:     fresh.Kind,
				Target:   terminal,
				Time:     now,
				Headline: "Coder deleted: " + noteName(name, terminal) + inProject(project),
				Body:     "The coder was deleted, so nothing will ever come from this terminal again.",
				facts:    coderFacts{Name: name, Project: project, Signal: coderSignalDeleted, Terminal: terminal},
			})
		}
		if fresh, ok = store.Get(trigger.ID); !ok || !fresh.Vanished() {
			continue
		}
		r.fire(fresh.Owner, fresh.ID)
		r.retire(fresh.Owner, fresh.ID)
		moved = true
		if !fresh.Global() {
			dropped = append(dropped, fresh)
		}
	}
	if moved {
		r.service.changed()
	}
	return dropped
}

// retire takes away a trigger every target of which is gone, once nothing of
// it is on its way any more: a reaction that runs holds the events it reads
// on the entry, and a window that waits behind it is still to be spent, so
// the end of that reaction comes back here. A global one is only spent, its
// answers stand in its history until somebody deletes it. Under the reactor's
// lock.
func (r *Reactor) retire(owner, id string) {
	store := r.triggers.Of(owner)
	trigger, ok := store.Get(id)
	switch {
	case !ok || !trigger.Vanished() || trigger.busy() || len(trigger.Pending) > 0:
	case !trigger.Global():
		store.Delete(id)
	case trigger.Open():
		store.Update(id, func(s *Trigger) bool {
			s.State = TriggerDone
			return true
		})
	}
}

// DroppedNote is what the user reads about the triggers a deleted terminal
// took with it, empty when it took none. One source for the page's flash, the
// JSON answer and what the CLI prints.
func DroppedNote(dropped []Trigger) string {
	if len(dropped) == 0 {
		return ""
	}
	return fmt.Sprintf("%d trigger%s dropped", len(dropped), plural(len(dropped)))
}

// Coder publishes a coder's signal as an event: ended for a turn that is
// over, asks for a question or a permission. The headline names the coder
// the way a notification does. entry is the entry of the notify inbox the
// signal came in, which names the event, empty for a signal that came in
// none, a bell.
func (r *Reactor) Coder(terminal, kind, entry string) {
	terminal = strings.TrimSpace(terminal)
	if terminal == "" {
		return
	}
	id := ""
	if entry != "" {
		id = "coder " + entry
	}
	name, project, coder := "", "", ""
	if r.coderName != nil {
		name, project, coder = r.coderName(terminal)
	}
	ev := coderEvent(coderFacts{Name: name, Project: project, Signal: kind, Terminal: terminal, Coder: coder}, r.now())
	ev.ID = id
	r.Publish(ev)
}

func coderEvent(facts coderFacts, now time.Time) CockpitEvent {
	what := "ended its turn"
	if facts.Signal == CoderKindAsks {
		what = "asks a question"
	}
	return CockpitEvent{
		Source:   EventCoder,
		Kind:     facts.Signal,
		Target:   facts.Terminal,
		Time:     now.UTC(),
		Headline: "Coder " + what + ": " + noteName(facts.Name, facts.Terminal) + inProject(facts.Project),
		facts:    facts,
	}
}

// OnPublish installs fn to see every event before any trigger takes it,
// matched by a trigger or not: every published event, stored false, and the
// ends of jobs read out of the store, stored true: at every Recover the end
// of every closed job the store holds, because the report that publishes an
// end can die with the process after the close, and the end a barrier takes
// when it is made. So the same event comes more than once, its Names tell
// it. The start of a job comes here and nowhere else, see steered. fn must
// not block.
func (r *Reactor) OnPublish(fn func(ev CockpitEvent, stored bool)) { r.published = fn }

// stored hands an end of a job read out of the store to the hook of
// OnPublish.
func (r *Reactor) stored(ev CockpitEvent) {
	if r.published != nil {
		ev.Body = eventBody(ev.Body)
		r.published(ev, true)
	}
}

// Publish matches one event against the triggers it may fire and takes it into
// each of them: at once when the trigger has no batch window, into the open
// window otherwise, where the tick fires it when the window closes. An event
// with an owner is looked up in that one's store and among the global ones.
func (r *Reactor) Publish(ev CockpitEvent) {
	if ev.Time.IsZero() {
		ev.Time = r.now().UTC()
	}
	ev.Body = eventBody(ev.Body)
	if r.published != nil {
		r.published(ev, false)
	}
	owners := r.triggers.Owners()
	if ev.Owner != "" {
		owners = []string{ev.Owner, GlobalOwner}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, owner := range owners {
		for _, trigger := range r.triggers.Of(owner).List() {
			if trigger.matches(ev) && !trigger.slept(ev) {
				r.take(trigger, ev)
			}
		}
	}
	if ev.Source == EventJob && ev.Owner != "" {
		r.settle(ev.Owner, ev.Time)
		r.settle(GlobalOwner, ev.Time)
	}
}

// take puts one event into a trigger, see Trigger.hold, and fires the window
// where it has nothing left to wait for. Under the reactor's lock.
func (r *Reactor) take(trigger Trigger, ev CockpitEvent) {
	now := r.now().UTC()
	fresh, ok := r.triggers.Of(trigger.Owner).Update(trigger.ID, func(s *Trigger) bool { return s.hold(ev, now) })
	if ok {
		r.fireDue(fresh, now)
	}
}

// fireDue fires a window that is not in the future, right after a take
// instead of on the next tick: a trigger without a batch window, and a
// barrier whose last target arrived long after the window of its first one
// closed. A barrier that still misses one is refused by fire. Under the
// reactor's lock.
func (r *Reactor) fireDue(trigger Trigger, now time.Time) {
	if !trigger.BatchDue.After(now) {
		r.fire(trigger.Owner, trigger.ID)
	}
}

// fire spends what a trigger's window holds: within the bounds, one reaction.
// Every bound is decided inside the write, and a turn refused by one is
// written on the trigger's line, where the page and `trigger-list` show it,
// never into the thread. Under the reactor's lock; the reaction itself runs
// off it.
//
// A barrier holds its window until every target it names arrived, and the
// arrivals are taken back with the events it spends, so a standing one waits
// for all of them again.
//
// One turn reads at most maxTriggerPendingNotes events whole, and with them
// the fold of what the window had no room for, see turnOf. The events that
// waited behind those stay and are the next window, due at once, with their
// targets arrived: the end of this reaction fires them. A one shot has no
// next window, so its turn counts them on its fold: whatever the trigger took
// is in the one turn it gets.
//
// One trigger reacts once at a time. While its reaction runs the events stay
// in the window, whatever the window says, and nothing is refused and nothing
// is dropped: the end of that reaction fires them, and the batch fold makes
// them one turn. Two reactions of one trigger would answer the same thread
// about the same thing twice, out of order, each without knowing of the other.
// What holds the window open is cleared where the reaction ends (conclude),
// so a held window always has an end that reaches it, and the tick is its
// backstop.
//
// A trigger with a condition asks it first, about the turn as it stands here,
// and nothing is fired yet, see startCheck and decide. That holds the window
// open like a reaction does.
//
// The events a fire spends stay on the trigger, as its turn, until the
// reaction is concluded: the turn waits for a wake slot before it starts, and
// a restart in that wait would otherwise leave them nowhere but in the memory
// of a process that is gone, see adopt.
func (r *Reactor) fire(owner, id string) {
	now := r.now().UTC()
	var events []CockpitEvent
	refused := ""
	trigger, ok := r.triggers.Of(owner).Update(id, func(s *Trigger) bool {
		if len(s.Pending) == 0 || s.busy() || s.Waiting() {
			return false
		}
		events = s.spend()
		s.BatchDue = time.Time{}
		s.moved(now)
		switch {
		case !s.Open():
			refused = "the trigger is " + string(s.State)
		case !s.ExpiresAt.IsZero() && now.After(s.ExpiresAt):
			s.State = TriggerExpired
			refused = "the trigger expired"
		default:
			var rest []CockpitEvent
			events, rest = turnOf(events, s.Once)
			s.Turn = &TriggerTurn{MessageID: statefile.NewID(), Events: events, Began: now}
			if len(rest) > 0 {
				s.Pending = slices.Clone(rest)
				s.BatchDue = now
				for _, ev := range rest {
					s.mark(ev.Target, func(t *TriggerTarget) { t.Met = true })
				}
			}
			if s.Condition != nil {
				s.CheckingSince = now
			} else {
				s.begin(now)
			}
			return true
		}
		s.NoteAt = now
		s.UpdatedAt = now
		s.Note = "No turn for " + eventsHeadline(events) + ": " + refused + "."
		return true
	})
	if !ok {
		return
	}
	r.service.changed()
	switch {
	case refused != "":
	case trigger.Checking():
		r.startCheck(trigger, nil)
	default:
		go r.react(trigger)
	}
}

// turnOf splits a window into what one turn reads and what waits for the
// next: the oldest maxTriggerPendingNotes events whole, and the fold, which
// is only names and a count and so rides with the first turn there is rather
// than behind everything the window still holds. A last turn, a one shot's,
// leaves nothing to a next one: what it has no room for is counted on its
// fold, so the turn stays as bounded as any other and no event the trigger
// took is left out of it.
func turnOf(window []CockpitEvent, last bool) (turn, rest []CockpitEvent) {
	whole := window
	if n := len(window); n > 0 && window[n-1].folds() {
		whole = window[:n-1]
	}
	fold := window[len(whole):]
	if len(whole) > maxTriggerPendingNotes {
		whole, rest = whole[:maxTriggerPendingNotes], whole[maxTriggerPendingNotes:]
	}
	turn = slices.Concat(whole, fold)
	if !last {
		return turn, rest
	}
	for _, ev := range rest {
		turn = foldInto(turn, ev)
	}
	return turn, nil
}

// reactorInterval is how often the reactor looks at its triggers: a batch
// window that closed, a cron tick that is due, an expiry that passed. Ten
// seconds keeps a half minute window honest and costs a few file stats.
const reactorInterval = 10 * time.Second

// Run ticks for as long as the process lives. Blocks; run it in a goroutine.
func (r *Reactor) Run(interval time.Duration) {
	if interval <= 0 {
		interval = reactorInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range ticker.C {
		r.Tick()
	}
}

// Tick is one pass over every trigger: the cron ticks that are due become
// events, the batch windows that closed fire, and the open triggers whose
// expiry passed end, which their state and their line say.
func (r *Reactor) Tick() {
	now := r.now().UTC()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, trigger := range r.triggers.All() {
		switch {
		case trigger.Open() && !trigger.ExpiresAt.IsZero() && now.After(trigger.ExpiresAt):
			r.expire(trigger, now)
		case trigger.Standing() && trigger.Source == EventCron && !trigger.NextAt.IsZero() && !now.Before(trigger.NextAt):
			r.cronTick(trigger, now)
		}
		if len(trigger.Pending) > 0 && !trigger.BatchDue.IsZero() && !now.Before(trigger.BatchDue) {
			r.fire(trigger.Owner, trigger.ID)
		}
	}
}

// cronTick fires one due tick and moves the schedule on past now: a tick
// that was due while the cockpit was down is due once, not once per minute
// it missed. The schedule moves in the write that takes the tick, so a
// process that dies here leaves either a tick that is still due or one that
// was taken, never a schedule that moved on without it.
func (r *Reactor) cronTick(trigger Trigger, now time.Time) {
	due := trigger.NextAt
	next, err := NextCron(trigger.Spec, now, trigger.Zone())
	fresh, ok := r.triggers.Of(trigger.Owner).Update(trigger.ID, func(s *Trigger) bool {
		if !s.Open() || !s.NextAt.Equal(due) {
			return false
		}
		if err != nil {
			s.NextAt = time.Time{}
		} else {
			s.NextAt = next
		}
		s.moved(now)
		s.hold(cronEvent(*s, due), now)
		return true
	})
	if ok {
		r.fireDue(fresh, now)
	}
}

func cronEvent(s Trigger, due time.Time) CockpitEvent {
	return CockpitEvent{
		ID:       "cron " + s.ID + " " + due.UTC().Format(time.RFC3339),
		Source:   EventCron,
		Kind:     CronKindTick,
		Target:   s.ID,
		Owner:    s.Owner,
		Time:     due.UTC(),
		Headline: "Schedule " + s.Spec + " ticked at " + due.In(s.Zone()).Format("15:04") + " " + s.Timezone,
		facts:    cronFacts{Schedule: s.Spec, Timezone: s.Timezone, LocalTime: due.In(s.Zone()).Format(time.RFC3339)},
	}
}

// expire ends a trigger whose time is over. Its state and its line say so on
// the page and in `trigger-list`; the thread hears nothing, an expiry is no
// event. A condition that is asked right now ends with it and starts nothing.
func (r *Reactor) expire(trigger Trigger, now time.Time) {
	if _, ok := r.triggers.Of(trigger.Owner).Update(trigger.ID, func(s *Trigger) bool {
		if !s.Open() {
			return false
		}
		s.State = TriggerExpired
		if s.Checking() {
			s.drop()
		}
		s.Pending = nil
		s.BatchDue = time.Time{}
		s.Note = "Expired, nothing fires it any more."
		s.NoteAt = now
		s.UpdatedAt = now
		return true
	}); ok {
		r.endCheck(trigger.ID)
		r.service.changed()
	}
}
