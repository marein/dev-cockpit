package assistant

import (
	"errors"
	"log"
	"time"

	"github.com/marein/dev-cockpit/internal/statefile"
)

// turnOrigin is the note a reaction of this trigger carries into the thread:
// what fired it, read off the turn the fire wrote.
func turnOrigin(trigger Trigger) Note {
	var events []CockpitEvent
	if trigger.Turn != nil {
		events = trigger.Turn.Events
	}
	origin := Note{
		Source:   NoteEvent,
		Headline: eventsHeadline(events),
		Trigger:  trigger.ID,
		Task:     trigger.Task,
		Count:    countEvents(events),
	}
	// The name the user gave the trigger is the line it is read by, and this
	// is the one place that decides it: the notification, the header over the
	// pushed answer and the line in front of the next chat prompt all read the
	// note's headline, so they take the name without knowing that names exist.
	// What fired it moves into Event, where the readers with room for both
	// still find it, and without a name nothing moves at all.
	if trigger.Name != "" {
		origin.Event, origin.Headline = origin.Headline, trigger.Name
	}
	if len(events) == 1 {
		origin.Verdict = events[0].Kind
		// The target is a terminal for a job's and a coder's event and the
		// run for a compose event, and only a terminal belongs in Terminal:
		// every reader of it opens a coder.
		if events[0].Source == EventJob || events[0].Source == EventCoder {
			origin.Terminal = events[0].Target
		}
		if events[0].Source == EventCompose {
			origin.Run = events[0].Target
		}
	}
	return origin
}

// react spends the reaction a fire wrote on the trigger: a wake slot, a turn
// in a session of its own, and what came back concluded. The model and the
// effort are the trigger's own as they stood at the fire, each empty for the
// owner's, read when the turn starts. Once the turn is in the register the trigger says so: from
// then on the register answers for it, and a restart never starts it again. A
// global trigger that was deleted while its turn waited or launched runs
// nothing and leaves nothing.
func (r *Reactor) react(trigger Trigger) {
	r.service.slots.take()
	defer r.service.slots.release()
	if trigger.Global() {
		if r.globalGone(trigger.ID) {
			return
		}
		defer func() {
			if r.globalGone(trigger.ID) {
				r.service.dropGlobal(trigger.ID)
			}
		}()
	}
	turn, origin := trigger.Turn, turnOrigin(trigger)
	run, err := r.service.startReaction(trigger, origin, reactionPrompt(origin, eventsBody(turn.Events), turn.Found, trigger.lastRun(), trigger.Global()))
	if err != nil {
		// A turn that never started is a turn that failed, and it is concluded
		// like any other: the run it would have been carries the record.
		r.conclude(&activeRun{rec: RunRecord{Instance: trigger.actor(), Global: trigger.Global(), MessageID: turn.MessageID, Origin: &origin}}, wakeOutcome{}, err)
		return
	}
	r.mu.Lock()
	r.triggers.Of(trigger.Owner).Update(trigger.ID, func(s *Trigger) bool {
		if s.Turn == nil || s.Turn.MessageID != turn.MessageID {
			return false
		}
		s.Turn.Started = true
		return true
	})
	r.mu.Unlock()
	if trigger.Global() && r.globalGone(trigger.ID) {
		// Deleted while its turn was launching, which Remove could not see.
		r.service.dropGlobal(trigger.ID)
	}
	outcome, err := r.service.awaitWake(run)
	r.conclude(run, outcome, err)
}

