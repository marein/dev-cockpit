package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/cost"
)

type spentSource struct{ entries []cost.Entry }

func (s *spentSource) Coder() string       { return "claude" }
func (s *spentSource) Running(string) bool { return false }
func (s *spentSource) Collect(json.RawMessage, string, time.Time) ([]cost.Entry, json.RawMessage, error) {
	out := s.entries
	s.entries = nil
	return out, json.RawMessage(`{}`), nil
}

func TestCostsAnswerALocalCallerTheSpanAsAskedOrRefuse(t *testing.T) {
	now := time.Now()
	day := func(back int) string { return cost.AddDays(now, -back).Format("2006-01-02") }
	spent := func(project string, back int, usd float64) cost.Entry {
		return cost.Entry{Session: project, CWD: "/p/" + project, At: cost.AddDays(now, -back).Add(time.Minute), Model: "claude-opus-5-5", USD: usd}
	}
	books := cost.New(t.TempDir(), func(cwd string) cost.Place { return cost.Place{Project: filepath.Base(cwd)} },
		&spentSource{entries: []cost.Entry{spent("before", 6, 1), spent("first", 5, 2), spent("last", 3, 4), spent("after", 2, 8)}})
	if err := books.Collect(); err != nil {
		t.Fatal(err)
	}
	s := &Server{costs: books}
	r := gin.New()
	r.GET("/costs", s.handleCosts)
	get := func(query string) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/costs?"+query, nil)
		req.Header.Set("Accept", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		var answer map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
			t.Fatalf("%s: %v in %s", query, err, rec.Body)
		}
		return rec.Code, answer
	}

	code, answer := get("from=" + day(5) + "&to=" + day(3))
	if code != http.StatusOK || answer["total"] != 6.0 || answer["from"] != day(5) || answer["to"] != day(3) || answer["period"] != "" {
		t.Errorf("both days included: %d %v", code, answer)
	}
	if _, answer = get("from=" + day(3)); answer["total"] != 12.0 || answer["to"] != day(0) {
		t.Errorf("until today: %v", answer)
	}
	if _, answer = get("range=7d"); answer["total"] != 15.0 || answer["period"] != "Last 7 days" {
		t.Errorf("a named period: %v", answer)
	}
	if _, answer = get(""); answer["total"] != 15.0 || answer["period"] != "Last 30 days" {
		t.Errorf("no period: %v", answer)
	}
	if _, answer = get("range=yesterday"); answer["total"] != 0.0 || len(answer["models"].([]any)) != 0 {
		t.Errorf("a day without spend: %v", answer)
	}
	for _, query := range []string{"range=eternity", "from=nope", "to=" + day(1), "from=" + day(1) + "&to=" + day(2), "from=" + day(-1)} {
		if code, answer = get(query); code != http.StatusBadRequest || strings.Count(answer["error"].(string), ".") != 1 {
			t.Errorf("%s: %d %v", query, code, answer)
		}
	}
}

func TestThePageAndTheAnswerSplitTheSameSpendIntoAreas(t *testing.T) {
	now := time.Now()
	at := cost.DayStart(now)
	spent := func(cwd, model string, usd float64) cost.Entry {
		return cost.Entry{Session: cwd + model, CWD: cwd, At: at, Model: model, USD: usd}
	}
	place := func(cwd string) cost.Place {
		id := filepath.Base(cwd)
		switch filepath.Dir(cwd) {
		case "/ws":
			return cost.Place{Assistant: id}
		case "/trigger":
			return cost.Place{Trigger: id}
		case "/p":
			return cost.Place{Project: id}
		}
		return cost.Place{}
	}
	books := cost.New(t.TempDir(), place, &spentSource{entries: []cost.Entry{
		spent("/p/shop", "opus", 1.11), spent("/p/blog", "sonnet", 0.27), spent("/elsewhere", "opus", 0.35),
		spent("/ws/a1", "opus", 2.13), spent("/ws/a2", "sonnet", 0.19), spent("/trigger/t1", "haiku", 0.71),
	}})
	if err := books.NoteOwners(cost.Owners{Assistants: map[string]string{"a1": "Ops", "a2": "Writer"}, Triggers: map[string]string{"t1": "Nightly"}}); err != nil {
		t.Fatal(err)
	}
	if err := books.Collect(); err != nil {
		t.Fatal(err)
	}
	s := &Server{costs: books}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/costs?range=today", nil)
	charts := map[string]string{}
	var order []string
	for _, chart := range s.costBoard(c).Charts {
		order = append(order, chart.Key)
		for _, l := range chart.Legend {
			charts[chart.Key] += l.Label + " " + l.Value + ", "
		}
		charts[chart.Key] += "= " + chart.Total
	}
	if got := strings.Join(order, " "); got != "area project assistant trigger model coder" {
		t.Errorf("the charts stand as %s", got)
	}
	for key, want := range map[string]string{
		"area":      "Assistants $2.32, Projects $1.73, Global triggers $0.71, = $4.76",
		"project":   "shop $1.11, No project $0.35, blog $0.27, = $1.73",
		"assistant": "Ops $2.13, Writer $0.19, = $2.32",
		"trigger":   "Nightly $0.71, = $0.71",
		"model":     "opus $3.59, haiku $0.71, sonnet $0.46, = $4.76",
	} {
		if charts[key] != want {
			t.Errorf("the chart %s holds %s, want %s", key, charts[key], want)
		}
	}

	rec := httptest.NewRecorder()
	c, _ = gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/costs?range=today", nil)
	s.answerCosts(c)
	type share struct {
		Name string
		USD  float64
	}
	var answer struct {
		Total float64
		Areas map[string]float64

		Projects, Assistants, Triggers, Models []share
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%.2f %.2f %.2f %.2f", answer.Total, answer.Areas["projects"], answer.Areas["assistants"], answer.Areas["triggers"]); got != "4.76 1.73 2.32 0.71" {
		t.Errorf("the answer sums to %s", got)
	}
	for want, list := range map[string][]share{
		"shop 1.11,  0.35, blog 0.27":        answer.Projects,
		"Ops 2.13, Writer 0.19":              answer.Assistants,
		"Nightly 0.71":                       answer.Triggers,
		"opus 3.59, haiku 0.71, sonnet 0.46": answer.Models,
	} {
		var got []string
		for _, s := range list {
			got = append(got, fmt.Sprintf("%s %.2f", s.Name, s.USD))
		}
		if strings.Join(got, ", ") != want {
			t.Errorf("the answer lists %v, want %s", got, want)
		}
	}
}
