package antigravity

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/coder"
)

// The steps below are shaped like the lines agy 1.5.30 wrote into
// transcript_full.jsonl for a run command it asked about, a turn canceled
// with Escape and a question it put to its person.
const (
	userDate      = `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-13T01:55:59Z","content":"<USER_REQUEST>\nRun the shell command: date. Then answer with one word.\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nThe current local time is: 2026-12-13T01:55:59Z.\n</ADDITIONAL_METADATA>\n<USER_SETTINGS_CHANGE>\nThe user changed setting ` + "`Model Selection`" + ` from None to Gemini 4 Hydrogen (High).\n</USER_SETTINGS_CHANGE>"}`
	callDate      = `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-13T01:55:59Z","model":"gemini-4-hydrogen-high","input_tokens":9944,"cache_read_tokens":0,"output_tokens":62,"tool_calls":[{"name":"run_command","args":{"CommandLine":"date","WaitMsBeforeAsync":5000,"toolSummary":"Run date command"}}]}`
	resultDate    = `{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","exit_code":0,"created_at":"2026-12-13T01:56:01Z","content":"Created At: 2026-12-13T01:56:01Z\nCompleted At: 2026-12-13T01:56:22Z\nCommand exited with code 0.\n\nCommand output:\nSun Dec 13 01:56:22 UTC 2026\r\n"}`
	answerDate    = `{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-13T01:56:22Z","model":"gemini-4-hydrogen-high","input_tokens":2165,"cache_read_tokens":7895,"output_tokens":82,"content":"Done"}`
	userStory     = `{"step_index":4,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-13T01:56:41Z","content":"<USER_REQUEST>\nWrite a 400 word story about a cat.\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nThe current local time is: 2026-12-13T01:56:41Z.\n</ADDITIONAL_METADATA>"}`
	canceledStory = `{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"CANCELED","created_at":"2026-12-13T01:56:41Z","model":"gemini-4-hydrogen-high","input_tokens":2209,"cache_read_tokens":8011,"output_tokens":174,"thinking":"Drafting a four-hundred-word narrative."}`
	userColor     = `{"step_index":10,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-13T02:01:03Z","content":"<USER_REQUEST>\nAsk me which color I like.\n</USER_REQUEST>"}`
	askColor      = `{"step_index":11,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-13T02:01:03Z","model":"gemini-4-hydrogen-high","tool_calls":[{"name":"ask_question","args":{"questions":[{"is_multi_select":false,"options":["red","blue"],"question":"Which color do you like?"}]}}]}`
	answerColor   = `{"step_index":12,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-13T02:01:06Z","content":"A1: red"}`
)

