package cli

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/cost"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/web"
	"github.com/marein/dev-cockpit/internal/web/render"
)

var costNow = time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)

// showCosts runs cost-show against the period parser and the answer of the
// /costs handler, so a name or a key only one side knows fails here.
func showCosts(t *testing.T, report cost.Report, args ...string) (string, error) {
	t.Helper()
	dir := cockpit(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		period, err := render.ParseCostPeriod(r.URL.Query(), costNow)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(web.CostsAnswer(period, report))
	})
	var out strings.Builder
	cmd := newCostShowCommand(&inspectOptions{stateDir: dir})
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	cmd.SetOut(&out)
	cmd.SetArgs(append([]string{}, args...))
	err := cmd.Execute()
	return out.String(), err
}

const costHead = "Spend at API list price.\nToday $1.50, this week $4.00, this month $12.25.\n"

// costReport books the named projects, assistants, global triggers and models,
// the first ones the most. The model m spends all of it where none is named.
func costReport(projects, assistants, triggers, models string) cost.Report {
	r := cost.Report{Today: 1.5, Week: 4, Month: 12.25, Areas: map[cost.Area]float64{}}
	list := func(names string, unit float64, share func(string) cost.Share) (shares []cost.Share, sum float64) {
		for i, name := range strings.Fields(names) {
			s := share(name)
			s.USD = float64(9-i) * unit
			shares, sum = append(shares, s), sum+s.USD
		}
		return shares, sum
	}
	named := func(name string) cost.Share { return cost.Share{Name: name} }
	model := func(name string) cost.Share { return cost.Share{Model: name} }
	r.Projects, r.Areas[cost.AreaProjects] = list(projects, 1, func(name string) cost.Share { return cost.Share{Project: name} })
	r.Assistants, r.Areas[cost.AreaAssistants] = list(assistants, 0.1, named)
	r.Triggers, r.Areas[cost.AreaTriggers] = list(triggers, 0.01, named)
	r.Total = r.Areas[cost.AreaProjects] + r.Areas[cost.AreaAssistants] + r.Areas[cost.AreaTriggers]
	if r.Models, _ = list(models, 1, model); len(r.Models) == 0 && r.Total > 0 {
		r.Models = []cost.Share{{Model: "m", USD: r.Total}}
	}
	return r
}

func TestCostShowSplitsThePeriodIntoAreasAndLists(t *testing.T) {
	report := cost.Report{
		Today: 1.5, Week: 4, Month: 12.25, Total: 18.25,
		Areas:      map[cost.Area]float64{cost.AreaProjects: 12.25, cost.AreaAssistants: 3.5, cost.AreaTriggers: 2.5},
		Projects:   []cost.Share{{Project: "shop", USD: 8}, {USD: 4.25}},
		Assistants: []cost.Share{{Name: "Ops", USD: 3}, {USD: 0.5}},
		Triggers:   []cost.Share{{Name: "Weekly review", USD: 2}, {USD: 0.5}},
		Models:     []cost.Share{{Model: "claude-opus-5-5", USD: 18}, {USD: 0.25}, {Model: "qwen3:8b"}},
		Unpriced:   2,
	}
	got, err := showCosts(t, report)
	want := costHead + "This month, 2026-12-01 to 2026-12-31: $18.25 in total, projects $12.25, assistants $3.50, global triggers $2.50.\n" +
		"By project:\n  shop $8.00\n  (no project) $4.25\n" +
		"By assistant:\n  Ops $3.00\n  (unnamed) $0.50\n" +
		"By global trigger:\n  Weekly review $2.00\n  (unnamed) $0.50\n" +
		"By model:\n  claude-opus-5-5 $18.00\n  (unnamed) $0.25\n  qwen3:8b $0.00\n" +
		"2 sessions ran a model without a list price, their tokens are counted, no spend.\n"
	if err != nil || got != want {
		t.Fatalf("%v\n%swant:\n%s", err, got, want)
	}
}

func TestCostShowLeavesOutAListWithoutSpend(t *testing.T) {
	const period = "This month, 2026-12-01 to 2026-12-31: "
	free := cost.Report{Today: 1.5, Week: 4, Month: 12.25, Unpriced: 3, Projects: []cost.Share{{Project: "shop"}}, Models: []cost.Share{{Model: "qwen3:8b"}}}
	const note = "3 sessions ran a model without a list price, their tokens are counted, no spend.\n"
	for name, c := range map[string]struct {
		report     cost.Report
		args, want string
	}{
		"assistants alone": {costReport("", "Ops", "", ""), "", period + "$0.90 in total, projects $0.00, assistants $0.90, global triggers $0.00.\nBy assistant:\n  Ops $0.90\nBy model:\n  m $0.90\n"},
		"no assistants":    {costReport("shop", "", "Night", ""), "", period + "$9.09 in total, projects $9.00, assistants $0.00, global triggers $0.09.\nBy project:\n  shop $9.00\nBy global trigger:\n  Night $0.09\nBy model:\n  m $9.09\n"},
		"nothing priced":   {free, "", period + "$0.00 in total, projects $0.00, assistants $0.00, global triggers $0.00.\n" + note},
		"a free match":     {free, "--contains qwen", period + "$0.00 in total, projects $0.00, assistants $0.00, global triggers $0.00.\nNo project, assistant, global trigger or model that spent in this period has \"qwen\" in its name.\n"},
	} {
		if got, err := showCosts(t, c.report, strings.Fields(c.args)...); err != nil || got != costHead+c.want {
			t.Errorf("%s: %v\n%swant:\n%s", name, err, got, costHead+c.want)
		}
	}
}

