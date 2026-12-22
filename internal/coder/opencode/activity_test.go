package opencode

import (
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/coder"
)

func (r *record) activity(entries, budget int) coder.Activity {
	r.t.Helper()
	activity, err := r.repository().activity(recordSession, entries, budget)
	if err != nil {
		r.t.Fatalf("activity: %v", err)
	}
	return activity
}

// A turn that ended is opencode's own record, a row of its own behind the
// answer.
func TestTheRecordSaysWhenTheTurnIsOver(t *testing.T) {
	r := newRecord(t)
	r.user("write the README")
	r.step("tool-calls", textPart("On it."), toolPart("write", `{"path":"README.md"}`), toolPart("shell", `{"command":"ls"}`))
	r.step("stop", textPart("The README is written."))
	r.idle("succeeded")
	activity := r.activity(0, coder.ActivityBudget)
	if !activity.Finished || activity.Empty || activity.Screen {
		t.Fatalf("want a turn that is over: %+v", activity)
	}
	want := "user: write the README\ncoder: On it.\ncoder ran write, shell\ncoder: The README is written."
	if activity.Text != want {
		t.Fatalf("the reading is\n%s\nwant\n%s", activity.Text, want)
	}
	if got := activity.LastMessageAt; !got.Equal(time.UnixMilli(recordStart + 3000)) {
		t.Fatalf("the last word is dated %v", got)
	}
}

// A turn is open until its end is written, however finished its last step
// looks: a prompt that waited meanwhile goes on in the same turn.
func TestTheRecordSaysWhenTheCoderIsStillWorking(t *testing.T) {
	cases := map[string]func(*record){
		"a prompt it just received": func(r *record) { r.idle("succeeded"); r.user("next task") },
		"an answer being written":   func(r *record) { r.user("go"); r.openStep(textPart("")) },
		"a tool that runs": func(r *record) {
			r.user("go")
			r.openStep(toolPartIn("running", "shell", `{"command":"sleep 4"}`))
		},
		"a step that handed on into a tool": func(r *record) { r.user("go"); r.step("tool-calls", toolPart("shell", `{}`)) },
		"a last step before its end":        func(r *record) { r.user("go"); r.step("stop", textPart("done")) },
		"a subagent's result handed over": func(r *record) {
			r.idle("succeeded")
			r.add("synthetic", `{"text":"<background-result>"}`)
		},
		"a skill the user called": func(r *record) { r.idle("succeeded"); r.add("skill", `{"name":"greet","text":"Say hello."}`) },
		"a compaction":            func(r *record) { r.idle("succeeded"); r.add("compaction", `{"status":"running","summary":""}`) },
	}
	for name, write := range cases {
		r := newRecord(t)
		write(r)
		if activity := r.activity(0, coder.ActivityBudget); activity.Finished || activity.Empty || activity.AwaitingApproval {
			t.Errorf("%s: want the coder reported as working: %+v", name, activity)
		}
	}
}

// A question stands open until the user answers it, the coder waits.
func TestAnOpenQuestionWaitsForTheUser(t *testing.T) {
	r := newRecord(t)
	r.user("go")
	r.openStep(toolPartIn("running", "question", `{"questions":[]}`))
	if activity := r.activity(0, coder.ActivityBudget); activity.Finished || !activity.AwaitingApproval {
		t.Fatalf("want a coder that waits: %+v", activity)
	}
	r.step("stop", textPart("Left it is."))
	if activity := r.activity(0, coder.ActivityBudget); activity.AwaitingApproval {
		t.Fatalf("an answered question waits for nobody: %+v", activity)
	}
}

