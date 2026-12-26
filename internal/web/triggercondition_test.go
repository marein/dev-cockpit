package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/statefile"
)

const conditionScript = "#!/bin/sh\necho \"SECRET <b>\"\n"

func TestTheFormTakesOneCondition(t *testing.T) {
	ts := globalTriggerServer(t)
	form := func(id string, more url.Values) url.Values {
		out := url.Values{"form": {"edit"}, "id": {id}}
		for key, value := range more {
			out[key] = value
		}
		return out
	}
	code, made := ts.call(t, assistantA, newForm("mine", url.Values{"condition": {"script"}, "conditionScript": {"#!/bin/sh\r\necho \"SECRET <b>\""}}), "")
	if code != http.StatusOK || made["condition"] != "script" {
		t.Fatalf("the trigger answered %d %v", code, made)
	}
	id := made["id"].(string)
	stored := func() string {
		code, answer := ts.call(t, assistantA, nil, "/assistants/triggers/"+id+"/condition")
		if code != http.StatusOK {
			t.Fatalf("the condition answered %d %v", code, answer)
		}
		script, _ := answer["script"].(string)
		return answer["kind"].(string) + " " + script
	}
	if got := stored(); got != "script "+conditionScript {
		t.Errorf("stored %q", got)
	}
	for name, tc := range map[string]struct {
		posted url.Values
		says   string
	}{
		"no interpreter": {url.Values{"conditionScript": {"echo hi"}}, "must name its interpreter"},
		"empty":          {url.Values{"condition": {"script"}, "conditionScript": {" \n"}}, "is empty"},
		"another kind":   {url.Values{"condition": {"dice"}, "conditionScript": {conditionScript}}, "There is no condition \"dice\". Use script, ai or none."},
		"no question":    {url.Values{"condition": {"ai"}, "conditionQuestion": {" "}, "conditionScript": {conditionScript}}, "The question is empty"},
		"both":           {url.Values{"conditionQuestion": {"x"}, "conditionScript": {conditionScript}}, "one condition, a script or an AI"},
		"a model alone":  {url.Values{"conditionModel": {"haiku"}}, "Only an AI condition takes a model"},
	} {
		code, answer := ts.call(t, assistantA, form(id, tc.posted), "")
		if text, _ := answer["error"].(string); code != http.StatusBadRequest && code != http.StatusConflict || !strings.Contains(text, tc.says) {
			t.Errorf("%s: %d %v", name, code, answer)
		}
	}
	if _, answer := ts.call(t, assistantA, form(id, url.Values{"task": {"y"}}), ""); answer["changed"] != "task" || stored() != "script "+conditionScript {
		t.Errorf("an edit of the task changed %v and left %q", answer["changed"], stored())
	}
	if _, answer := ts.call(t, assistantA, form(id, url.Values{"condition": {"none"}, "conditionScript": {"left over"}}), ""); answer["changed"] != "no condition" || stored() != "none " {
		t.Errorf("the edit changed %v and left %q", answer["changed"], stored())
	}
	if code, _ := ts.call(t, assistantA, nil, "/assistants/triggers/nobody/condition"); code != http.StatusNotFound {
		t.Errorf("a trigger that is not there answered %d", code)
	}
}

