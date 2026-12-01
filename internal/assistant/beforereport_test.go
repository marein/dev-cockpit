package assistant

import (
	"testing"
	"time"
)

func TestAReportIsAnnouncedBeforeItLandsInTheThread(t *testing.T) {
	f := newJobFixture(t, "DONE: the file is there")
	owner, _ := f.steered(t)
	type heard struct {
		job      Job
		message  string
		inThread bool
	}
	got := make(chan heard, 2)
	f.svc.BeforeReport(func(job Job, messageID string) {
		inst, _ := f.svc.Get(job.Owner)
		in := false
		for _, m := range inst.Messages {
			in = in || m.ID == messageID
		}
		got <- heard{job: job, message: messageID, inThread: in}
	})

	f.watcher.Handle("term-1")
	f.waitJobState(t, "term-1", JobDone)
	f.waitReport(t, owner.ID)

	var h heard
	select {
	case h = <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("nobody heard of the report")
	}
	if h.job.Terminal != "term-1" || h.job.Owner != owner.ID || h.job.CreatedAt.IsZero() || h.inThread {
		t.Fatalf("heard %+v", h)
	}
	inst, err := f.svc.Get(owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range inst.Messages {
		if m.ID == h.message && m.IsNote() {
			return
		}
	}
	t.Fatalf("no report carries the id %s", h.message)
}
