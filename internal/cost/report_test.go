package cost

import (
	"math"
	"testing"
	"time"
)

func TestRangeSpansCoverWholeDays(t *testing.T) {
	now := time.Date(2026, 10, 7, 15, 0, 0, 0, time.UTC)
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	cases := map[string][2]time.Time{
		RangeToday:     {day(10, 7), day(10, 8)},
		RangeYesterday: {day(10, 6), day(10, 7)},
		RangeWeek:      {day(10, 5), day(10, 12)},
		RangeLastWeek:  {day(9, 28), day(10, 5)},
		RangeMonth:     {day(10, 1), day(11, 1)},
		RangeLastMonth: {day(9, 1), day(10, 1)},
		Range7d:        {day(10, 1), day(10, 8)},
		Range30d:       {day(9, 8), day(10, 8)},
		Range90d:       {day(7, 10), day(10, 8)},
		"nonsense":     {day(9, 8), day(10, 8)},
	}
	for name, want := range cases {
		from, to := RangeSpan(name, now)
		if !from.Equal(want[0]) || !to.Equal(want[1]) {
			t.Errorf("%s = %v to %v, want %v to %v", name, from, to, want[0], want[1])
		}
	}
}

func TestBucketsCutASpanIntoItsSteps(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}
	clockBack := time.Date(2026, 10, 25, 12, 0, 0, 0, loc)
	if got := len(buckets(Span{From: DayStart(clockBack), To: AddDays(clockBack, 1), Step: StepHour})); got != 25 {
		t.Errorf("the day the clock goes back has %d hours, want 25", got)
	}
	from := time.Date(2026, 7, 10, 0, 0, 0, 0, loc)
	weeks := buckets(Span{From: from, To: time.Date(2026, 10, 8, 0, 0, 0, 0, loc), Step: StepWeek})
	if first := weeks[0]; first.Start != from || first.End.Weekday() != time.Monday || first.End.Day() != 13 {
		t.Errorf("the first week %v to %v, want the rest of the week the span starts in", first.Start, first.End)
	}
	if last := weeks[len(weeks)-1]; last.End.Day() != 8 || last.Start.Day() != 5 {
		t.Errorf("the last week %v to %v, want it to end with the span", last.Start, last.End)
	}
	months := buckets(Span{From: time.Date(2026, 1, 15, 0, 0, 0, 0, loc), To: time.Date(2026, 4, 1, 0, 0, 0, 0, loc), Step: StepMonth})
	if len(months) != 3 || months[1].Start.Month() != time.February || months[1].Start.Day() != 1 {
		t.Errorf("months %v", months)
	}
	if buckets(Span{From: from}) != nil {
		t.Error("a span without a step has buckets")
	}
}

func TestFilterMatchesEveryFieldItSets(t *testing.T) {
	shop := Row{Coder: "claude", Session: "s1", Model: "opus", Attribution: Attribution{Kind: KindCoder, Project: "shop", Name: "fix"}}
	loose := Row{Coder: "claude", Session: "s2", Attribution: Attribution{Kind: KindOther}}
	ops := Row{Coder: "claude", Session: "s3", Model: "sonnet", Attribution: Attribution{Kind: KindAssistant, Assistant: "ops", Name: "ops"}}
	nightly := Row{Coder: "claude", Session: "s4", Attribution: Attribution{Kind: KindTrigger, Trigger: "nightly", Name: "nightly"}}
	cases := []struct {
		f    Filter
		want [4]bool
	}{
		{Filter{}, [4]bool{true, true, true, true}},
		{Filter{Area: AreaProjects}, [4]bool{true, true, false, false}},
		{Filter{Area: AreaAssistants}, [4]bool{false, false, true, false}},
		{Filter{Area: AreaTriggers}, [4]bool{false, false, false, true}},
		{Filter{Area: AreaProjects, Kind: KindOther}, [4]bool{false, true, false, false}},
		{Filter{Kind: KindCoder}, [4]bool{true, false, false, false}},
		{Filter{Kind: KindAssistant}, [4]bool{false, false, true, false}},
		{Filter{Kind: KindTrigger}, [4]bool{false, false, false, true}},
	}
	for _, c := range cases {
		for i, row := range []Row{shop, loose, ops, nightly} {
			if got := c.f.Matches(row); got != c.want[i] {
				t.Errorf("%+v on row %d = %v", c.f, i, got)
			}
		}
	}
}