func TestCostShowTakesThePeriodsOfThePage(t *testing.T) {
	for args, want := range map[string]string{
		"--range today":                     "Today, 2026-12-24",
		"--range yesterday":                 "Yesterday, 2026-12-23",
		"--range week":                      "This week, 2026-12-21 to 2026-12-27",
		"--range lastweek":                  "Last week, 2026-12-14 to 2026-12-20",
		"--range month":                     "This month, 2026-12-01 to 2026-12-31",
		"--range lastmonth":                 "Last month, 2026-11-01 to 2026-11-30",
		"--range 7d":                        "Last 7 days, 2026-12-18 to 2026-12-24",
		"--range 30d":                       "Last 30 days, 2026-11-25 to 2026-12-24",
		"--range 90d":                       "Last 90 days, 2026-09-26 to 2026-12-24",
		"--from 2026-12-01 --to 2026-12-10": "2026-12-01 to 2026-12-10",
		"--from 2026-12-10 --to 2026-12-10": "2026-12-10",
		"--from 2026-12-20":                 "2026-12-20 to 2026-12-24",
		"--from 2026-12-24":                 "2026-12-24",
		"--from 2001-01-01 --to 2001-01-31": "2001-01-01 to 2001-01-31",
	} {
		got, err := showCosts(t, costReport("shop", "", "", ""), strings.Fields(args)...)
		if full := costHead + want + ": $9.00 in total, projects $9.00, assistants $0.00, global triggers $0.00.\nBy project:\n  shop $9.00\nBy model:\n  m $9.00\n"; err != nil || got != full {
			t.Errorf("%s: %v\n%swant:\n%s", args, err, got, full)
		}
		got, err = showCosts(t, costReport("", "", "", ""), strings.Fields(args)...)
		if full := costHead + want + ": nothing booked.\n"; err != nil || got != full {
			t.Errorf("%s without spend: %v\n%swant:\n%s", args, err, got, full)
		}
	}
	if help := newCostShowCommand(&inspectOptions{}).UsageString(); !strings.Contains(help, "today, yesterday, week, lastweek, month, lastmonth, 7d, 30d, 90d") {
		t.Errorf("the help does not name the periods:\n%s", help)
	}
}

func TestCostShowRefusesAPeriodItCannotRead(t *testing.T) {
	const ranges = "No such range, --range takes one of today, yesterday, week, lastweek, month, lastmonth, 7d, 30d, 90d."
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--to", "2026-12-10"}, "--to needs --from."},
		{[]string{"--range", "week", "--from", "2026-12-10"}, "Give --range, or --from and --to, not both."},
		{[]string{"--range", "week", "--to", "2026-12-10"}, "Give --range, or --from and --to, not both."},
		{[]string{"--range", "month", "--from", "2026-12-10", "--to", "2026-12-11"}, "Give --range, or --from and --to, not both."},
		{[]string{"--range", "year"}, ranges},
		{[]string{"--range", "custom"}, ranges},
		{[]string{"--range", ""}, ranges},
		{[]string{"--from", "2026-02-30"}, "--from is not a date, write it like 2026-12-24."},
		{[]string{"--from", ""}, "--from is not a date, write it like 2026-12-24."},
		{[]string{"--from", "2026-12-01", "--to", "10.12.2026"}, "--to is not a date, write it like 2026-12-24."},
		{[]string{"--from", "2026-12-01", "--to", ""}, "--to is not a date, write it like 2026-12-24."},
		{[]string{"--from", "2026-12-10", "--to", "2026-12-01"}, "--from 2026-12-10 is after --to 2026-12-01."},
		{[]string{"--from", "2026-12-25"}, "--from 2026-12-25 is after today, 2026-12-24."},
	} {
		if got, err := showCosts(t, costReport("shop", "", "", ""), c.args...); err == nil || err.Error() != c.want || got != "" {
			t.Errorf("%q = %v, printed %q, want %s", c.args, err, got, c.want)
		}
	}
}

