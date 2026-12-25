package cost

import (
	"sort"
	"time"
)

// Area is one of the three parts all spend splits into. The assistants and
// the global triggers run in no project, everything else belongs to the
// projects, spend without a project too.
type Area string

const (
	AreaProjects   Area = "projects"
	AreaAssistants Area = "assistants"
	AreaTriggers   Area = "triggers"
)

func areaOf(a Attribution) Area {
	switch a.Kind {
	case KindAssistant:
		return AreaAssistants
	case KindTrigger:
		return AreaTriggers
	}
	return AreaProjects
}

// Share is one entry of a breakdown. Session is set where the entry is one
// coder session, Coder is the CLI it ran in. Area is set in the breakdown by
// area alone, Assistant and Trigger are the id of the one whose share it is.
type Share struct {
	Kind      Kind
	Area      Area
	Project   string
	Assistant string
	Trigger   string
	Name      string
	Model     string
	Coder     string
	Session   string
	USD       float64
}

// Bucket is one step of a span's series, split by the span's dimension.
type Bucket struct {
	Start time.Time
	End   time.Time
	USD   float64
	Parts []Share
}

// Report is everything the cost surfaces show, computed from the rows alone.
// Today, Week and Month run from the start of the calendar period to now.
// The breakdowns cover the span, and Buckets cut it into steps.
type Report struct {
	Now     time.Time
	Today   float64
	Week    float64
	Month   float64
	Buckets []Bucket
	// Total is the span's spend. Areas splits it, Projects, Assistants and
	// Triggers split one area each and Models splits all of it again.
	Total      float64
	Areas      map[Area]float64
	Projects   []Share
	Assistants []Share
	Triggers   []Share
	Models     []Share
	// Unpriced counts the sessions in the range that ran a model without a
	// list price: their tokens count, no money does.
	Unpriced int
	// TopUp is the part of the range's spend that a CLI's own running total
	// holds above its logged calls, calls it made without a record.
	TopUp float64
}

// Ranges of the breakdowns: calendar periods, the one before them, and
// spans of days that end today.
const (
	RangeToday     = "today"
	RangeYesterday = "yesterday"
	RangeWeek      = "week"
	RangeLastWeek  = "lastweek"
	RangeMonth     = "month"
	RangeLastMonth = "lastmonth"
	Range7d        = "7d"
	Range30d       = "30d"
	Range90d       = "90d"
)

// DayStart is the first moment of t's day in its zone. That is midnight,
// except in a zone whose clocks jump forward at midnight: there the day
// begins with the jump, and Go would read the missing midnight as 23:00 of
// the day before.
func DayStart(t time.Time) time.Time {
	y, m, d := t.Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, t.Location())
	if _, _, sd := start.Date(); sd != d {
		if _, end := start.ZoneBounds(); !end.IsZero() {
			return end
		}
	}
	return start
}

// AddDays is the start of the day n calendar days from t's day. It counts
// from noon, which exists on every day, so no clock change moves it to a
// neighbouring date.
func AddDays(t time.Time, n int) time.Time {
	y, m, d := t.Date()
	return DayStart(time.Date(y, m, d+n, 12, 0, 0, 0, t.Location()))
}

// WeekStart is the Monday of t's week.
func WeekStart(t time.Time) time.Time {
	return AddDays(t, -((int(t.Weekday()) + 6) % 7))
}

// MonthStart is the first of t's month.
func MonthStart(t time.Time) time.Time { return AddMonths(t, 0) }

// RangeSpan answers the whole days a named range covers, the end exclusive.
// A period that is still running ends with its last day, not with now.
func RangeSpan(name string, now time.Time) (time.Time, time.Time) {
	tomorrow := AddDays(now, 1)
	switch name {
	case RangeToday:
		return DayStart(now), tomorrow
	case RangeYesterday:
		return AddDays(now, -1), DayStart(now)
	case RangeWeek:
		return WeekStart(now), AddDays(WeekStart(now), 7)
	case RangeLastWeek:
		return AddDays(WeekStart(now), -7), WeekStart(now)
	case RangeMonth:
		return MonthStart(now), AddMonths(now, 1)
	case RangeLastMonth:
		return AddMonths(now, -1), MonthStart(now)
	case Range7d:
		return AddDays(now, -6), tomorrow
	case Range90d:
		return AddDays(now, -89), tomorrow
	}
	return AddDays(now, -29), tomorrow
}

// AddMonths is the first of the month n months from t's.
func AddMonths(t time.Time, n int) time.Time {
	y, m, _ := t.Date()
	return DayStart(time.Date(y, m+time.Month(n), 1, 12, 0, 0, 0, t.Location()))
}

// Step is the width of a span's buckets.
type Step int

const (
	StepNone Step = iota
	StepHour
	StepDay
	StepWeek
	StepMonth
)

// next is where the bucket that starts at t ends. A week ends on a Monday
// and a month on a first, so a span that starts inside one begins with the
// rest of it. Hours count from the span's start, a day with a clock change
// has one more or one less.
func (st Step) next(t time.Time) time.Time {
	switch st {
	case StepHour:
		return t.Add(time.Hour)
	case StepDay:
		return AddDays(t, 1)
	case StepWeek:
		return AddDays(WeekStart(t), 7)
	}
	return AddMonths(t, 1)
}

// Dimension is what a span's buckets are split by.
type Dimension string