// writeTranscript puts the steps where agy keeps a conversation's transcript
// and answers the folder agy's files live in.
func writeTranscript(t *testing.T, root, id string, steps ...string) {
	t.Helper()
	dir := filepath.Join(root, brainDir, id, ".system_generated", "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, transcriptFile), []byte(strings.Join(steps, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func transcriptCoder(t *testing.T) (*Coder, string) {
	t.Helper()
	root := t.TempDir()
	return &Coder{sessions: &sessionRepository{root: root}}, root
}

// A turn whose run command waited on its approval reads as running inside
// the call, and once the answer stands as over: the words of the person
// without what agy sent along, the tool and the answer.
func TestTheActivityFollowsATurnThroughItsToolCall(t *testing.T) {
	c, root := transcriptCoder(t)
	writeTranscript(t, root, firstID, userDate, callDate)
	a, err := c.SessionActivity(firstID, 0, coder.ActivityBudget)
	if err != nil {
		t.Fatal(err)
	}
	if a.Finished || !a.InToolCall || a.Empty || a.Screen {
		t.Fatalf("a turn inside its call reads %+v", a)
	}
	writeTranscript(t, root, firstID, userDate, callDate, resultDate)
	if a, _ := c.SessionActivity(firstID, 0, coder.ActivityBudget); a.Finished || a.InToolCall {
		t.Fatalf("a turn after its tool's result reads %+v", a)
	}
	writeTranscript(t, root, firstID, userDate, callDate, resultDate, answerDate)
	a, err = c.SessionActivity(firstID, 0, coder.ActivityBudget)
	if err != nil {
		t.Fatal(err)
	}
	want := "user: Run the shell command: date. Then answer with one word.\ncoder ran run_command\ncoder: Done"
	if !a.Finished || a.InToolCall || a.Text != want {
		t.Fatalf("the ended turn reads %+v\nwant text %q", a, want)
	}
	if !a.LastMessageAt.Equal(time.Date(2026, 12, 13, 1, 56, 22, int(time.Second-1), time.UTC)) {
		t.Fatalf("last message at %v, want the end of agy's whole second", a.LastMessageAt)
	}
}

// Escape and Ctrl+C cancel the answer, which ends the turn.
func TestACanceledAnswerEndsTheTurn(t *testing.T) {
	c, root := transcriptCoder(t)
	writeTranscript(t, root, firstID, userDate, callDate, resultDate, answerDate, userStory)
	if a, _ := c.SessionActivity(firstID, 0, coder.ActivityBudget); a.Finished {
		t.Fatalf("a turn just asked for reads %+v", a)
	}
	writeTranscript(t, root, firstID, userDate, callDate, resultDate, answerDate, userStory, canceledStory)
	a, err := c.SessionActivity(firstID, 0, coder.ActivityBudget)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Finished || !strings.HasSuffix(a.Text, "user: Write a 400 word story about a cat.") {
		t.Fatalf("a canceled turn reads %+v", a)
	}
}

// A turn canceled before its answer began leaves the person's message last in
// the transcript, agy's index alone says the run is idle. A message newer
// than the grace still stands, agy flips its index a moment after writing it.
func TestAnIdleIndexEndsATurnTheTranscriptLeftOpen(t *testing.T) {
	r, root, project := testRepository(t)
	c := &Coder{sessions: r}
	writeTranscript(t, root, firstID, userDate, callDate, resultDate, answerDate, userStory)
	written := time.Date(2026, 12, 13, 1, 56, 41, 0, time.UTC)
	for _, c2 := range []struct {
		status   string
		at       time.Time
		finished bool
	}{
		{"CASCADE_RUN_STATUS_RUNNING", written.Add(time.Minute), false},
		{"CASCADE_RUN_STATUS_IDLE", written.Add(1500 * time.Millisecond), false},
		{"CASCADE_RUN_STATUS_IDLE", written.Add(4 * time.Second), true},
	} {
		writeSummaries(t, root, summaryFixture{id: firstID, title: "x", workspaces: uri(project), status: c2.status})
		r.now = func() time.Time { return c2.at }
		a, err := c.SessionActivity(firstID, 0, coder.ActivityBudget)
		if err != nil {
			t.Fatal(err)
		}
		if a.Finished != c2.finished || (a.Finished && a.InToolCall) {
			t.Errorf("%s at %v: %+v", c2.status, c2.at, a)
		}
	}
}

// A conversation without a transcript has no record yet, the manager reads
// it as a session that has said nothing. A transcript that holds no turn is
// empty.
func TestNoTranscriptIsNoRecordYet(t *testing.T) {
	c, root := transcriptCoder(t)
	if _, err := c.SessionActivity(firstID, 0, coder.ActivityBudget); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v", err)
	}
	if _, err := c.SessionActivity("../"+firstID, 0, coder.ActivityBudget); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a path for an id: err = %v", err)
	}
	writeTranscript(t, root, firstID, `{"step_index":0,"type":"GENERIC","status":"DONE","content":"note"}`)
	if a, err := c.SessionActivity(firstID, 0, coder.ActivityBudget); err != nil || !a.Empty || !a.Finished {
		t.Fatalf("a transcript without a turn reads %+v, %v", a, err)
	}
}

// The copy view gets one coder message per turn with its tool line, the
// person's words alone.
func TestTheConversationStandsTurnByTurn(t *testing.T) {
	c, root := transcriptCoder(t)
	writeTranscript(t, root, firstID, userDate, callDate, resultDate, answerDate, userStory, canceledStory)
	messages, err := c.SessionConversation(firstID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 3 {
		t.Fatalf("messages = %+v", messages)
	}
	if messages[0].Role != coder.RoleUser || messages[0].Text() != "Run the shell command: date. Then answer with one word." || messages[0].ID != "s0" {
		t.Fatalf("first = %+v", messages[0])
	}
	turn := messages[1]
	if turn.Role != coder.RoleCoder || len(turn.Parts) != 2 || turn.Parts[0].Kind != coder.PartTool || turn.Parts[0].Tool != "run_command" || turn.Parts[0].Text != "date" || turn.Text() != "Done" {
		t.Fatalf("turn = %+v", turn)
	}
	if messages[2].Text() != "Write a 400 word story about a cat." {
		t.Fatalf("last = %+v", messages[2])
	}
	if _, err := c.SessionConversation(secondID); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a conversation without a transcript: %v", err)
	}
}

// A question stands while its call is the newest step, and ends with its
// result.
func TestAQuestionStandsUntilItsResult(t *testing.T) {
	_, root := transcriptCoder(t)
	writeTranscript(t, root, firstID, userColor, askColor)
	if !questionPending(root, firstID) {
		t.Fatal("the question is not seen")
	}
	writeTranscript(t, root, firstID, userColor, askColor, answerColor)
	if questionPending(root, firstID) {
		t.Fatal("an answered question still stands")
	}
	writeTranscript(t, root, firstID, userDate, callDate)
	if questionPending(root, firstID) {
		t.Fatal("a run command reads as a question")
	}
	if questionPending(root, secondID) || questionPending(root, "..") {
		t.Fatal("a missing transcript reads as a question")
	}
}

