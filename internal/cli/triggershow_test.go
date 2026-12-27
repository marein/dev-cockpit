package cli

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func showTrigger(t *testing.T, answer string, args ...string) (out, asked string) {
	t.Helper()
	dir := cockpit(t, func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(answer))
	})
	var b strings.Builder
	cmd := newAssistantCommand()
	cmd.SetArgs(append([]string{"--state-dir", dir, "trigger-show"}, args...))
	cmd.SetOut(&b)
	cmd.SetErr(&b)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("trigger-show %v: %v", args, err)
	}
	return b.String(), asked
}

func TestTriggerShowPrintsTheFactsAndTheHistory(t *testing.T) {
	at := func(clock string) string {
		stamp, _ := time.Parse(time.RFC3339, "2026-03-04T"+clock+":00Z")
		return stamp.Local().Format("2006-01-02 15:04")
	}
	out, asked := showTrigger(t, `{"trigger":{"id":"x","name":"Weekly review","label":"Schedule","where":"0 9 * * 5 Etc/UTC","task":"Look back.","state":"standing","open":true,"fired":9,"coder":"claude","model":"cli","note":"Answered for Schedule.","answered":true,"reacting":true},"files":"/s/x/trigger-files",
		"messageCount":9,"dropped":6,"reactingFor":"Schedule: 0 9 * * 5","reactingSince":"2026-03-04T09:30:00Z","messages":[
		{"content":"All green.","headline":"Schedule: 0 9 * * 5","state":"complete","createdAt":"2026-03-04T09:00:00Z"},
		{"note":true,"content":"It exited with 1.","headline":"Compose failed: up","state":"complete","createdAt":"2026-03-04T09:10:00Z"},
		{"content":"Half","headline":"Schedule: 0 9 * * 5","state":"failed","error":"claude takes no such model.","createdAt":"2026-03-04T09:20:00Z"}]}`,
		"x", "--entries", "3", "--full")
	if asked != "/triggers/x?entries=3&full=1" {
		t.Errorf("asked %s", asked)
	}
	want := `x  Weekly review
  event     Schedule, 0 9 * * 5 Etc/UTC
  task      Look back.
  state     standing, reacting now, fired 9 times
  coder     claude
  model     cli, the CLI's own default
  bounds    no expiry
  last      Answered for Schedule.
  files     /s/x/trigger-files

9 entries.
Showing the last 3; 6 older are not shown, --entries brings them back.

[answer ` + at("09:00") + `] Schedule: 0 9 * * 5
All green.

[note ` + at("09:10") + `] Compose failed: up
It exited with 1.

[answer ` + at("09:20") + `, failed] Schedule: 0 9 * * 5
Half

Error: claude takes no such model.

[running since ` + at("09:30") + `] Schedule: 0 9 * * 5
Still running, there is no answer yet.
`
	if out != want {
		t.Errorf("printed\n%s\nwant\n%s", out, want)
	}
}

func TestTriggerShowSaysWhatThereIsNothingOf(t *testing.T) {
	for _, tc := range []struct {
		answer string
		args   []string
		asked  string
		want   []string
		not    string
	}{
		{`{"trigger":{"id":"x","label":"Job done","state":"standing","open":true},"messages":[]}`, []string{"x"}, "/triggers/x",
			[]string{"\n\nThis trigger has no answers.\n"}, "spent"},
		{`{"trigger":{"id":"x","label":"Job done","state":"done"},"messages":[]}`, []string{"x"}, "/triggers/x",
			[]string{"\nThis trigger is spent, it fires no more.\n", "\nThis trigger has no answers.\n"}, "entries"},
		{`{"trigger":{"id":"x","label":"Job done","state":"standing","open":true},"messageCount":4,"messages":[]}`, []string{"x", "--contains", " no where "},
			"/triggers/x?contains=no+where", []string{"\n0 of 4 entries contain \"no where\".\n"}, "no answers"},
	} {
		out, asked := showTrigger(t, tc.answer, tc.args...)
		if asked != tc.asked {
			t.Errorf("%v asked %s", tc.args, asked)
		}
		for _, want := range tc.want {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in\n%s", want, out)
			}
		}
		if strings.Contains(out, tc.not) {
			t.Errorf("%q stands in\n%s", tc.not, out)
		}
	}
}

func TestTriggerShowEndsWithTheRefusal(t *testing.T) {
	dir := refusing(t, "There is no trigger with that id.")
	for id, want := range map[string]string{"x": "There is no trigger with that id.", " ": "Name a trigger"} {
		var out strings.Builder
		err := runTriggerShow(&out, inspectOptions{stateDir: dir}, id, "", 0, false)
		if err == nil || !strings.Contains(err.Error(), want) || out.String() != "" {
			t.Errorf("%q printed %q, %v", id, out.String(), err)
		}
	}
}

func TestOnlyTheGlobalListPointsToTriggerShow(t *testing.T) {
	row := map[string]any{"id": "x", "label": "Job done", "open": true, "state": "standing", "note": "Answered for Job done: a.", "answered": true}
	hint := "last      Answered for Job done: a. trigger-show prints it.\n"
	list := func(global bool) string {
		return formatTriggers(triggerReport{Rows: []map[string]any{row}, Filter: triggerFilter{Global: global}})
	}
	if out := list(true); !strings.Contains(out, hint) {
		t.Errorf("the global list prints\n%s", out)
	}
	if out := list(false); strings.Contains(out, "trigger-show") {
		t.Errorf("an assistant's list prints\n%s", out)
	}
	row["answered"] = false
	if out := list(true); strings.Contains(out, "trigger-show") {
		t.Errorf("a trigger without an answer prints\n%s", out)
	}
}