func TestCostShowCapsEveryListUnlessAllIsAsked(t *testing.T) {
	const cut = "  and 1 more, --all lists every one\n"
	lists := func(sixth, seventh string) string {
		return "By project:\n  p1 $9.00\n  p2 $8.00\n  p3 $7.00\n  p4 $6.00\n  p5 $5.00\n" + sixth +
			"By assistant:\n  a1 $0.90\n  a2 $0.80\n  a3 $0.70\n  a4 $0.60\n  a5 $0.50\n" +
			"By global trigger:\n  t1 $0.09\n  t2 $0.08\n  t3 $0.07\n  t4 $0.06\n  t5 $0.05\n" + sixth +
			"By model:\n  m1 $9.00\n  m2 $8.00\n  m3 $7.00\n  m4 $6.00\n  m5 $5.00\n" + seventh
	}
	report := costReport("p1 p2 p3 p4 p5 p6", "a1 a2 a3 a4 a5", "t1 t2 t3 t4 t5 t6", "m1 m2 m3 m4 m5 m6 m7")
	for args, want := range map[string]string{
		"": lists(cut, "  and 2 more, --all lists every one\n"),
		"--all": strings.Replace(strings.Replace(lists("", "  m6 $4.00\n  m7 $3.00\n"),
			"  p5 $5.00\n", "  p5 $5.00\n  p6 $4.00\n", 1), "  t5 $0.05\n", "  t5 $0.05\n  t6 $0.04\n", 1),
	} {
		got, err := showCosts(t, report, strings.Fields(args)...)
		if full := costHead + "This month, 2026-12-01 to 2026-12-31: $42.89 in total, projects $39.00, assistants $3.50, global triggers $0.39.\n" + want; err != nil || got != full {
			t.Errorf("%q: %v\n%swant:\n%s", args, err, got, full)
		}
	}
}

func TestCostShowFindsAWordPastTheCapInEveryList(t *testing.T) {
	report := costReport("a b c d e Shop shop-web", "a1 a2 a3 a4 a5 Shopkeeper", "t1 t2 t3 t4 t5 Night", "m1 m2 m3 m4 m5 shop-model")
	report.Projects = append(report.Projects, cost.Share{USD: 0.5})
	const total = "This month, 2026-12-01 to 2026-12-31: $46.29 in total, projects $42.00, assistants $3.90, global triggers $0.39.\n"
	for args, want := range map[string]string{
		"--contains sHOP": "2 projects, 1 assistant, 0 global triggers and 1 model with \"sHOP\" in the name:\n" +
			"By project:\n  Shop $4.00\n  shop-web $3.00\nBy assistant:\n  Shopkeeper $0.40\nBy model:\n  shop-model $4.00\n",
		"--contains web":     "1 project, 0 assistants, 0 global triggers and 0 models with \"web\" in the name:\nBy project:\n  shop-web $3.00\n",
		"--contains NIGHT":   "0 projects, 0 assistants, 1 global trigger and 0 models with \"NIGHT\" in the name:\nBy global trigger:\n  Night $0.04\n",
		"--contains project": "No project, assistant, global trigger or model that spent in this period has \"project\" in its name.\n",
	} {
		if got, err := showCosts(t, report, strings.Fields(args)...); err != nil || got != costHead+total+want {
			t.Errorf("%s: %v\n%swant:\n%s", args, err, got, costHead+total+want)
		}
	}

	many := costReport("p1 p2 p3 p4 p5 p6", "", "", "")
	got, err := showCosts(t, many, "--contains", "p")
	if err != nil || !strings.Contains(got, "6 projects, 0 assistants, 0 global triggers and 0 models with") || !strings.HasSuffix(got, "  p5 $5.00\n  and 1 more, --all lists every one\n") {
		t.Errorf("more matches than the cap: %v\n%s", err, got)
	}
	if got, err = showCosts(t, many, "--contains", "p", "--all"); err != nil || !strings.HasSuffix(got, "  p5 $5.00\n  p6 $4.00\n") {
		t.Errorf("every match: %v\n%s", err, got)
	}
}

func TestThePlacerReadsAWorkspaceElseTheProject(t *testing.T) {
	stateDir := t.TempDir()
	_, workspace, err := assistant.New(stateDir, assistantCoders{}, assistant.Cockpit{StateDir: stateDir})
	if err != nil {
		t.Fatalf("assistant: %v", err)
	}
	root := t.TempDir()
	place := costPlacer(workspace, project.NewRepository(root, nil))
	for cwd, want := range map[string]cost.Place{
		workspace.Dir("ops-0001"):                            {Assistant: "ops-0001"},
		workspace.Dir("gone-0001"):                           {Assistant: "gone-0001"},
		workspace.TriggerDir("trig-0001"):                    {Trigger: "trig-0001"},
		filepath.Join(root, "shop"):                          {Project: "shop"},
		filepath.Join(assistant.Root(stateDir), "workspace"): {},
	} {
		if got := place(cwd); got != want {
			t.Errorf("%s = %+v, want %+v", cwd, got, want)
		}
	}
}