func TestQueryFiltersEverythingAndSplitsTheBuckets(t *testing.T) {
	now := time.Date(2026, 10, 7, 15, 0, 0, 0, time.UTC)
	at := func(d, h int) time.Time { return time.Date(2026, 10, d, h, 0, 0, 0, time.UTC) }
	l := ledger{Rows: []Row{
		{At: at(7, 9), Coder: "claude", Session: "a", Model: "opus", Attribution: Attribution{Kind: KindCoder, Project: "shop"}, USD: 2, Tokens: Tokens{Output: 100}},
		{At: at(7, 10), Coder: "claude", Session: "b", Model: "sonnet", Attribution: Attribution{Kind: KindAssistant, Assistant: "ops", Name: "ops"}, USD: 1, Tokens: Tokens{Output: 50}},
		{At: at(5, 10), Coder: "claude", Session: "a", Model: "opus", Attribution: Attribution{Kind: KindCoder, Project: "shop"}, USD: 4},
		{At: at(1, 10), Coder: "claude", Session: "c", Model: "opus", Attribution: Attribution{Kind: KindCoder, Project: "blog"}, USD: 8},
	}}
	from, to := RangeSpan(RangeWeek, now)
	r := build(l.Rows, now, Span{From: from, To: to, Step: StepDay, By: ByModel})
	if len(r.Buckets) != 7 || !near(r.Total, 7) {
		t.Fatalf("buckets %d total %v", len(r.Buckets), r.Total)
	}
	today := r.Buckets[2]
	if !near(today.USD, 3) || len(today.Parts) != 2 || today.Parts[0].Model != "opus" || !near(today.Parts[0].USD, 2) {
		t.Fatalf("today %+v", today)
	}
	r = build(l.Rows, now, Span{From: from, To: to, Step: StepDay, By: ByProject, Filter: Filter{Kind: KindCoder}})
	if !near(r.Total, 6) || !near(r.Today, 2) || !near(r.Month, 14) || len(r.Projects) != 1 || r.Buckets[2].Parts[0].Project != "shop" {
		t.Fatalf("filtered %+v", r)
	}
	r = build(l.Rows, now, Span{From: from, To: to, Step: StepDay, By: BySession, Filter: Filter{Area: AreaAssistants}})
	if parts := r.Buckets[2].Parts; len(parts) != 1 || parts[0].Assistant != "ops" || parts[0].Session != "" || !near(parts[0].USD, 1) {
		t.Fatalf("by session %+v", parts)
	}
	from, to = RangeSpan(RangeLastWeek, now)
	r = build(l.Rows, now, Span{From: from, To: to, Step: StepDay})
	if !near(r.Total, 8) || !near(r.Buckets[3].USD, 8) {
		t.Fatalf("last week total %v", r.Total)
	}
}

// The amounts sum to binary fractions that round, so a part that is lost or
// counted twice shows in the cents.
func TestTheAreasAddUpToTheTotalAndToTheModels(t *testing.T) {
	now := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	owners := []Attribution{
		{Kind: KindCoder, Project: "shop", Name: "fix"},
		{Kind: KindOther, Project: "blog"},
		{Kind: KindOther},
		{Kind: KindAssistant, Assistant: "a1", Name: "shop"},
		{Kind: KindAssistant, Assistant: "a2", Name: "Ops"},
		{Kind: KindTrigger, Trigger: "t1", Name: "shop"},
	}
	var rows []Row
	want := map[Area]float64{}
	for i := range 300 {
		rows = append(rows, Row{At: now.Add(-time.Duration(i) * 7 * time.Hour), Coder: "claude", Session: "s", Model: []string{"opus", "sonnet", "haiku", ""}[i%4], Attribution: owners[i%len(owners)], USD: float64(i%37)*0.1 + 0.013})
	}
	cents := func(v float64) int64 { return int64(math.Round(v * 100)) }
	sum := func(shares []Share) (sum float64) {
		for _, s := range shares {
			sum += s.USD
		}
		return sum
	}
	for _, name := range []string{RangeWeek, RangeLastWeek, Range7d, RangeMonth, RangeLastMonth, Range30d, Range90d} {
		from, to := RangeSpan(name, now)
		clear(want)
		for _, row := range rows {
			if !row.At.Before(from) && row.At.Before(to) {
				switch row.Kind {
				case KindAssistant:
					want[AreaAssistants] += row.USD
				case KindTrigger:
					want[AreaTriggers] += row.USD
				default:
					want[AreaProjects] += row.USD
				}
			}
		}
		span := Span{From: from, To: to, Step: StepDay, By: ByArea}
		r := build(rows, now, span)
		if len(want) != 3 || r.Total <= 0 {
			t.Fatalf("%s covers %v", name, want)
		}
		for area, list := range map[Area][]Share{AreaProjects: r.Projects, AreaAssistants: r.Assistants, AreaTriggers: r.Triggers} {
			if cents(r.Areas[area]) != cents(want[area]) || cents(sum(list)) != cents(want[area]) {
				t.Errorf("%s: %s is %v, its list %v, want %v", name, area, r.Areas[area], sum(list), want[area])
			}
		}
		areas := r.Areas[AreaProjects] + r.Areas[AreaAssistants] + r.Areas[AreaTriggers]
		if len(r.Areas) != 3 || cents(areas) != cents(r.Total) || cents(sum(r.Models)) != cents(r.Total) {
			t.Errorf("%s: areas %v, models %v, total %v", name, areas, sum(r.Models), r.Total)
		}
		bars := map[Area]float64{}
		for _, b := range r.Buckets {
			for _, p := range b.Parts {
				bars[p.Area] += p.USD
			}
		}
		for area, v := range want {
			if cents(bars[area]) != cents(v) {
				t.Errorf("%s: the bars of %s hold %v, want %v", name, area, bars[area], v)
			}
		}
		if len(r.Projects) != 3 {
			t.Errorf("%s: an assistant or a trigger stands among the projects: %+v", name, r.Projects)
		}
		span.By, span.Filter = ByProject, Filter{Area: AreaProjects}
		projects := map[string]float64{}
		for _, b := range build(rows, now, span).Buckets {
			for _, p := range b.Parts {
				projects[p.Project] += p.USD
			}
		}
		if cents(projects["shop"]+projects["blog"]+projects[""]) != cents(want[AreaProjects]) || len(projects) != 3 {
			t.Errorf("%s: the bars by project hold %v, want %v", name, projects, want[AreaProjects])
		}
	}
}
