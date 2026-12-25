package assistant

import (
	"maps"
	"slices"
	"time"
)

// Recover picks up what a restart left behind. The triggers are on disk, so
// nothing has to be rebuilt; what has to be caught up is what happened while
// nobody was listening. A job that closed in that window is in jobs.json: every
// job trigger is walked against the closed jobs of its owner, a global one
// against those of every assistant, and takes the ends it missed. Only that
// trigger takes them. Nothing is published: an end is published once, by the
// report that closed the job, to every trigger and to the plugins, and
// publishing it again here would hand it a second time to everybody who took it
// then. Where the last process died before that report landed, the watcher's
// recovery wrote it a moment ago, and published the end with it for the first
// time, see Watcher.Recover. A cron tick that fell due and a batch window that
// closed are the tick's business, so one runs right away. A coder's signal from
// that window is in the notify inbox, which the inbox poller drains once it
// runs, and reaches here through it like any other; so does one the last
// process was handing over when it died, a second time under the same name. The
// end of a compose run and of an approval come the same way out of their
// registers, see docker.Service.Recover and approval.Service.Recover. The
// reactions that were running are adopted by Service.Recover, which finds them
// in the register.
//
// It must run after Service.Recover, and after the local API is bound: a
// reaction it starts acts through it.
func (r *Reactor) Recover() {
	r.mu.Lock()
	for _, owner := range r.triggers.Owners() {
		ends, written, _ := r.jobEnds(owner)
		if owner != GlobalOwner {
			for _, ev := range ends {
				r.stored(ev)
			}
		}
		for _, trigger := range r.triggers.Of(owner).List() {
			for _, ev := range ends {
				if trigger.missed(ev) {
					r.take(trigger, ev)
				}
			}
		}
		r.settle(owner, written)
	}
	r.mu.Unlock()
	r.Tick()
}

// PruneTerminals drops the closed jobs of terminals that are not in keep, the
// startup's sweep of entries whose terminal is gone, see JobStore.PruneTerminals.
// It runs before Recover, and a job that closed while the process died is only
// in the store: the job of an end a trigger still misses stays for one more
// start, whatever its terminal does, so Recover finds it. Returns how many
// entries were removed.
func (r *Reactor) PruneTerminals(keep map[string]bool) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	keep = maps.Clone(keep)
	if keep == nil {
		keep = map[string]bool{}
	}
	for _, owner := range r.triggers.Owners() {
		ends, _, _ := r.jobEnds(owner)
		for _, trigger := range r.triggers.Of(owner).List() {
			for _, ev := range ends {
				if trigger.missed(ev) {
					keep[ev.Target] = true
				}
			}
		}
	}
	return r.jobs.PruneTerminals(keep)
}

// jobEnds are the ends of an owner's closed jobs as the store holds them, those
// of every assistant for GlobalOwner, the oldest first, and when the newest of
// those entries was written. read says whether the store answered with any job
// at all: an empty read is a file that is gone or could not be read as well as
// a store without jobs, and nothing is dropped on it.
func (r *Reactor) jobEnds(owner string) (ends []CockpitEvent, written time.Time, read bool) {
	jobs := r.jobs.All
	if owner != GlobalOwner {
		jobs = r.jobs.Of(owner).List
	}
	list := jobs()
	for _, job := range list {
		ev, ok := jobEvent(job)
		if !ok {
			continue
		}
		ends = append(ends, ev)
		if job.UpdatedAt.After(written) {
			written = job.UpdatedAt
		}
	}
	slices.SortStableFunc(ends, func(a, b CockpitEvent) int { return a.Time.Compare(b.Time) })
	return ends, written, len(list) > 0
}

// settle closes the books of an owner's job triggers after its job ends were
// handed out, one live or the missed ones of a restart. The ends a trigger
// took are kept only as long as the store holds their job, so the list is
// bounded by the store and never by what a trigger lived through; a store
// that reads empty lets none go, it grows by no end either. A global trigger's
// ends are asked of the assistant each came from, so one store that reads
// empty holds its own ends alone, and an assistant that is deleted lets its go.
// And the
// watermark of the release before is raised to seen on every trigger that
// still fires, also on one the ends were not for: that release publishes
// every job written to after any trigger's watermark to all of them, which is
// how a trigger on job-blocked brought every finished job back on every
// restart. Under the reactor's lock. TODO(v2.0.0): drop the watermark.
func (r *Reactor) settle(owner string, seen time.Time) {
	type book struct {
		held []CockpitEvent
		read bool
	}
	books := map[string]book{}
	keeps := func(e JobEnd) bool {
		from := owner
		if owner == GlobalOwner {
			from = e.Owner
		}
		b, ok := books[from]
		if !ok {
			b.held, _, b.read = r.jobEnds(from)
			b.read = b.read || owner == GlobalOwner && r.service.Gone(from)
			books[from] = b
		}
		return !b.read || slices.ContainsFunc(b.held, e.is)
	}
	store := r.triggers.Of(owner)
	for _, trigger := range store.List() {
		if trigger.Source != EventJob {
			continue
		}
		store.Update(trigger.ID, func(s *Trigger) bool {
			kept := slices.DeleteFunc(slices.Clone(s.Ends), func(e JobEnd) bool { return !keeps(e) })
			raise := s.Open() && seen.After(s.SeenAt)
			if len(kept) == len(s.Ends) && !raise {
				return false
			}
			s.Ends = kept
			if raise {
				s.Since = s.since()
				s.SeenAt = seen
			}
			return true
		})
	}
}
