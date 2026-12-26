package assistant

import "strings"

// JobKindSteered is the start of a job: an assistant took a coder on. It is
// for the plugins alone, no trigger names it and none takes it, see steered.
const JobKindSteered = "steered"

// jobEvent is the end of a closed job read out of the entry alone, the event a
// check's report published when it closed, see recordWake. Its time is when
// the job closed, which with the terminal names the end. Besides the report it
// is for the two passes that look at the store: the recovery after a restart,
// and a barrier made after one of its jobs had already closed.
func jobEvent(job Job) (CockpitEvent, bool) {
	return jobEventWith(job, job.Note)
}

// jobEventWith is jobEvent with the report it carries, the whole one where the
// caller holds it.
func jobEventWith(job Job, report string) (CockpitEvent, bool) {
	verdict, ok := jobEndVerdict(job.State)
	if !ok {
		return CockpitEvent{}, false
	}
	return CockpitEvent{
		Source:   EventJob,
		Kind:     string(verdict),
		Target:   job.Terminal,
		Owner:    job.Owner,
		Project:  job.Project,
		Time:     job.closedAt(),
		Headline: "Job " + strings.ToLower(string(verdict)) + ": " + noteName(job.Name, job.Terminal) + inProject(job.Project),
		Body:     report,
		Message:  job.ReportID,
		facts:    factsOfJob(job, verdict, report),
		was:      job.MovedFrom,
	}, true
}

// jobEndVerdict is the verdict a closed job's state was written with; a job
// the user called off is no event.
func jobEndVerdict(state JobState) (Verdict, bool) {
	switch state {
	case JobDone:
		return VerdictDone, true
	case JobBlocked:
		return VerdictBlocked, true
	case JobExpired:
		return VerdictExpired, true
	}
	return "", false
}

// steered hands the start of a job to the plugins, the hook of OnPublish and
// nothing else: no trigger takes it, no thread and no bell hears of it, and
// no prompt reads it. A terminal steered again is another job, so its time,
// when it was steered, names it apart from the start before.
func (s *Service) steered(job Job) {
	if s.events == nil || s.events.published == nil {
		return
	}
	s.events.published(CockpitEvent{
		Source:   EventJob,
		Kind:     JobKindSteered,
		Target:   job.Terminal,
		Owner:    job.Owner,
		Project:  job.Project,
		Time:     job.CreatedAt,
		Headline: "Job steered: " + noteName(job.Name, job.Terminal) + inProject(job.Project),
	}, false)
}
