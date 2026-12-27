package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/eventbus"
)

func TestTheOrderOfTheGlobalTriggersIsPostedAndShown(t *testing.T) {
	ts := globalTriggerServer(t)
	ts.s.bus = eventbus.New()
	oldest := ts.global(t, "oldest", nil)
	over := ts.global(t, "over", url.Values{"event": {"cron"}, "spec": {"0 9 * * *"}, "timezone": {"Europe/Berlin"}, "until": {"1s"}})
	newest := ts.global(t, "newest", nil)
	time.Sleep(1100 * time.Millisecond)
	ts.s.assistants.Events().Tick()

	post := func(body string) int {
		req := httptest.NewRequest(http.MethodPost, "/triggers/order", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		ts.r.ServeHTTP(rec, req)
		return rec.Code
	}
	sorted := func(ids ...string) string {
		body, _ := json.Marshal(map[string]any{"ids": ids})
		return string(body)
	}
	shown := func() string {
		var out []string
		for _, row := range regexp.MustCompile(`data-global-trigger-row="([^"]+)"`).FindAllStringSubmatch(ts.page(t, "/ctx/triggers").Body.String(), -1) {
			out = append(out, row[1])
		}
		return strings.Join(out, " ")
	}
	if got := shown(); got != strings.Join([]string{newest, over, oldest}, " ") {
		t.Fatalf("before a sort the list shows %s", got)
	}
	listed := ts.ids(t, assistantA, "/triggers")

	if code := post(sorted(over, oldest, newest)); code != http.StatusNoContent {
		t.Fatalf("the order answered %d", code)
	}
	want := strings.Join([]string{over, oldest, newest}, " ")
	if got := shown(); got != want {
		t.Fatalf("the list shows %s, want %s", got, want)
	}
	if first := ts.page(t, GlobalTriggersPath).Header().Get("Location"); first != GlobalTriggerURL(over, "") {
		t.Errorf("the area opens %s", first)
	}
	if got := ts.ids(t, assistantA, "/triggers"); got != listed {
		t.Errorf("trigger-list reads %q, before the sort %q", got, listed)
	}
	page := ts.page(t, "/ctx/triggers").Body.String()
	if !strings.Contains(page, "data-trigger-state>Expired<") || strings.Contains(page, "Done and expired") || strings.Contains(page, "text-danger") {
		t.Error("the row of the expired one does not say so calmly")
	}

	for body, code := range map[string]int{
		"not json": http.StatusBadRequest,
		sorted(make([]string, maxTriggerOrderIDs+1)...): http.StatusRequestEntityTooLarge,
		sorted("gone"): http.StatusNoContent,
		`{}`:           http.StatusNoContent,
	} {
		if got := post(body); got != code {
			t.Errorf("%.20s answered %d, want %d", body, got, code)
		}
	}
	if got := shown(); got != want {
		t.Errorf("an order that names nobody left %s", got)
	}
	if !neverForGuest(GlobalTriggersPath + "/order") {
		t.Error("a guest may sort the global triggers")
	}
}