func TestTheIndexKeepsBackgroundWorkOpen(t *testing.T) {
	r, root, project := testRepository(t)
	c := &Coder{sessions: r}
	r.now = func() time.Time { return time.Date(2026, 12, 13, 19, 10, 0, 0, time.UTC) }
	const (
		waitAnswer = `{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-13T19:06:34Z","content":"Waiting in the background."}`
		reportStep = `{"step_index":4,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-13T19:07:24Z","content":"<SYSTEM_MESSAGE>done</SYSTEM_MESSAGE>"}`
	)
	writeTranscript(t, root, firstID, userDate, callDate, resultDate, waitAnswer)
	for _, tc := range []struct {
		status   string
		pending  bool
		finished bool
		waiting  bool
	}{
		{"CASCADE_RUN_STATUS_RUNNING", true, true, true},
		{"CASCADE_RUN_STATUS_IDLE", true, false, true},
		{"CASCADE_RUN_STATUS_IDLE", false, true, false},
	} {
		writeSummaries(t, root, summaryFixture{id: firstID, title: "x", workspaces: uri(project), status: tc.status, pending: tc.pending})
		r.summariesStamp = ""
		a, err := c.SessionActivity(firstID, 0, coder.ActivityBudget)
		if err != nil {
			t.Fatal(err)
		}
		if a.Finished != tc.finished || a.InToolCall {
			t.Errorf("%s pending %v: %+v, want finished %v", tc.status, tc.pending, a, tc.finished)
		}
		if got := c.TurnWaiting(firstID); got != tc.waiting {
			t.Errorf("%s pending %v: TurnWaiting = %v, want %v", tc.status, tc.pending, got, tc.waiting)
		}
	}
	if c.TurnWaiting(secondID) || c.TurnWaiting("") {
		t.Fatal("an unknown conversation reads as waiting")
	}
	writeTranscript(t, root, firstID, userDate, callDate, resultDate, waitAnswer, reportStep)
	writeSummaries(t, root, summaryFixture{id: firstID, title: "x", workspaces: uri(project), status: "CASCADE_RUN_STATUS_RUNNING", pending: true})
	r.summariesStamp = ""
	if a, err := c.SessionActivity(firstID, 0, coder.ActivityBudget); err != nil || a.Finished {
		t.Fatalf("the report waking the model reads %+v, %v", a, err)
	}
}

func TestLastModelReadsTheNewestValidAnswerModel(t *testing.T) {
	_, root := transcriptCoder(t)
	if got := lastModel("", firstID); got != "" {
		t.Fatalf("empty root = %q", got)
	}
	if got := lastModel(root, firstID); got != "" {
		t.Fatalf("missing transcript = %q", got)
	}
	if got := lastModel(root, "../"+firstID); got != "" {
		t.Fatalf("invalid id = %q", got)
	}

	writeTranscript(t, root, firstID,
		userDate,
		`{"step_index":1,"type":"GENERIC","status":"DONE","model":"gemini-4-neon-high","content":"tool"}`,
		`{"step_index":2,"type":"PLANNER_RESPONSE","status":"DONE","model":""}`,
		`{"step_index":3,"type":"PLANNER_RESPONSE","status":"DONE","model":"-bad-flag"}`,
		`{"step_index":4,"type":"PLANNER_RESPONSE","status":"DONE","model":"has space"}`,
	)
	if got := lastModel(root, firstID); got != "" {
		t.Fatalf("only non-answer and invalid models = %q", got)
	}

	writeTranscript(t, root, firstID,
		userDate,
		`{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-hydrogen-low","content":"first"}`,
		`{"step_index":2,"type":"PLANNER_RESPONSE","status":"CANCELED","model":"gemini-4-carbon-low"}`,
		`{"step_index":3,"type":"PLANNER_RESPONSE","status":"DONE","model":""}`,
		`{"step_index":4,"type":"PLANNER_RESPONSE","status":"DONE","model":"-bad"}`,
		`{"step_index":5,"type":"GENERIC","status":"DONE","model":"gemini-4-neon-high","content":"ignored"}`,
	)
	if got := lastModel(root, firstID); got != "gemini-4-carbon-low" {
		t.Fatalf("switched model = %q, want gemini-4-carbon-low", got)
	}

	bigTool := `{"step_index":10,"type":"GENERIC","status":"DONE","content":"` + strings.Repeat("x", 100<<10) + `"}`
	pastTail := []string{
		userDate,
		`{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-hydrogen-low","content":"early"}`,
		`{"step_index":2,"type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-carbon-low","content":"later"}`,
	}
	for range 7 {
		pastTail = append(pastTail, bigTool)
	}
	writeTranscript(t, root, secondID, pastTail...)
	if got := lastModel(root, secondID); got != "gemini-4-carbon-low" {
		t.Fatalf("large transcript past tail = %q, want gemini-4-carbon-low", got)
	}

	inTail := append([]string{}, pastTail...)
	inTail = append(inTail, `{"step_index":20,"type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-neon-high","content":"newest"}`)
	writeTranscript(t, root, secondID, inTail...)
	if got := lastModel(root, secondID); got != "gemini-4-neon-high" {
		t.Fatalf("large transcript in tail = %q, want gemini-4-neon-high", got)
	}
}
