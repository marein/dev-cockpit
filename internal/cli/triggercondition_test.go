package cli

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// conditionCall runs a command of the group and answers what it posted or
// asked for and printed.
func conditionCall(t *testing.T, answer, stdin string, args ...string) (form url.Values, asked, out string, err error) {
	t.Helper()
	dir := cockpit(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		form, asked = r.PostForm, r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(answer))
	})
	var b strings.Builder
	cmd := newAssistantCommand()
	cmd.SetArgs(append([]string{"--state-dir", dir}, args...))
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetOut(&b)
	cmd.SetErr(&b)
	err = cmd.Execute()
	return form, asked, b.String(), err
}

func TestAConditionScriptTravelsByItsContent(t *testing.T) {
	const script = "#!/usr/bin/env python3\nprint('hi')\n"
	file := filepath.Join(t.TempDir(), "watch.py")
	if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		stdin string
		args  []string
	}{
		"new, file":   {"", []string{"trigger-new", "cron", "--cron", "* * * * *", "--task", "x", "--condition-script", file}},
		"new, stdin":  {script, []string{"trigger-new", "cron", "--cron", "* * * * *", "--task", "x", "--condition-script", "-"}},
		"edit, file":  {"", []string{"trigger-edit", "id", "--condition-script", file}},
		"edit, stdin": {script, []string{"trigger-edit", "id", "--condition-script", "-"}},
	} {
		form, _, out, err := conditionCall(t, `{"id":"id","summary":"Schedule","condition":"script"}`, tc.stdin, tc.args...)
		if err != nil || form.Get("condition") != "script" || form.Get("conditionScript") != script {
			t.Errorf("%s posted %v, %v", name, form, err)
		}
		if strings.HasPrefix(name, "new") && !strings.Contains(out, "\ncondition script decides whether the task starts\n") {
			t.Errorf("%s printed %s", name, out)
		}
	}
	form, _, _, err := conditionCall(t, `{"id":"id","changed":"no condition"}`, "", "trigger-edit", "id", "--condition", "none")
	if err != nil || form.Get("condition") != "none" || form.Has("conditionScript") {
		t.Errorf("taking it away posted %v, %v", form, err)
	}
	form, _, _, err = conditionCall(t, `{"id":"id","changed":"task"}`, "", "trigger-edit", "id", "--task", "y")
	if err != nil || form.Has("condition") || form.Has("conditionScript") {
		t.Errorf("an edit of the task posted %v, %v", form, err)
	}
}

func TestAConditionIsRefusedBeforeTheCall(t *testing.T) {
	file := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(file, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for want, args := range map[string][]string{
		"not both":                    {"--condition", "none", "--condition-script", file},
		"takes one condition":         {"--condition-script", file, "--condition-script", file},
		"--condition takes only none": {"--condition", "ai"},
		"The script is empty. --condition none removes the condition.": {"--condition-script", file},
		"no such file or directory":                                    {"--condition-script", file + "x"},
		"pass --condition-script or":                                   {"--condition-script", file, "--condition-ai", "x"},
		"a script takes neither":                                       {"--condition-script", file, "--condition-model", "haiku"},
		"pass --condition-ai once":                                     {"--condition-ai", "x", "--condition-ai", "y"},
		"The question is empty.":                                       {"--condition-ai", " "},
		"none or --condition-effort":                                   {"--condition", "none", "--condition-effort", "low"},
		"--condition-effort or --condition none":                       nil,
	} {
		_, asked, _, err := conditionCall(t, `{}`, "", append([]string{"trigger-edit", "id"}, args...)...)
		if err == nil || !strings.Contains(err.Error(), want) || asked != "" {
			t.Errorf("%v: asked %q, %v", args, asked, err)
		}
	}
}

func TestAQuestionTravelsWithItsModelAndEffort(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"trigger-new", "cron", "--cron", "* * * * *", "--task", "x", "--condition-ai", "Is it?", "--condition-model", "haiku", "--condition-effort", "low"}, "condition=ai&conditionEffort=low&conditionModel=haiku&conditionQuestion=Is+it%3F"},
		{[]string{"trigger-new", "cron", "--cron", "* * * * *", "--task", "x", "--condition-ai", "Is it?"}, "condition=ai&conditionQuestion=Is+it%3F"},
		{[]string{"trigger-edit", "id", "--condition-ai", "Is it?"}, "condition=ai&conditionQuestion=Is+it%3F"},
		{[]string{"trigger-edit", "id", "--condition-model", "haiku"}, "conditionModel=haiku"},
		{[]string{"trigger-edit", "id", "--condition-model", "default", "--condition-effort", "default"}, "conditionEffort=&conditionModel="},
	} {
		form, _, out, err := conditionCall(t, `{"id":"id","summary":"Schedule","condition":"ai","conditionModel":"haiku","conditionEffort":"low"}`, "", tc.args...)
		posted := url.Values{}
		for key, value := range form {
			if strings.HasPrefix(key, "condition") {
				posted[key] = value
			}
		}
		if err != nil || posted.Encode() != tc.want {
			t.Errorf("%v posted %s, %v", tc.args, posted.Encode(), err)
		}
		if tc.args[0] == "trigger-new" && !strings.Contains(out, "\ncondition AI on haiku at low effort decides whether the task starts\n") {
			t.Errorf("%v printed %s", tc.args, out)
		}
	}
}

