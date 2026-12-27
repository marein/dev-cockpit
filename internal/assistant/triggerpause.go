package assistant

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// SetPaused pauses or resumes a trigger that is not over and reports whether
// that changed it. by is who asks, empty for the user, see foreign. It takes
// the reactor's lock like a fire does: a turn that began before the pause runs
// to its end, no other begins.
func (r *Reactor) SetPaused(id, by string, paused bool) (Trigger, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	trigger, ok := r.triggers.Find(strings.TrimSpace(id))
	if !ok {
		return Trigger{}, false, errors.New("No trigger has that id.")
	}
	verb, word, change := "resumes", "resumed", (*Trigger).resume
	if paused {
		verb, word, change = "pauses", "paused", (*Trigger).pause
	}
	if err := r.foreign(trigger, by, verb); err != nil {
		return Trigger{}, false, err
	}
	if !trigger.Open() {
		return Trigger{}, false, fmt.Errorf("That %s is %s and cannot be %s.", trigger.word(), trigger.State, word)
	}
	now := r.now().UTC()
	fresh, changed := r.triggers.Of(trigger.Owner).Update(trigger.ID, func(s *Trigger) bool { return change(s, now) })
	if changed {
		r.service.changed()
	}
	return fresh, changed, nil
}

// pause stops the trigger from taking events and drops the ones that wait for
// a turn. A turn that has begun stays.
func (s *Trigger) pause(now time.Time) bool {
	if !s.Standing() {
		return false
	}
	s.spend()
	s.BatchDue = time.Time{}
	s.State, s.UpdatedAt = TriggerPaused, now
	return true
}

// resume lets the trigger take what happens from now on. A schedule goes on
// with its next tick.
func (s *Trigger) resume(now time.Time) bool {
	if !s.Paused() {
		return false
	}
	if s.Source == EventCron {
		// The time is zero when the schedule has no later tick, as in cronTick.
		s.NextAt, _ = NextCron(s.Spec, now, s.Zone())
	}
	s.State, s.UpdatedAt, s.ResumedAt = TriggerStanding, now, now
	return true
}

// slept reports whether an event is from before the last resume. A job's end
// carries the time the job closed, and a restart can bring it after the resume.
func (s Trigger) slept(ev CockpitEvent) bool { return !ev.Time.After(s.ResumedAt) }
