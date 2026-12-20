package assistant

import (
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/statefile"
)

// report closes a job and tells the user, which is the same pair of steps for a
// finished job, a blocked one and a standstill. The close carries the report,
// so the second step survives a process that dies between the two, see
// deliver.
func (w *Watcher) report(job Job, seen checkContext, outcome wakeOutcome) {
	owed := &JobReport{MessageID: seen.MessageID, Verdict: outcome.Verdict, Text: outcome.Text, Model: seen.Model, Effort: seen.Effort}
	if owed.MessageID == "" {
		owed.MessageID = statefile.NewID()
	}
	fresh, ok := w.jobs.Of(job.Owner).Update(job.Terminal, func(entry *Job) bool {
		if !entry.State.Open() {
			// The user called the job off, or it ran out, while this check was
			// running. Then it is off: a late answer must not reopen a job the
			// user already decided about.
			return false
		}
		if !seen.forJob(*entry) {
			// The terminal is steered again, this entry is the successor. A
			// late answer must not close a job it was never asked about.
			return false
		}
		entry.State = JobDone
		if outcome.Verdict == VerdictBlocked {
			entry.State = JobBlocked
		}
		entry.Note = oneLine(outcome.Text)
		entry.NoteAt = w.now().UTC()
		entry.UpdatedAt = entry.NoteAt
		entry.ClosedAt = entry.NoteAt
		entry.Report = owed
		entry.ReportID = owed.MessageID
		return true
	})
	if !ok {
		return
	}
	w.deliver(fresh)
	w.service.changed()
	w.announceChange(fresh.Project)
}

// deliver writes the report a job closed with into the thread of its owner
// and takes it off the job. The job and the thread are two files, so the
// close keeps the report on the job and this runs behind it: right away, and
// for a process that died in between by the next one, see Recover. The thread
// takes a message of one id once, so a report that landed before the process
// died is neither written nor announced a second time, and the job lets go of
// it only here, after the thread holds it or its assistant is gone. A job
// that owes none is left alone.
func (w *Watcher) deliver(job Job) {
	owed := job.Report
	if owed == nil {
		return
	}
	w.service.recordWake(job, owed.MessageID, owed.Verdict, owed.Text, ModelPick{Model: owed.Model, Effort: owed.Effort})
	w.jobs.Of(job.Owner).Update(job.Terminal, func(entry *Job) bool {
		if entry.Report == nil || entry.Report.MessageID != owed.MessageID {
			return false
		}
		entry.Report = nil
		return true
	})
}

// resolveStandstill enforces the one thing a check may not do: leave a job
// standing. WORKING is only true while the coder works. If it stands still and
// the criterion is not met, the check either sent it the next step, which the
// input path records as assistant input, or it has nothing to move it with, and
// then the user has to hear about it.
func (w *Watcher) resolveStandstill(job Job, outcome wakeOutcome, idle bool, steeredBefore time.Time) wakeOutcome {
	if !idle || outcome.Verdict != VerdictWorking {
		return outcome
	}
	if fresh, ok := w.jobs.Of(job.Owner).Get(job.Terminal); ok && fresh.LastAssistantInputAt.After(steeredBefore) {
		// It steered the coder, so something is moving again.
		return outcome
	}
	return wakeOutcome{Verdict: VerdictBlocked, Text: standstillReport(job, outcome.Text)}
}

// reportData is what the report templates are filled with: the job, and the
// one thing a report has to say about it.
type reportData struct {
	Job Job
	// Reason is why the checks stopped, Said what the last check answered.
	Reason string
	Said   string
}

// report fills one of the report templates. The file ends in a newline the
// way a text file does; a report is a message and carries none.
func report(name string, data reportData) string {
	return strings.TrimSuffix(render(name, data), "\n")
}