func TestTriggerConditionShowPrintsTheScriptAlone(t *testing.T) {
	const script = "#!/bin/sh\necho hi\n"
	_, asked, out, err := conditionCall(t, `{"id":"id","kind":"script","script":"#!/bin/sh\necho hi\n"}`, "", "trigger-condition-show", "id")
	if err != nil || out != script || asked != "/assistants/triggers/id/condition" {
		t.Errorf("%s printed %q, %v", asked, out, err)
	}
	if _, _, out, err := conditionCall(t, `{"id":"id","kind":"ai","script":"","question":"Is it?"}`, "", "trigger-condition-show", "id"); err != nil || out != "Is it?\n" {
		t.Errorf("a question printed %q, %v", out, err)
	}
	if _, _, _, err := conditionCall(t, `{"id":"id","kind":"none"}`, "", "trigger-condition-show", "id"); err == nil || !strings.Contains(err.Error(), "has no condition") {
		t.Errorf("a trigger without one answered %v", err)
	}
}

func TestTheListSaysWhatTheConditionAnswered(t *testing.T) {
	for _, tc := range []struct{ condition, want string }{
		{`{"kind":"none","says":""}`, ""},
		{`{"kind":"script","says":""}`, "  condition script, not run yet\n"},
		{`{"kind":"ai","says":""}`, "  condition AI, not run yet\n"},
		{`{"kind":"ai","model":"haiku","effort":"low","says":""}`, "  condition AI on haiku at low effort, not run yet\n"},
		{`{"kind":"script","says":"","running":true}`, "  condition script, not run yet, running now\n"},
		{`{"kind":"script","says":"not met","at":"2026-03-04T09:00:00Z"}`, ": not met\n"},
		{`{"kind":"script","says":"failed, exit \u001b[2J1","at":"2026-03-04T09:00:00Z"}`, `: failed, exit \x1b[2J1` + "\n"},
	} {
		row := `{"id":"x","label":"Job done","state":"standing","open":true,"condition":` + tc.condition + `}`
		for command, answer := range map[string]string{"trigger-list": `{"triggers":[` + row + `]}`, "trigger-show": `{"trigger":` + row + `,"messages":[]}`} {
			args := []string{command}
			if command == "trigger-show" {
				args = append(args, "x")
			}
			_, _, out, err := conditionCall(t, answer, "", args...)
			if err != nil || !strings.Contains(out, tc.want) || (tc.want == "") == strings.Contains(out, "  condition ") {
				t.Errorf("%s of %s printed\n%s%v", command, tc.condition, out, err)
			}
		}
	}
}

func TestTheHelpSaysHowAConditionWorks(t *testing.T) {
	_, _, help, err := conditionCall(t, `{}`, "", "trigger-new", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"JSON object on stdin", "`events` is always a list", "jq -r '.events[] | .headline'", "New fields may be added, so a script should ignore what it does not know.", "Exit 0 without text, or with NOTHING as the first line", "at most 60 seconds", "Start a bash script with `set -euo pipefail`, or a command that fails in it looks like nothing to report.", "`grep` exits 1 when it finds nothing", "|| true", "#!/usr/bin/env bash", "failedJobs", "doneWhen", "localTime"} {
		if !strings.Contains(help, want) {
			t.Errorf("the help lacks %q", want)
		}
	}
}