// adopt takes over the reactions that outlived the server: each is on the
// machine already, so the slot is taken when it is free and skipped when it is
// not, and the answer is concluded exactly as it would have been without the
// restart.
//
// A trigger whose condition was asked when the process died has its turn
// checked again. A script ended with the process and is asked again, the turn of
// an AI lives on like a reaction and is taken over. No reaction starts before a
// check is over, so the turn is still whole.
//
// A trigger that says a reaction runs while no run is left holds the events of
// that reaction on its turn, and none of them is dropped. A turn that never
// got into the register never ran, the process died while it waited for a
// slot: it starts now, the one turn those events get. One that was in the
// register and is gone from it ran and was lost before its answer landed: its
// events go into the thread as an answer the restart interrupted, under the
// id that answer was to be pushed under, so one that did land is not written
// twice.
func (r *Reactor) adopt(runs []*activeRun) {
	live, asked := map[string]bool{}, map[string]*activeRun{}
	for _, a := range runs {
		if a.rec.Kind == RunCondition && a.rec.Origin != nil {
			asked[a.rec.Origin.Trigger] = a
			continue
		}
		if a.rec.Origin != nil {
			live[a.rec.Origin.Trigger] = true
		}
		go func(a *activeRun) {
			held := r.service.slots.tryTake()
			if a.rec.Global && r.globalGone(a.rec.Instance) {
				// Its trigger was deleted and the last process died before it
				// had ended this.
				r.service.dropGlobal(a.rec.Instance)
			}
			outcome, err := r.service.awaitWake(a)
			r.conclude(a, outcome, err)
			if held {
				r.service.slots.release()
			}
		}(a)
	}
	r.mu.Lock()
	var lost []Trigger
	for _, trigger := range r.triggers.All() {
		switch {
		case trigger.Checking() && trigger.Turn != nil:
			r.startCheck(trigger, asked[trigger.ID])
			delete(asked, trigger.ID)
		case !trigger.Reacting() || live[trigger.ID]:
		case trigger.Turn != nil && !trigger.Turn.Started:
			go r.react(trigger)
		default:
			lost = append(lost, trigger)
		}
	}
	r.mu.Unlock()
	for id, a := range asked {
		// No trigger waits for this answer any more.
		go func() {
			r.service.kill(a)
			<-a.done
			if a.rec.Global && r.globalGone(id) {
				r.service.dropGlobal(id)
			}
		}()
	}
	for _, trigger := range lost {
		origin := turnOrigin(trigger)
		rec := RunRecord{Instance: trigger.actor(), Global: trigger.Global(), Origin: &origin}
		if trigger.Turn != nil {
			rec.MessageID = trigger.Turn.MessageID
		} else {
			// The release before kept no turn on the trigger, so what that
			// reaction read is not known any more. TODO(v2.0.0)
			origin.Headline, origin.Count = noteName(trigger.Name, "A reaction"), 0
		}
		r.conclude(&activeRun{rec: rec, orphaned: true}, wakeOutcome{}, errors.New("The reaction was lost in a restart."))
	}
}