// silentReport is what the user reads when the checks themselves stop working.
// The job is closed, because nobody is checking it any more and pretending
// otherwise is the failure this whole feature exists to prevent.
func silentReport(job Job, err error) string {
	return report("silent_report.md.tmpl", reportData{Job: job, Reason: err.Error()})
}

// refusedReport is what the user reads when the CLI refused to run the check.
// The job is closed like silentReport closes one, and for the same reason:
// nobody is checking this coder, and a refusal has no second try, the CLI
// would refuse again.
func refusedReport(job Job, err error) string {
	return report("refused_report.md.tmpl", reportData{Job: job, Reason: err.Error()})
}

// standstillReport says what nobody else would: the coder is idle, the job is
// not done, and the check did not move it.
func standstillReport(job Job, said string) string {
	return report("standstill_report.md.tmpl", reportData{Job: job, Said: said})
}

// note records what a check without news found. No transcript entry, no push:
// the job's own line on the page is where a "still working" belongs.
func (w *Watcher) note(job Job, text string) {
	fresh, ok := w.jobs.Of(job.Owner).Update(job.Terminal, func(entry *Job) bool {
		if !entry.State.Open() {
			return false
		}
		if !entry.CreatedAt.Equal(job.CreatedAt) {
			// The terminal is steered again, the line belongs to the old job.
			return false
		}
		if note := oneLine(text); note != "" {
			entry.Note = truncateRunes(note, maxDoneWhenRunes)
			entry.NoteAt = w.now().UTC()
		}
		entry.UpdatedAt = w.now().UTC()
		return true
	})
	if !ok {
		return
	}
	w.service.changed()
	if fresh.Spent() {
		w.expire(fresh, "the checks it was given are used up")
	}
}

// SweepExpired ends every job whose time or budget is used up. It is the same
// report a signal would have produced, written without one: a job ends most
// often by going quiet, and every gate used to sit behind a signal, so the one
// ending nobody can hear was the one that mattered. The heartbeat runs this
// first on every pass, which is what makes that report happen without a signal.
func (w *Watcher) SweepExpired() {
	now := w.now().UTC()
	for _, job := range w.jobs.All() {
		if !job.State.Open() {
			continue
		}
		switch {
		case job.Spent():
			w.expire(job, "the checks it was given are used up")
		case !job.ExpiresAt.IsZero() && now.After(job.ExpiresAt):
			w.expire(job, "the time it was given is over")
		}
	}
}

// expire ends a job that nobody will check again and says so once. A job that
// stops quietly breaks the promise the whole feature makes: the user hears about
// a job without having to look. The report goes the same way a finished one
// does, so there is no second channel and no second kind of message, and the
// close carries it like a finished one's, see deliver.
func (w *Watcher) expire(job Job, reason string) {
	fresh, ok := w.jobs.Of(job.Owner).Update(job.Terminal, func(entry *Job) bool {
		if !entry.State.Open() {
			// Already closed, by another signal or by the user. One report per job.
			return false
		}
		// The report is written from the job as the last check left it, so what
		// that check found is carried into the last word the user gets.
		entry.Report = &JobReport{MessageID: statefile.NewID(), Verdict: VerdictExpired, Text: expiryReport(*entry, reason)}
		entry.ReportID = entry.Report.MessageID
		entry.State = JobExpired
		entry.Note = "Stopped steering: " + reason + "."
		entry.NoteAt = w.now().UTC()
		entry.UpdatedAt = entry.NoteAt
		entry.ClosedAt = entry.NoteAt
		return true
	})
	if !ok {
		return
	}
	// A check that is still running on the expired job is killed like on a
	// release: nobody is steering any more, so nobody pays for its answer.
	w.service.killChecks(fresh.Terminal)
	w.deliver(fresh)
	w.service.changed()
	w.announceChange(fresh.Project)
}

// expiryReport is what the user reads: what stopped, why, and that nobody is
// looking at it any more.
func expiryReport(job Job, reason string) string {
	return report("expiry_report.md.tmpl", reportData{Job: job, Reason: reason})
}