func TestTheFormHoldsTheCondition(t *testing.T) {
	ts := globalTriggerServer(t)
	fresh := []string{
		`<option value="none" selected>None</option><option value="script">Script</option><option value="ai">AI</option>`,
		`data-trigger-condition-box="ai" hidden`,
		`name="conditionModel" id="assistant-trigger-condition-model" aria-describedby="assistant-trigger-condition-model-error" data-model-select>`,
		`data-trigger-condition-box="script" hidden`,
		"#!/usr/bin/env bash\nset -euo pipefail\n# Starts the task",
		"used=$(df -P .",
		`data-trigger-example="cron">`,
		`data-trigger-example="job-done" hidden>`,
	}
	mine := triggerFormURL(assistantTriggersPath, "") + "&assistant=" + assistantA
	for _, path := range []string{triggerFormURL(GlobalTriggersPath, ""), triggerFormURL(GlobalTriggersPath, "") + "&modal=1", mine, mine + "&modal=1", mine + "&job=x"} {
		body := html.UnescapeString(ts.page(t, path).Body.String())
		for _, want := range fresh {
			if strings.HasSuffix(path, "job=x") && strings.HasPrefix(want, "data-trigger-example") {
				continue
			}
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
	}
	script := "#!/bin/sh\n\techo \"</textarea><b>\"\n"
	_, made := ts.call(t, assistantA, newForm("mine", url.Values{"condition": {"script"}, "conditionScript": {script}}), "")
	for path, id := range map[string]string{assistantTriggersPath: made["id"].(string), GlobalTriggersPath: ts.global(t, "Watch", url.Values{"conditionScript": {script}})} {
		body := ts.page(t, triggerFormURL(path, id)).Body.String()
		if !strings.Contains(body, `<option value="script" selected>`) || !strings.Contains(body, `data-trigger-condition-box="script">`) || !strings.Contains(body, html.EscapeString(script)+"</textarea>") {
			t.Errorf("the form of %s does not hold the script", path)
		}
	}
}

// send posts a form the way a browser does.
func (ts triggerServer) send(path string, form url.Values, accept string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", accept)
	rec := httptest.NewRecorder()
	ts.r.ServeHTTP(rec, req)
	return rec
}

func TestARefusedConditionStandsAtItsField(t *testing.T) {
	ts := globalTriggerServer(t)
	posted := url.Values{"event": {"cron"}, "spec": {"0 9 * * *"}, "timezone": {"Europe/Berlin"}, "condition": {"script"}, "conditionScript": {"\necho \"<hi>\"\n\tdone"}, "assistant": {assistantA}}
	for path, form := range map[string]url.Values{GlobalTriggersPath: globalForm("Kept", posted), assistantTriggersPath: newForm("kept", posted)} {
		rec := ts.send(path, form, "text/html")
		body := rec.Body.String()
		if rec.Code != http.StatusBadRequest || strings.Contains(body, "alert-danger") {
			t.Errorf("%s answered %d", path, rec.Code)
		}
		for _, want := range []string{"dc-script is-invalid", `data-field-error="conditionScript">The first line of the script must name its interpreter`, ">\n" + html.EscapeString("\necho \"<hi>\"\n\tdone") + "</textarea>", `<option value="script" selected>`} {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
		rec = ts.send(path+"?modal=1", form, "application/json")
		if answer := decodeJSON(t, rec); rec.Code != http.StatusBadRequest || answer["field"] != "conditionScript" {
			t.Errorf("the dialog of %s got %d %v", path, rec.Code, answer)
		}
		form.Set("spec", "nothing")
		form.Set("condition", "none")
		rec = ts.send(path, form, "text/html")
		if body = rec.Body.String(); strings.Contains(body, "is-invalid") || !strings.Contains(body, "alert-danger") || !strings.Contains(body, html.EscapeString("\necho \"<hi>\"")) {
			t.Errorf("%s lost the script beside another refusal", path)
		}
		rec = ts.send(path+"?modal=1", form, "application/json")
		if answer := decodeJSON(t, rec); answer["field"] != nil {
			t.Errorf("a refused schedule names the field %v", answer["field"])
		}
	}
}

func TestTheRowsSayWhatTheConditionAnswered(t *testing.T) {
	ts := globalTriggerServer(t)
	id := ts.global(t, "Watch", url.Values{"conditionScript": {conditionScript}})
	plain := ts.global(t, "Plain", nil)
	at := time.Date(2026, 3, 4, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		run        *assistant.ConditionRun
		says, page string
	}{
		{nil, "", "Script, not run yet"},
		{&assistant.ConditionRun{At: at, Outcome: assistant.ConditionMet}, "met", `<dc-time datetime="2026-03-04T09:00:00Z"></dc-time>: met`},
		{&assistant.ConditionRun{At: at, Outcome: assistant.ConditionNotMet}, "not met", `: not met`},
		{&assistant.ConditionRun{At: at, Outcome: assistant.ConditionFailed, Why: "a <b>"}, "failed, a <b>", `: failed, a &lt;b&gt;`},
	} {
		path := assistant.NewStore(ts.s.cfg.StateDir).TriggerDir("triggers.json")
		var list []assistant.Trigger
		statefile.Load(path, &list)
		for i := range list {
			if list[i].ID == id {
				list[i].ConditionRun = tc.run
			}
		}
		statefile.Save(path, 0o600, list)
		_, answer := ts.call(t, "browser", nil, "/triggers/"+id)
		condition := answer["trigger"].(map[string]any)["condition"].(map[string]any)
		if condition["kind"] != "script" || condition["says"] != tc.says || condition["script"] != nil {
			t.Errorf("the row says %v", condition)
		}
		if body := ts.page(t, "/triggers/"+id).Body.String(); !strings.Contains(body, tc.page) || strings.Contains(body, "SECRET") {
			t.Errorf("the page lacks %q", tc.page)
		}
	}
	path := assistant.NewStore(ts.s.cfg.StateDir).TriggerDir("triggers.json")
	var list []assistant.Trigger
	statefile.Load(path, &list)
	for i := range list {
		if list[i].ID == id {
			list[i].CheckingSince = at
			list[i].ConditionRun = &assistant.ConditionRun{At: at, Outcome: assistant.ConditionFailed, Why: "exit 3"}
		}
	}
	statefile.Save(path, 0o600, list)
	for _, address := range []string{"/triggers/" + id, "/ctx/triggers"} {
		body := ts.page(t, address).Body.String()
		for _, want := range []string{`data-trigger-condition="failed" data-trigger-condition-running`, "Condition running · last: failed, exit 3", `data-assistant-working="condition"`} {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %q while the condition runs", address, want)
			}
		}
	}
	if body := ts.page(t, "/triggers/"+plain).Body.String(); strings.Contains(body[strings.Index(body, "<dc-trigger-history"):], "trigger-condition") {
		t.Error("a trigger without a condition shows one")
	}
}

func TestAGuestSeesNothingOfACondition(t *testing.T) {
	sa := newSharedAssistant(t)
	trigger, err := sa.s.assistants.Events().Add(assistant.TriggerSpec{Owner: sa.id, Event: "compose-ended", Name: "Watch", NameSet: true, Task: "say so", Condition: assistant.Condition{Script: conditionScript}, ConditionSet: true})
	if err != nil {
		t.Fatal(err)
	}
	store := assistant.NewStore(sa.s.cfg.StateDir)
	var stood []assistant.Trigger
	statefile.Load(store.InstanceDir(sa.id)+"/triggers.json", &stood)
	stood[0].ConditionRun = &assistant.ConditionRun{At: time.Now(), Outcome: assistant.ConditionFailed, Why: "SECRET"}
	stood[0].CheckingSince = time.Now()
	statefile.Save(store.InstanceDir(sa.id)+"/triggers.json", 0o600, stood)
	inst, _ := store.Load(sa.id)
	inst.Messages = append(inst.Messages, assistant.Message{
		ID: "failed-condition", Role: assistant.RoleAssistant, Auto: true, State: assistant.StateFailed, CreatedAt: time.Now(),
		Content: "SECRET stderr", Error: "The condition failed: SECRET", Origin: &assistant.Note{Source: assistant.NoteEvent, Headline: "Watch", Trigger: trigger.ID, ConditionFailed: true},
	})
	store.Save(inst)
	base := sa.link(t, []string{"shop"}, sa.id)
	page := sa.guest(base + "/assistants/" + sa.id).Body.String()
	if !strings.Contains(page, "The task did not start.") {
		t.Error("the guest's thread lacks the message")
	}
	for name, body := range map[string]string{
		"page":     page,
		"message":  sa.guest(base + "/assistants/" + sa.id + "/messages/failed-condition").Body.String(),
		"triggers": sa.guest(base + "/assistants/triggers?assistant=" + sa.id).Body.String(),
	} {
		if strings.Contains(body, "SECRET") || strings.Contains(body, "trigger-condition") || strings.Contains(strings.ToLower(strings.ReplaceAll(body, "dc-condition-cut", "")), "condition ") || strings.Contains(body, `working="condition"`) {
			t.Errorf("the guest's %s tells of the condition", name)
		}
	}
	sa.notFound(t, "the condition", base+"/assistants/triggers/"+trigger.ID+"/condition")
	if kept, _ := store.Load(sa.id); kept.Messages[len(kept.Messages)-1].Content != "SECRET stderr" {
		t.Error("a guest's reading changed the owner's message")
	}
}

func TestATranscriptSaysThatAConditionFailed(t *testing.T) {
	m := assistant.Message{Content: "no route", Error: "The condition failed.", Origin: &assistant.Note{ConditionFailed: true}}
	if got := transcriptText(m); got != "no route\n\nError: The condition failed." {
		t.Errorf("it reads %q", got)
	}
	m.Origin.ConditionFailed = false
	if got := transcriptText(m); got != "no route" {
		t.Errorf("an answer reads %q", got)
	}
}