// conclude turns what a reaction came back with into what the thread and the
// trigger show. An answer is pushed into the owner's thread as one started
// without the user, and a turn that broke off goes exactly that way too, only
// marked as what it is: the same message, the same notification, the same
// push, carrying what the turn had written when it stopped and the sentence
// that says why, so a failure never disappears without a trace. The state is
// the reading a chat turn gets, see turnState. NOTHING on the first line of a
// finished answer pushes nothing and notifies nobody. The reaction counted as
// fired when it fired, whatever it answered. A global trigger's answer goes
// the same way into its history, see keepAnswer.
func (r *Reactor) conclude(a *activeRun, outcome wakeOutcome, err error) {
	rec := a.rec
	origin := rec.Origin
	if origin == nil {
		return
	}
	owner, now := rec.triggerOwner(), r.now().UTC()
	state, sentence := a.turnState(err)
	// A failed turn is never read as the quiet contract: what stands in it is
	// half an answer, not the one word that means there is nothing to say.
	quiet := err == nil && quietAnswer(outcome.Text)
	// The trigger's own note says what happened and not what the trigger is
	// called: it stands under the row's heading, which is the name already,
	// and it is the line that has to agree with the one fire wrote a moment
	// earlier.
	line := answeredFor + origin.Occasion() + "."
	switch {
	case err != nil:
		log.Printf("assistant: reaction of %s: %v", rec.Instance, err)
		line = "The reaction for " + origin.Occasion() + " broke off: " + sentence
	case quiet:
		line = "Fired for " + origin.Occasion() + ", nothing to do."
	}
	if !quiet {
		r.push(rec, outcome.Text, state, sentence)
	}
	// Under the reactor's lock like every change of a trigger: an edit reads
	// the entry and stores it whole, and would put a reaction that ended in
	// between back on it.
	r.mu.Lock()
	defer r.mu.Unlock()
	r.triggers.Of(owner).Update(origin.Trigger, func(s *Trigger) bool {
		if s.Turn != nil && rec.MessageID != "" && s.Turn.MessageID != rec.MessageID {
			return false
		}
		if state == StateComplete && s.Turn != nil && !s.Turn.Began.IsZero() {
			s.LastRun = s.Turn.Began
		}
		s.ReactingSince = time.Time{}
		s.Turn = nil
		s.Note = truncateRunes(line, maxDoneWhenRunes)
		s.NoteAt = now
		s.Broke = err != nil
		s.UpdatedAt = now
		return true
	})
	r.service.changed()
	// What arrived while this reaction ran waited for it. Now that nothing of
	// this trigger runs, it is one window and one turn.
	r.fire(owner, origin.Trigger)
	r.retire(owner, origin.Trigger)
}

// push lands an answer where the trigger's owner reads it, in the thread or in
// the history of a global trigger.
func (r *Reactor) push(rec RunRecord, text string, state State, errText string) {
	var err error
	if rec.Global {
		err = r.keepAnswer(rec, text, state, errText)
	} else {
		_, err = r.service.pushReaction(rec, text, state, errText)
	}
	if err != nil {
		log.Printf("assistant: the answer of a reaction of %s could not be pushed: %v", rec.Instance, err)
	}
}

// pushReaction writes a reaction's answer into the owner's thread: an
// assistant message marked as started without the user, carrying the event
// and the task it came from as its origin. It is announced on a frame of its
// own, so a page holds it while a chat answer streams and lands it after,
// and it is news like any answer. The id is the register's, so a reaction
// concluded twice, once before and once after a restart, pushes one message.
//
// A turn that broke off is written the same way, under the state it came back
// as and with the sentence the reader sees under it, the way a chat turn that
// failed is written: the text is then what the turn had said before it
// stopped, which is the best account of what it was doing.
func (s *Service) pushReaction(rec RunRecord, text string, state State, errText string) (Message, error) {
	s.mu.Lock()
	c, ok := s.store.Load(rec.Instance)
	if !ok {
		s.mu.Unlock()
		return Message{}, ErrNotFound
	}
	now := s.now().UTC()
	msg := reactionMessage(rec, text, state, errText, now)
	for _, existing := range c.Messages {
		if existing.ID == msg.ID {
			s.mu.Unlock()
			return existing, nil
		}
	}
	c.Messages = append(c.Messages, msg)
	c.UpdatedAt = now
	s.store.Save(c)
	s.mu.Unlock()

	s.hub.publish(c.ID, StreamEvent{Kind: FrameMessage, MessageID: msg.ID})
	s.changed()
	if s.onDone != nil {
		s.onDone(c.ID)
	}
	return msg, nil
}

// reactionMessage is a reaction's answer as a message, the same one in a
// thread and in the history of a global trigger.
func reactionMessage(rec RunRecord, text string, state State, errText string, now time.Time) Message {
	id, origin := rec.MessageID, *rec.Origin
	if id == "" {
		id = statefile.NewID()
	}
	return Message{
		ID:        id,
		Role:      RoleAssistant,
		Content:   text,
		CreatedAt: now,
		Model:     rec.Model,
		Effort:    rec.Effort,
		State:     state,
		Error:     errText,
		Auto:      true,
		Origin:    &origin,
	}
}
