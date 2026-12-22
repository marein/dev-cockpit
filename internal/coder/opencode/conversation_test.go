package opencode

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/coder"
)

func (r *record) conversation() []coder.Message {
	r.t.Helper()
	all, err := r.repository().conversation(recordSession)
	if err != nil {
		r.t.Fatalf("conversation: %v", err)
	}
	return all
}

// opencode stores one assistant message per step, and a turn with a tool
// call takes two steps: the call, then the answer. The turn is one bubble
// under the first step's id, its parts in their order, until the user speaks
// again. The tool line says what the call was about.
func TestTheStepsOfOneTurnAreOneBubbleWithToolLines(t *testing.T) {
	r := newRecord(t)
	asked := r.user("list the files")
	first := r.step("tool-calls",
		`{"type":"reasoning","text":"THOUGHT"}`,
		textPart("I look."),
		toolPart("shell", `{"command":"ls /tmp\nmore"}`),
		toolPart("read", `{"path":"AGENTS.md"}`))
	r.step("tool-calls",
		toolPart("patch", `{"patchText":"*** Begin Patch\n*** Add File: new.txt\n+hi"}`),
		toolPart("edit", `{"path":"old.txt","oldString":"a","newString":"b"}`),
		toolPart("todowrite", `{"todos":[{"content":"a"},{"content":"b"}]}`),
		toolPart("subagent", `{"agent":"explore","description":"Look around","prompt":"long"}`),
		toolPart("skill", `{"id":"greet"}`),
		toolPart("question", `{"questions":[]}`),
		toolPartIn("streaming", "shell", `"{\"comm"`))
	r.step("stop", textPart("Two files."))
	r.idle("succeeded")
	r.add("synthetic", `{"text":"<background-result>"}`)
	r.step("stop", textPart("The subagent is back."))
	r.idle("succeeded")
	r.user("thanks")
	r.step("stop", textPart("You are welcome."))

	all := r.conversation()
	if len(all) != 4 {
		t.Fatalf("got %d messages, want 4: %+v", len(all), all)
	}
	if user := all[0]; user.ID != asked || user.Role != coder.RoleUser || user.Text() != "list the files" || user.Time.UnixMilli() != recordStart {
		t.Fatalf("the user's message: %+v", user)
	}
	turn := all[1]
	if turn.ID != first || turn.Role != coder.RoleCoder || turn.Time.UnixMilli() != recordStart+1000 {
		t.Fatalf("the turn: %+v", turn)
	}
	var lines []string
	for _, part := range turn.Parts {
		lines = append(lines, strings.TrimSpace(part.Tool+" "+part.Text))
	}
	want := []string{
		"I look.", "shell ls /tmp", "read AGENTS.md", "patch new.txt", "edit old.txt", "todowrite 2 items",
		"subagent Look around", "skill greet", "question", "shell", "Two files.", "The subagent is back.",
	}
	if !slices.Equal(lines, want) {
		t.Fatalf("the parts are\n%q\nwant\n%q", lines, want)
	}
	if all[2].Text() != "thanks" || all[3].Text() != "You are welcome." {
		t.Fatalf("the user's words start the next turn: %+v", all[2:])
	}
}

// What the user ran stands as a command, what opencode writes for itself
// stands nowhere and splits no turn.
func TestCommandsAreChipsAndBookkeepingStaysOut(t *testing.T) {
	r := newRecord(t)
	r.add("model-switched", `{"model":{"id":"m","providerID":"p"}}`)
	r.add("shell", `{"command":"git status","status":"exited","output":{"output":"SECRETOUTPUT"}}`)
	r.add("synthetic", `{"text":"The following shell command was executed by the user"}`)
	r.add("skill", `{"skill":"greet","name":"greet","text":"Say hello."}`)
	r.step("tool-calls", textPart("One."))
	r.add("compaction", `{"status":"completed","summary":"SUMMARY"}`)
	r.add("agent-switched", `{"agent":"plan"}`)
	r.add("system", `{"text":"INSTRUCTIONS"}`)
	r.step("stop", textPart("Two."))
	r.idle("succeeded")
	all := r.conversation()
	if len(all) != 3 {
		t.Fatalf("got %d messages, want 3: %+v", len(all), all)
	}
	for i, want := range []string{"! git status", "/greet"} {
		if all[i].Kind != coder.KindCommand || all[i].Role != coder.RoleUser || all[i].Text() != want {
			t.Fatalf("command %d: %+v", i, all[i])
		}
	}
	if all[2].Text() != "One.\n\nTwo." {
		t.Fatalf("the turn: %+v", all[2])
	}
}

// A session taken over from opencode 1 keeps the parts inside its messages,
// under the names of their tools then, and goes on with parts in their table.
func TestASessionOfOpencode1KeepsItsAnswers(t *testing.T) {
	r := newRecord(t)
	r.user("look")
	r.add("assistant", `{"content":[{"type":"reasoning","text":"THOUGHT"},`+textPart("I look.")+`,`+
		toolPart("read", `{"filePath":"/tmp/a.go"}`)+`,`+toolPart("bash", `{"command":"ls"}`)+`],"finish":"tool-calls"}`)
	r.step("stop", textPart("Done."))
	r.idle("succeeded")
	all := r.conversation()
	if len(all) != 2 || len(all[1].Parts) != 4 || all[1].Text() != "I look.\n\nDone." {
		t.Fatalf("the conversation: %+v", all)
	}
	if read, bash := all[1].Parts[1], all[1].Parts[2]; read.Text != "/tmp/a.go" || bash.Tool != "bash" || bash.Text != "ls" {
		t.Fatalf("the tool lines: %+v", all[1].Parts)
	}
	want := "user: look\ncoder: I look.\ncoder ran read, bash\ncoder: Done."
	if got := r.activity(0, coder.ActivityBudget).Text; got != want {
		t.Fatalf("the reading is\n%s\nwant\n%s", got, want)
	}
}

// No output of a tool travels, and no argument past projectedRunes.
func TestTheQueryBoundsWhatTravels(t *testing.T) {
	r := newRecord(t)
	r.step("tool-calls", toolPart("shell", `{"command":"`+strings.Repeat("x", 3*projectedRunes)+`"}`))
	out, err := r.repository().query(fmt.Sprintf(conversationQuery, recordSession, everyMessage))
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if strings.Contains(string(out), "SECRETOUTPUT") {
		t.Fatalf("a tool's output travelled: %s", out)
	}
	if got := strings.Count(string(out), "x"); got > projectedRunes+10 {
		t.Fatalf("an argument travelled past projectedRunes: %d runes", got)
	}
}

// A record not written yet reads as fs.ErrNotExist, a query that fails does
// not: the copy view shows the first as an empty conversation and the second
// as what went wrong.
func TestAMissingRecordIsNotExistAndAFailedQueryIsNot(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	nodb := &sessionRepository{dataRoot: t.TempDir()}
	if _, err := nodb.conversation(id); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("no database: err = %v, want fs.ErrNotExist", err)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, dbFileName), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	norows := &sessionRepository{dataRoot: root, loaded: true, query: func(string) ([]byte, error) { return []byte("[]"), nil }}
	if _, err := norows.conversation(id); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("no rows: err = %v, want fs.ErrNotExist", err)
	}
	failed := &sessionRepository{dataRoot: root, loaded: true, query: func(string) ([]byte, error) { return nil, errors.New("database is locked") }}
	if _, err := failed.conversation(id); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a failed query: err = %v, want an error that is not fs.ErrNotExist", err)
	}
}