// A turn that failed or was interrupted is over and says so, a model that is
// not there fails it before any answer.
func TestATurnThatDidNotSucceedIsOverAndSaysWhy(t *testing.T) {
	r := newRecord(t)
	r.user("hi")
	r.add("idle", `{"outcome":"failed","error":{"type":"provider.no-route","message":"Model unavailable:\nbogus/nomodel"}}`)
	activity := r.activity(0, coder.ActivityBudget)
	if want := "user: hi\nthe turn failed: Model unavailable: bogus/nomodel"; !activity.Finished || activity.Text != want {
		t.Fatalf("a failed turn: %+v", activity)
	}

	r.user("again")
	r.add("assistant", `{"finish":"error","error":{"type":"aborted","message":"Step interrupted"}}`, textPart("half"))
	r.idle("interrupted")
	activity = r.activity(1, coder.ActivityBudget)
	if want := "coder: half\nthe turn was interrupted"; !activity.Finished || activity.Text != want {
		t.Fatalf("an interrupted turn: %+v", activity)
	}

	r.add("shell", `{"command":"git status"}`)
	activity = r.activity(2, coder.ActivityBudget)
	if want := "coder: half\nthe turn was interrupted\nuser: ! git status"; activity.Text != want {
		t.Fatalf("a command behind the turn: %+v", activity)
	}
}

// A step that has said nothing yet takes no message's place in a short
// reading.
func TestAnEmptyStepIsNoEntry(t *testing.T) {
	r := newRecord(t)
	r.user("go")
	r.openStep(`{"type":"reasoning","text":"THOUGHT"}`, textPart(""))
	if activity := r.activity(1, coder.ActivityBudget); activity.Finished || activity.Text != "user: go" {
		t.Fatalf("the reading: %+v", activity)
	}
}

// What opencode writes for itself is no message: it neither opens a turn that
// is over nor takes the place of a message in a short reading.
func TestBookkeepingStaysOutOfTheReading(t *testing.T) {
	r := newRecord(t)
	r.add("model-switched", `{"model":{"id":"m","providerID":"p"}}`)
	if activity := r.activity(0, coder.ActivityBudget); !activity.Empty || activity.Finished {
		t.Fatalf("a switch alone is no message: %+v", activity)
	}
	r.user("the real prompt")
	r.step("stop", textPart("done"))
	r.idle("succeeded")
	r.add("compaction", `{"status":"completed","summary":"SUMMARY"}`)
	r.idle("succeeded")
	r.add("agent-switched", `{"agent":"plan"}`)
	r.add("system", `{"text":"INSTRUCTIONS"}`)
	activity := r.activity(0, coder.ActivityBudget)
	if want := "user: the real prompt\ncoder: done"; !activity.Finished || activity.Text != want {
		t.Fatalf("the reading: %+v", activity)
	}
	if one := r.activity(1, coder.ActivityBudget); one.Text != "coder: done" {
		t.Fatalf("one entry is the last message, got %q", one.Text)
	}

	r.add("shell", `{"command":"git status","status":"running"}`)
	if activity := r.activity(1, coder.ActivityBudget); !activity.Finished || activity.Text != "user: ! git status" {
		t.Fatalf("a command of the user is no turn: %+v", activity)
	}
}

// A subagent works in the background, its parent's turn ends meanwhile. The
// work is over once no subagent below runs, and one that was killed in its
// work is dated by it, so a later terminal does not wait for it.
func TestASubagentAtWorkKeepsTheTurnOpen(t *testing.T) {
	r := newRecord(t)
	r.user("look around")
	r.step("stop", toolPart("subagent", `{"description":"Look"}`), textPart("It is on its way."))
	r.idle("succeeded")
	r.exec(`INSERT INTO session_v2 (id, parent_id, time_busy, time_idle) VALUES ('ses_kid','ses_aaa',10,20), ('ses_grandkid','ses_kid',40,30), ('ses_other',NULL,50,NULL)`)
	activity := r.activity(0, coder.ActivityBudget)
	if activity.Finished || !activity.LastMessageAt.Equal(time.UnixMilli(40)) {
		t.Fatalf("a subagent works: %+v", activity)
	}
	r.exec(`UPDATE session_v2 SET time_idle = 60 WHERE id = 'ses_grandkid'`)
	if activity := r.activity(0, coder.ActivityBudget); !activity.Finished {
		t.Fatalf("no subagent works any more: %+v", activity)
	}
}