const (
	ByArea    Dimension = "area"
	ByProject Dimension = "project"
	ByModel   Dimension = "model"
	// BySession splits like the sessions breakdown: one coder session, or
	// one assistant or global trigger with all its sessions.
	BySession Dimension = "session"
)

// part is the share of a booking in the dimension, the fields that name it
// set and nothing else.
func (d Dimension) part(row Row) Share {
	switch d {
	case ByProject:
		return Share{Project: row.Project}
	case ByModel:
		return Share{Model: row.Model}
	case BySession:
		return sessionOf(row)
	}
	return Share{Area: areaOf(row.Attribution)}
}

// Filter narrows a report to the bookings of one area, or of one kind.
type Filter struct {
	Area Area
	Kind Kind
}

// Matches says whether a booking passes the filter.
func (f Filter) Matches(row Row) bool {
	return (f.Area == "" || areaOf(row.Attribution) == f.Area) && (f.Kind == "" || row.Kind == f.Kind)
}

// Span is what a query covers: the breakdowns from From to To, To
// exclusive, a series of Step wide buckets split By a dimension, and only
// the bookings Filter lets through, the headline numbers included. A zero
// To runs to now, a zero Step leaves the series out.
type Span struct {
	From   time.Time
	To     time.Time
	Step   Step
	By     Dimension
	Filter Filter
}

// Query reads the month files and aggregates a span of them in loc. It
// takes no lock: a month file is replaced by a rename, and a render must not
// wait on a backfill.
func (s *Service) Query(loc *time.Location, span Span) Report {
	return build(s.rows(), s.now().In(loc), span)
}

func build(rows []Row, now time.Time, span Span) Report {
	today, week, month := DayStart(now), WeekStart(now), MonthStart(now)
	r := Report{Now: now, Buckets: buckets(span), Areas: map[Area]float64{}}
	parts := make([]map[Share]*Share, len(r.Buckets))
	for i := range parts {
		parts[i] = map[Share]*Share{}
	}
	projects, models := map[string]*Share{}, map[string]*Share{}
	assistants, triggers := map[string]*Share{}, map[string]*Share{}
	unpriced := map[string]bool{}
	for _, row := range rows {
		at := row.At.In(now.Location())
		if at.After(now) || !span.Filter.Matches(row) {
			continue
		}
		if !at.Before(today) {
			r.Today += row.USD
		}
		if !at.Before(week) {
			r.Week += row.USD
		}
		if !at.Before(month) {
			r.Month += row.USD
		}
		if at.Before(span.From) || !span.To.IsZero() && !at.Before(span.To) {
			continue
		}
		if i := bucketIndex(r.Buckets, at); i >= 0 {
			r.Buckets[i].USD += row.USD
			part := span.By.part(row)
			bump(parts[i], part, part, row)
		}
		if row.TopUp {
			r.TopUp += row.USD
		}
		if row.Unpriced {
			unpriced[row.Coder+"/"+row.Session] = true
		}
		area := areaOf(row.Attribution)
		r.Total += row.USD
		r.Areas[area] += row.USD
		bump(models, row.Model, Share{Model: row.Model}, row)
		switch area {
		case AreaAssistants:
			bump(assistants, row.Assistant, Share{Assistant: row.Assistant, Name: row.Name}, row)
		case AreaTriggers:
			bump(triggers, row.Trigger, Share{Trigger: row.Trigger, Name: row.Name}, row)
		default:
			bump(projects, row.Project, Share{Project: row.Project}, row)
		}
	}
	r.Unpriced = len(unpriced)
	r.Projects = sorted(projects)
	r.Assistants = sorted(assistants)
	r.Triggers = sorted(triggers)
	r.Models = sorted(models)
	for i := range r.Buckets {
		r.Buckets[i].Parts = sorted(parts[i])
	}
	return r
}

func sessionOf(row Row) Share {
	key := Share{Kind: row.Kind, Project: row.Project, Assistant: row.Assistant, Trigger: row.Trigger, Name: row.Name}
	if row.Kind == KindCoder || row.Kind == KindOther {
		key.Coder, key.Session = row.Coder, row.Session
	}
	return key
}

// buckets cuts a span into its steps, the last one ending with the span.
func buckets(span Span) []Bucket {
	if span.Step == StepNone || span.To.IsZero() {
		return nil
	}
	var out []Bucket
	for start := span.From; start.Before(span.To); {
		end := span.Step.next(start)
		if end.After(span.To) {
			end = span.To
		}
		out = append(out, Bucket{Start: start, End: end})
		start = end
	}
	return out
}

func bucketIndex(bs []Bucket, at time.Time) int {
	i := sort.Search(len(bs), func(i int) bool { return bs[i].End.After(at) })
	if i == len(bs) || at.Before(bs[i].Start) {
		return -1
	}
	return i
}

func bump[K comparable](m map[K]*Share, key K, init Share, row Row) {
	s, ok := m[key]
	if !ok {
		s = &init
		m[key] = s
	}
	s.USD += row.USD
}

func sorted[K comparable](m map[K]*Share) []Share {
	out := make([]Share, 0, len(m))
	for _, s := range m {
		out = append(out, *s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].USD != out[j].USD {
			return out[i].USD > out[j].USD
		}
		return out[i].Name+out[i].Project+out[i].Model < out[j].Name+out[j].Project+out[j].Model
	})
	return out
}
