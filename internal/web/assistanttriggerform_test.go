package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
)

var triggerFormParts = regexp.MustCompile(`<optgroup label="([^"]*)">|</optgroup>|<option value="([a-z-]+)"( selected)? data-source=`)

// triggerFormEvents reads the event select, a group as its label with a colon
// and its end as a slash, and the event it stands on.
func triggerFormEvents(body string) (order, picked string) {
	var parts []string
	for _, m := range triggerFormParts.FindAllStringSubmatch(body, -1) {
		switch {
		case m[1] != "":
			parts = append(parts, m[1]+":")
		case m[2] != "":
			parts = append(parts, m[2])
			if m[3] != "" {
				picked += m[2]
			}
		default:
			parts = append(parts, "/")
		}
	}
	return strings.Join(parts, " "), picked
}

// triggerFormShows names the fields the server renders in sight, and fails on
// one whose controls do not post with it.
func triggerFormShows(t *testing.T, body string) string {
	t.Helper()
	var shown []string
	for _, name := range []string{"job", "coder", "forge", "mode", "cron", "batch"} {
		open := `data-trigger-target="` + name + `"`
		if name == "mode" || name == "batch" {
			open = "data-trigger-" + name
		}
		box := regexp.MustCompile(`(?s)<div class="[^"]*" ` + open + `( hidden)?>(.*?)</div>`).FindStringSubmatch(body)
		if box == nil {
			t.Fatalf("the form has no field %s", name)
		}
		controls := regexp.MustCompile(`<(?:input|select)[^>]*>`).FindAllString(box[2], -1)
		if len(controls) == 0 {
			t.Fatalf("the field %s holds no control", name)
		}
		for _, control := range controls {
			if strings.Contains(control, " disabled") != (box[1] != "") {
				t.Errorf("the field %s is hidden %t and holds %s", name, box[1] != "", control)
			}
		}
		if box[1] == "" {
			shown = append(shown, name)
		}
	}
	return strings.Join(shown, " ")
}

func TestTheTriggerFormGroupsItsEventsAndStartsOnTheSchedule(t *testing.T) {
	ts := globalTriggerServer(t)
	const want = "cron" +
		" Jobs and coders: job-done job-blocked job-expired job-closed coder-news /" +
		" Compose: compose-done compose-failed compose-declined compose-ended /" +
		" Forge: forge-pipeline-succeeded forge-pipeline-failed forge-pipeline-ended forge-review-comment /"
	for _, k := range assistant.EventOptions {
		if !strings.Contains(" "+want+" ", " "+k.Name()+" ") {
			t.Errorf("%s stands in no group", k.Name())
		}
	}
	own := assistantTriggersPath + "?form=new&assistant=" + assistantA
	for _, at := range []string{own, own + "&modal=1", triggerFormURL(GlobalTriggersPath, ""), triggerFormURL(GlobalTriggersPath, "") + "&modal=1"} {
		body := ts.page(t, at).Body.String()
		order, picked := triggerFormEvents(body)
		if order != want {
			t.Errorf("%s lists\n%s\nnot\n%s", at, order, want)
		}
		if shown := triggerFormShows(t, body); picked != "cron" || shown != "cron" {
			t.Errorf("%s starts on %q and shows %q", at, picked, shown)
		}
	}
}

func TestTheTriggerFormKeepsAPickedEventAndShowsItsFields(t *testing.T) {
	ts := globalTriggerServer(t)
	stands := func(what, body, event, shows string) {
		t.Helper()
		if _, picked := triggerFormEvents(body); picked != event {
			t.Errorf("%s stands on %q, not on %q", what, picked, event)
		}
		if shown := triggerFormShows(t, body); shown != shows {
			t.Errorf("%s shows %q, not %q", what, shown, shows)
		}
	}
	stands("the form of a steered coder's row", ts.page(t, assistantTriggersPath+"?form=new&assistant="+assistantA+"&job=abc").Body.String(), "job-done", "job mode batch")
	stands("an example", ts.page(t, triggerFormURL(GlobalTriggersPath, "")+"&example=morning").Body.String(), "cron", "cron")
	for event, shows := range map[string]string{
		"cron": "cron", "job-blocked": "job mode batch", "coder-news": "coder mode batch", "compose-ended": "batch", "forge-review-comment": "forge batch",
	} {
		req := httptest.NewRequest(http.MethodPost, GlobalTriggersPath, strings.NewReader(globalForm("", url.Values{"event": {event}, "task": {""}}).Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		ts.r.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("a refused %s answered %d", event, rec.Code)
		}
		stands("a refused "+event, rec.Body.String(), event, shows)
	}
	for event, shows := range map[string]string{"cron": "cron", "job-closed": "job mode batch", "coder-news": "coder mode batch", "compose-failed": "batch"} {
		more := url.Values{"event": {event}, "spec": {"0 3 * * *"}}
		if event != "cron" {
			more.Del("spec")
		}
		id := ts.global(t, event, more)
		stands("a change of "+event, ts.page(t, triggerFormURL(GlobalTriggersPath, id)).Body.String(), event, shows)
	}
}