// The record is found by the session id alone. A session opencode does not
// know answers no rows, which is an error a check can report, not a guess;
// an id outside the alphabet never reaches a query.
func TestASessionWithoutARecordIsAnError(t *testing.T) {
	r := newRecord(t).repository()
	for _, id := range []string{"ses_nothinghere", "", "../escape"} {
		if _, err := r.activity(id, 0, coder.ActivityBudget); err == nil {
			t.Fatalf("want an error for %q", id)
		}
	}
	empty := &sessionRepository{dataRoot: t.TempDir(), query: func(string) ([]byte, error) {
		t.Fatal("no database, no query")
		return nil, nil
	}}
	if _, err := empty.activity(recordSession, 0, coder.ActivityBudget); err == nil {
		t.Fatal("want an error without a database")
	}
}

// A pre-created session that has not spoken yet answers its own row without
// a message: recorded, nothing said, not finished, and marked empty so that
// nobody reads a turn into it.
func TestAnEmptySessionReadsAsStarting(t *testing.T) {
	activity := newRecord(t).activity(0, coder.ActivityBudget)
	if activity.Text != "" || activity.Finished || !activity.Empty {
		t.Fatalf("want an empty unfinished reading, got %+v", activity)
	}
}

// The newest message gets the whole budget first, the same rule the other
// readers apply: a 3000 rune final report arrives whole in the default
// reading, the older lines keep their per-line cut and the oldest fall off
// first, and only a newest message over the whole budget is cut.
func TestTheNewestMessageGetsTheBudgetFirst(t *testing.T) {
	oldLong := func(i int) string {
		return "old-" + string(rune('0'+i)) + "-" + strings.Repeat("y", 800)
	}
	report := "final-" + strings.Repeat("r", 2994)
	r := newRecord(t)
	for i := 0; i < 10; i++ {
		r.step("stop", textPart(oldLong(i)))
	}
	r.step("stop", textPart(report))
	r.idle("succeeded")
	activity := r.activity(0, coder.ActivityBudget)
	if !strings.Contains(activity.Text, report) {
		t.Fatalf("a 3000 rune final report has to arrive whole:\n%.200s", activity.Text)
	}
	if strings.Contains(activity.Text, oldLong(9)) || !strings.Contains(activity.Text, "… [cut: 600 of ") {
		t.Fatalf("an older line has to keep the per-line cut, said visibly:\n%.200s", activity.Text)
	}
	if !strings.Contains(activity.Text, "old-9-") || strings.Contains(activity.Text, "old-0-") {
		t.Fatalf("next to the report the newest older line fits, the oldest fall off:\n%.200s", activity.Text)
	}
	if got := len([]rune(activity.Text)); got > coder.ActivityBudget {
		t.Fatalf("the reading is %d runes, the budget has to hold", got)
	}

	over := newRecord(t)
	over.step("stop", textPart("final-"+strings.Repeat("r", 4500)))
	over.idle("succeeded")
	activity = over.activity(0, coder.ActivityBudget)
	if !strings.Contains(activity.Text, "… [cut: 4000 of ") || !strings.Contains(activity.Text, "runes shown, use --full for the whole message]") {
		t.Fatalf("a newest message over the whole budget has to say what was cut:\n%.200s", activity.Text)
	}
}

// --full lifts the cap here too: every message arrives whole, and it composes
// with --entries.
func TestAFullReadingIsUncut(t *testing.T) {
	older := "older-" + strings.Repeat("y", 1500)
	report := "final-" + strings.Repeat("r", 9000)
	r := newRecord(t)
	r.step("stop", textPart(older))
	r.step("stop", textPart(report))
	r.idle("succeeded")
	full := r.activity(0, 0)
	for _, want := range []string{older, report} {
		if !strings.Contains(full.Text, want) {
			t.Fatalf("a full reading has to carry every message whole:\n%.200s", full.Text)
		}
	}
	if strings.Contains(full.Text, "[cut:") {
		t.Fatalf("a full reading must not cut:\n%.200s", full.Text)
	}

	one := r.activity(1, 0)
	if !strings.Contains(one.Text, report) || strings.Contains(one.Text, "older-") {
		t.Fatalf("one entry full has to be exactly the whole last message:\n%.200s", one.Text)
	}
}
