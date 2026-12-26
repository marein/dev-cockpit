package web

import (
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
)

func (ts triggerServer) condition(t *testing.T, id string) assistant.Condition {
	t.Helper()
	trigger, ok := ts.s.assistants.Events().Get(id)
	if !ok || trigger.Condition == nil {
		t.Fatalf("no condition on %s", id)
	}
	return *trigger.Condition
}

func TestTheFormTakesAQuestionWithItsOwnModel(t *testing.T) {
	ts := globalTriggerServer(t)
	ai := url.Values{"condition": {"ai"}, "conditionQuestion": {"Is <b> it?"}, "conditionModel": {"haiku"}, "conditionScript": {"left over"}}
	code, mine := ts.call(t, assistantA, newForm("mine", ai), "")
	if code != http.StatusOK || mine["condition"] != "ai" || mine["conditionModel"] != "haiku" {
		t.Fatalf("the trigger answered %d %v", code, mine)
	}
	global := ts.global(t, "Watch", url.Values{"conditionQuestion": {"Is <b> it?"}, "conditionModel": {assistant.ModelCLI}})
	if _, answer := ts.call(t, assistantA, nil, "/assistants/triggers/"+global+"/condition"); answer["kind"] != "ai" || answer["question"] != "Is <b> it?" {
		t.Errorf("the condition reads %v", answer)
	}
	for id, tc := range map[string]struct {
		path  string
		model string
		wants []string
	}{
		mine["id"].(string): {assistantTriggersPath, "haiku", []string{`<option value="">Same as task`, `<option value="haiku" selected>haiku</option>`}},
		global:              {GlobalTriggersPath, assistant.ModelCLI, []string{`<option value="">Same as task`, `<option value="cli" selected>Default (CLI)</option>`}},
	} {
		if got := ts.condition(t, id); got != (assistant.Condition{Question: "Is <b> it?", Model: tc.model}) {
			t.Errorf("stored %+v", got)
		}
		body := ts.page(t, triggerFormURL(tc.path, id)).Body.String()
		_, picks, _ := strings.Cut(body, `data-trigger-picks="condition"`)
		picks, _, _ = strings.Cut(picks, "</dc-model-pick>")
		for _, want := range tc.wants {
			if !strings.Contains(picks, want) {
				t.Errorf("the picks of %s lack %q: %s", tc.path, want, picks)
			}
		}
		if !strings.Contains(body, `<option value="ai" selected>`) || !strings.Contains(body, `data-trigger-condition-box="ai">`) || !strings.Contains(body, ">Is &lt;b&gt; it?</textarea>") {
			t.Errorf("the form of %s does not hold the question", tc.path)
		}
	}
	edit := func(id string, more url.Values) (int, map[string]any) {
		form := url.Values{"form": {"edit"}, "id": {id}}
		for key, value := range more {
			form[key] = value
		}
		return ts.call(t, assistantA, form, "")
	}
	id := mine["id"].(string)
	if _, answer := edit(id, url.Values{"conditionModel": {""}}); answer["changed"] != "condition model same as task" || ts.condition(t, id).Model != "" {
		t.Errorf("the edit changed %v and left %+v", answer["changed"], ts.condition(t, id))
	}
	if _, answer := edit(id, url.Values{"condition": {"none"}, "conditionQuestion": {"left over"}, "conditionModel": {"haiku"}}); answer["changed"] != "no condition" {
		t.Errorf("None changed %v", answer["changed"])
	}
}

func TestARefusedQuestionStandsAtItsField(t *testing.T) {
	ts := globalTriggerServer(t)
	for field, posted := range map[string]url.Values{
		"conditionQuestion": {"condition": {"ai"}, "conditionQuestion": {" "}, "conditionModel": {"haiku"}},
		"conditionModel":    {"condition": {"ai"}, "conditionQuestion": {"keep <me>"}, "conditionModel": {"two words"}},
		"conditionEffort":   {"condition": {"ai"}, "conditionQuestion": {"keep <me>"}, "conditionModel": {"haiku"}, "conditionEffort": {"LOUD"}},
	} {
		posted.Set("assistant", assistantA)
		for path, form := range map[string]url.Values{GlobalTriggersPath: globalForm("Kept", posted), assistantTriggersPath: newForm("kept", posted)} {
			rec := ts.send(path, form, "text/html")
			body := rec.Body.String()
			_, says, _ := strings.Cut(body, `data-field-error="`+field+`">`)
			if says, _, _ = strings.Cut(says, "<"); rec.Code != http.StatusBadRequest || says == "" || strings.Contains(body, "alert-danger") || strings.Count(body, `aria-invalid="true"`) > 1 {
				t.Errorf("%s refuses %s with %d %q", path, field, rec.Code, says)
			}
			if !strings.Contains(body, html.EscapeString(posted.Get("conditionQuestion"))+"</textarea>") || !strings.Contains(body, `<option value="`+posted.Get("conditionModel")+`" selected>`) {
				t.Errorf("%s lost what was sent beside %s", path, field)
			}
			if answer := decodeJSON(t, ts.send(path+"?modal=1", form, "application/json")); answer["field"] != field {
				t.Errorf("the dialog of %s got %v for %s", path, answer, field)
			}
		}
	}
}

// The page of a trigger holds the question where a script stays in the form,
// and what the AI runs on where that is not the task's.
func TestThePageShowsTheQuestion(t *testing.T) {
	ts := globalTriggerServer(t)
	id := ts.global(t, "Watch", url.Values{"conditionQuestion": {"Is <b> it?"}, "conditionModel": {"haiku"}})
	body := ts.page(t, "/triggers/"+id).Body.String()
	for _, want := range []string{"data-assistant-trigger-question>Is &lt;b&gt; it?</div>", "data-assistant-trigger-condition>AI on haiku, not run yet</div>", "Condition not run yet"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	_, answer := ts.call(t, "browser", nil, "/triggers/"+id)
	if condition := answer["trigger"].(map[string]any)["condition"].(map[string]any); condition["kind"] != "ai" || condition["model"] != "haiku" {
		t.Errorf("the row says %v", condition)
	}
}
