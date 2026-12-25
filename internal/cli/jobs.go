package cli

import (
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/plaintext"
	"github.com/spf13/cobra"
)

func newJobsCommand(opts *inspectOptions) *cobra.Command {
	var filter jobsFilter
	since := ""
	cmd := &cobra.Command{
		Use:   "job-list",
		Short: "Show the coders an assistant is steering",
		Long: "Show the steered jobs: what each one has to reach, what is left of its checks " +
			"and of its time, and what the last check said. A coder you steer is yours to " +
			"write into; every other terminal belongs to the user or to another assistant. " +
			"It lists your own jobs; `--assistant all` lists every assistant's, each line " +
			"naming who steers it, and `--assistant <id>` lists one other's. Run outside a " +
			"turn, or by a global trigger, it lists everybody's. " +
			"Every open job is listed; the closed ones are capped at the recent ones, " +
			"counted per state under their header, and stand as their line alone: their state " +
			"says what became of them, and `job-show <terminal>` brings the criterion and the " +
			"last report back whole. A long criterion is cut and says so. " +
			"`--contains`, `--state` and `--since` narrow the list before the cap, so they " +
			"reach jobs the capped list never shows; `--full` prints the criteria whole and " +
			"gives a closed job those two lines back, and composes with them; `--all` lifts " +
			"the cap. Reads only, changes nothing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ready, err := filter.parse(since, time.Now())
			if err != nil {
				return err
			}
			return runJobs(cmd.OutOrStdout(), *opts, ready)
		},
	}
	cmd.Flags().StringVar(&filter.Contains, "contains", "", "list only jobs carrying this word in the name, task, criterion or last check")
	cmd.Flags().StringVar(&filter.State, "state", "", "list only jobs in this state (steering, done, blocked, expired, stopped)")
	cmd.Flags().StringVar(&since, "since", "", "list only jobs that changed since then, a span like 24h or a date like 2026-03-04")
	cmd.Flags().BoolVar(&filter.All, "all", false, "list every closed job instead of the recent ones")
	cmd.Flags().BoolVar(&filter.Full, "full", false, "show the criteria whole, without the cut")
	cmd.Flags().StringVar(&filter.Assistant, "assistant", "", "whose jobs to list: an assistant id, or all (default: your own)")
	return cmd
}

// jobLine is one job in the job-list output.
type jobLine struct {
	Terminal string
	// Owner and OwnerName are the assistant steering this job. They are printed
	// only in a listing that spans more than one, where "whose is this" is the
	// question the listing exists to answer.
	Owner     string
	OwnerName string
	Name      string
	Project   string
	Coder     string
	State     string
	Open      bool
	Wakes     int
	MaxWakes  int
	ExpiresAt time.Time
	// ChangedAt is when something last happened on this job, which is what
	// `--since` asks about: the last write, or when it was made if it was never
	// written to again.
	ChangedAt time.Time
	Task      string
	DoneWhen  string
	Note      string
	NoteAt    time.Time
}

// jobsFilter is what a job-list call asks for. The store keeps far more jobs than
// a list may print, and the cap alone made everything behind it unreachable,
// including the terminal ids `job-show` needs. So the filters run before the cap:
// a narrowed call reaches jobs the plain one never shows.
type jobsFilter struct {
	Contains string
	State    string
	// Assistant is whose jobs are listed: one id, the word all, or empty for
	// the caller's own. It is not part of keeps below, it decides which stores
	// are read at all.
	Assistant string
	// Since is the moment a job must have changed after, already resolved from
	// the flag, and SinceRaw is what the caller wrote, for the line that says
	// what was filtered.
	Since    time.Time
	SinceRaw string
	All      bool
	Full     bool
}

// jobStates are the states a job can be in, in the order the counts are
// printed. It is also what `--state` accepts, so a typo is refused with the
// list instead of printing an empty report.
var jobStates = []string{"steering", "done", "blocked", "expired", "stopped"}

// parse resolves the flags into what the filter matches on, and refuses what
// it cannot: a state that does not exist, and a `--since` that is neither a
// span nor a date.
func (f jobsFilter) parse(since string, now time.Time) (jobsFilter, error) {
	f.Contains = strings.TrimSpace(f.Contains)
	f.State = strings.ToLower(strings.TrimSpace(f.State))
	if f.State != "" && !slices.Contains(jobStates, f.State) {
		return f, fmt.Errorf("No job is in state %q. The states are %s.", f.State, strings.Join(jobStates, ", "))
	}
	f.SinceRaw = strings.TrimSpace(since)
	if f.SinceRaw == "" {
		return f, nil
	}
	moment, err := parseSince(f.SinceRaw, now)
	if err != nil {
		return f, err
	}
	f.Since = moment
	return f, nil
}

// keeps answers whether one job survives the filter. The word is looked for in
// what a person would search by: the coder's name, the task, the criterion and
// what the last check said. Compared case insensitively, the way
// `assistant-list --contains` compares.
func (f jobsFilter) keeps(job jobLine) bool {
	if f.State != "" && job.State != f.State {
		return false
	}
	if !f.Since.IsZero() && job.ChangedAt.Before(f.Since) {
		return false
	}
	if f.Contains == "" {
		return true
	}
	needle := strings.ToLower(f.Contains)
	for _, field := range []string{job.Name, job.Task, job.DoneWhen, job.Note} {
		if strings.Contains(strings.ToLower(field), needle) {
			return true
		}
	}
	return false
}

// on reports whether anything was narrowed at all.
func (f jobsFilter) on() bool {
	return f.Contains != "" || f.State != "" || !f.Since.IsZero()
}

// parseSince reads what a caller writes for a point in time: a span back from
// now, "24h", or a date, with or without the time of day. Both forms exist
// because both questions do, "what happened while I was away" and "what
// happened on Tuesday". A date is read in the local zone, which is the one the
// output prints in.
func parseSince(raw string, now time.Time) (time.Time, error) {
	if span, err := time.ParseDuration(raw); err == nil {
		if span <= 0 {
			return time.Time{}, fmt.Errorf("A --since of %q looks backwards. Give a span back from now, like 24h.", raw)
		}
		return now.Add(-span), nil
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02"} {
		if moment, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return moment, nil
		}
	}
	return time.Time{}, fmt.Errorf("A --since of %q is neither a span nor a date. Write a span like 24h or 90m, or a date like 2026-03-04, optionally with a time: \"2026-03-04 09:30\".", raw)
}

// jobsReport is everything the job-list command prints, kept as data so the
// formatting stays testable without a state directory.
type jobsReport struct {
	Now    time.Time
	Jobs   []jobLine
	Filter jobsFilter
	// Dropped is how many jobs the filter took out, so the output can say that
	// the list is a part of what is stored and not all of it.
	Dropped int
	// Owners says the listing spans more than one assistant, so every line
	// names who steers it.
	Owners bool
}

func runJobs(out io.Writer, opts inspectOptions, filter jobsFilter) error {
	stateDir, err := filesystem.ExpandHome(opts.stateDir)
	if err != nil {
		return fmt.Errorf("failed to read the cockpit configuration: %w", err)
	}
	store := assistant.NewStore(stateDir)
	registry := assistant.NewJobs(store)
	own := opts.assistantID
	if isGlobalTrigger(store, own) {
		own = ""
	}
	owner, everybody := jobsOwner(filter.Assistant, own)
	jobs := registry.All()
	if !everybody {
		// The owner becomes a directory name, so only an id may be one.
		if !assistant.ValidID(owner) {
			return fmt.Errorf("No assistant %q. `assistant-list` names the ones there are.", owner)
		}
		jobs = registry.Of(owner).List()
	}
	names := assistantNames(store)
	// The same order the assistant page and the thread use, from the same
	// function: open jobs first, then the newest.
	assistant.SortJobs(jobs)

	report := jobsReport{Now: time.Now(), Filter: filter, Owners: everybody}
	for _, job := range jobs {
		line := jobLineFrom(job)
		if everybody {
			line.OwnerName = names[line.Owner]
		}
		if !filter.keeps(line) {
			report.Dropped++
			continue
		}
		report.Jobs = append(report.Jobs, line)
	}
	_, err = io.WriteString(out, formatJobs(report))
	return err
}

// jobsOwner resolves whose jobs a call is about. The caller's own is the
// default, own being what the group's --as flag named, so a turn asks about
// itself with the flag it carries anyway; a shell and a global trigger have no
// assistant to be and see everybody's, which is the honest answer to a question nobody can
// attribute.
func jobsOwner(asked, own string) (owner string, everybody bool) {
	asked = strings.TrimSpace(asked)
	if strings.EqualFold(asked, "all") {
		return "", true
	}
	if asked != "" {
		return asked, false
	}
	if own = strings.TrimSpace(own); own != "" {
		return own, false
	}
	return "", true
}

// isGlobalTrigger reports whether --as names a global trigger.
func isGlobalTrigger(store *assistant.Store, id string) bool {
	_, ok := assistant.NewTriggers(store).Of(assistant.GlobalOwner).Get(strings.TrimSpace(id))
	return ok
}

// assistantNames is what each assistant is called, by id, for a listing that
// names who steers what.
func assistantNames(store *assistant.Store) map[string]string {
	out := map[string]string{}
	for _, entry := range store.List() {
		out[entry.ID] = entry.Title
	}
	return out
}

func jobLineFrom(job assistant.Job) jobLine {
	changed := job.UpdatedAt
	if changed.IsZero() {
		changed = job.CreatedAt
	}
	return jobLine{
		Terminal:  job.Terminal,
		Owner:     job.Owner,
		Name:      job.Name,
		Project:   job.Project,
		Coder:     job.CoderID,
		State:     string(job.State),
		Open:      job.State.Open(),
		Wakes:     job.Wakes,
		MaxWakes:  job.MaxWakes,
		ExpiresAt: job.ExpiresAt,
		ChangedAt: changed,
		Task:      job.Task,
		DoneWhen:  job.DoneWhen,
		Note:      job.Note,
		NoteAt:    job.NoteAt,
	}
}

func newJobCommand(opts *inspectOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "job-show <terminal>",
		Short: "Show one job in full",
		Long: "Show everything one job holds, nothing cut: the criterion, the task, " +
			"the state, the spent checks, the time left, who steers it, and the whole report " +
			"the last check left. It finds the job whoever owns it, so it is also how you " +
			"see that a coder is taken. `job-list` keeps its list short on purpose; this is " +
			"where a single job is looked up. Reads only, changes nothing.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runJob(cmd.OutOrStdout(), *opts, args[0])
		},
	}
}

func runJob(out io.Writer, opts inspectOptions, terminal string) error {
	stateDir, err := filesystem.ExpandHome(opts.stateDir)
	if err != nil {
		return fmt.Errorf("failed to read the cockpit configuration: %w", err)
	}
	terminal = strings.TrimSpace(terminal)
	store := assistant.NewStore(stateDir)
	// The same lookup the watcher decides ownership with: a terminal that was
	// steered, released and steered again by somebody else has an entry in
	// both stores, and the open one is the job, whoever's directory comes
	// first in the list.
	job, ok := assistant.NewJobs(store).Find(terminal)
	if !ok {
		return fmt.Errorf("No job steers %q. `job-list` lists the terminals that have one.", terminal)
	}
	line := jobLineFrom(job)
	line.OwnerName = assistantNames(store)[job.Owner]
	_, err = io.WriteString(out, formatJob(time.Now(), line))
	return err
}

// formatJob prints one job whole. The list output cuts the note and folds the
// criterion so a page of jobs stays readable; this is the counterpart that
// never cuts and never folds, because a single job was asked for, its last
// report is the answer, and a multi line criterion is a list of checks that
// reads as such.
func formatJob(now time.Time, job jobLine) string {
	var b strings.Builder
	name := job.Name
	if name == "" {
		name = job.Terminal
	}
	fmt.Fprintf(&b, "Job %s\n", quoted(name))
	fmt.Fprintf(&b, "  terminal  %s\n", job.Terminal)
	if job.OwnerName != "" {
		fmt.Fprintf(&b, "  steered by %s\n", plaintext.Visible(job.OwnerName))
	}
	if job.Coder != "" {
		fmt.Fprintf(&b, "  coder     %s\n", job.Coder)
	}
	if job.Project != "" {
		fmt.Fprintf(&b, "  project   %s\n", job.Project)
	}
	fmt.Fprintf(&b, "  state     %s\n", job.State)
	fmt.Fprintf(&b, "  checks    %d/%d used\n", job.Wakes, job.MaxWakes)
	fmt.Fprintf(&b, "  time      %s\n", jobDeadline(now, job))
	if job.Task != "" {
		fmt.Fprintf(&b, "\ntask: %s\n", strings.TrimSpace(job.Task))
	}
	fmt.Fprintf(&b, "\ndone when: %s\n", strings.TrimSpace(assistant.DoneWhenLine(job.DoneWhen)))
	if job.Note != "" {
		when := ""
		if !job.NoteAt.IsZero() {
			when = " (" + job.NoteAt.Local().Format("2006-01-02 15:04") + ")"
		}
		fmt.Fprintf(&b, "\nlast check%s: %s\n", when, strings.TrimSpace(job.Note))
	}
	return b.String()
}

// maxClosedJobsShown bounds the closed tail, and maxJobNoteRunes both the note
// and the criterion of one job, for the same reason the resumable list is
// bounded: a host collects jobs for weeks, the report a check leaves is a
// paragraph, a criterion may be a whole page, and the assistant reads this
// output inside an answer. What is dropped is printed as a count and every cut
// says how much is missing, never silently.
//
// The criterion is cut here, which the list refused to do for a long time: a
// check that reads half a sentence judges against half a sentence. That is
// still true and it is not about this output. A check gets its criterion from
// the store, in its own prompt, whole or refused at the door, and never from
// what this command prints. What is printed here is read by somebody deciding
// where to look, and for that the first lines carry the job. `--full` prints
// them whole, and `job-show <terminal>` is the uncut single view.
const (
	maxClosedJobsShown = 5
	maxJobNoteRunes    = 240
)

func formatJobs(r jobsReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Steered jobs at %s%s\n", r.Now.Format("2006-01-02 15:04"), filterLine(r))

	var open, closed []jobLine
	for _, job := range r.Jobs {
		if job.Open {
			open = append(open, job)
			continue
		}
		closed = append(closed, job)
	}

	fmt.Fprintf(&b, "\nSteering (%d)\n", len(open))
	if len(open) == 0 {
		b.WriteString("  nothing is being steered\n")
	}
	for _, job := range open {
		writeJobLines(&b, r.Now, job, r.Filter.Full)
	}

	fmt.Fprintf(&b, "\nClosed (%d)\n", len(closed))
	if len(closed) == 0 {
		b.WriteString("  none\n")
	}
	// The counts answer what a hundred closed jobs are without printing one of
	// them: how a job ended is the whole question most of the time, and
	// `--state` turns any of these numbers back into a list.
	if counts := stateCounts(closed); counts != "" {
		fmt.Fprintf(&b, "  %s\n", counts)
	}
	shown := closed
	if !r.Filter.All && len(shown) > maxClosedJobsShown {
		shown = shown[:maxClosedJobsShown]
	}
	for _, job := range shown {
		writeJobLines(&b, r.Now, job, r.Filter.Full)
	}
	if rest := len(closed) - len(shown); rest > 0 {
		fmt.Fprintf(&b, "  and %d older, --contains, --state and --since search past this, --all lists every one\n", rest)
	}

	if r.Owners {
		b.WriteString("\nA steering job means that assistant holds the terminal and may write into it. " +
			"A coder somebody else steers is theirs: steering or releasing it is refused, only the user can take it off them.\n")
	} else {
		b.WriteString("\nA steering job means you hold that terminal and may write into it. " +
			"Every other terminal belongs to the user or to another assistant, `--assistant all` shows theirs.\n")
	}
	return b.String()
}

// filterLine says what was narrowed and how much it left out, so a short list
// is never read as everything that is stored.
func filterLine(r jobsReport) string {
	if !r.Filter.on() {
		return ""
	}
	var parts []string
	if r.Filter.Contains != "" {
		parts = append(parts, fmt.Sprintf("containing %q", r.Filter.Contains))
	}
	if r.Filter.State != "" {
		parts = append(parts, "in state "+r.Filter.State)
	}
	if !r.Filter.Since.IsZero() {
		parts = append(parts, "changed since "+r.Filter.Since.Local().Format("2006-01-02 15:04"))
	}
	return fmt.Sprintf(", %s (%d other jobs are not shown)", strings.Join(parts, ", "), r.Dropped)
}

// stateCounts is how the closed jobs ended, one number per state that occurs.
func stateCounts(closed []jobLine) string {
	if len(closed) == 0 {
		return ""
	}
	seen := map[string]int{}
	for _, job := range closed {
		seen[job.State]++
	}
	var parts []string
	for _, state := range jobStates {
		if n := seen[state]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", state, n))
			delete(seen, state)
		}
	}
	// A state an older build stored still gets counted, under its own name.
	rest := make([]string, 0, len(seen))
	for state := range seen {
		rest = append(rest, state)
	}
	sort.Strings(rest)
	for _, state := range rest {
		parts = append(parts, fmt.Sprintf("%s %d", state, seen[state]))
	}
	return strings.Join(parts, ", ")
}

func writeJobLines(b *strings.Builder, now time.Time, job jobLine, full bool) {
	name := job.Name
	if name == "" {
		name = job.Terminal
	}
	fmt.Fprintf(b, "  %-9s %-16s %-16s checks %d/%d  %s  id %s\n",
		job.State, quoted(name), orDash(job.Project),
		job.Wakes, job.MaxWakes, jobDeadline(now, job), job.Terminal)
	// Only a listing that spans several assistants says whose job this is. In
	// your own list the answer is always you, and a line repeating that on
	// every job is noise paid for in the answer that carries it.
	if job.OwnerName != "" {
		fmt.Fprintf(b, "    steered by: %s\n", plaintext.Visible(job.OwnerName))
	}
	// A closed job says what became of it in its state, and that is everything
	// a list has to say about it. Its criterion and the report of its last
	// check are the two longest lines of this output and they describe work
	// nobody can move any more: `job-show <terminal>` brings both back whole
	// whenever one is wanted, and `--full` prints them here again, so a
	// `--contains` hit that fell in one of them can be read where it was
	// found.
	if !job.Open && !full {
		return
	}
	// A criterion may be stored as several lines, one check per line; the list
	// folds them to one line and `job-show` shows them as they stand. A job without
	// one is judged against the session's own task, and the line says so.
	doneWhen := foldLine(assistant.DoneWhenLine(job.DoneWhen))
	if !full {
		doneWhen = cutRunes(doneWhen, maxJobNoteRunes, "--full shows the criteria whole")
	}
	fmt.Fprintf(b, "    done when: %s\n", doneWhen)
	if job.Note != "" {
		fmt.Fprintf(b, "    last check: %s\n", shorten(job.Note, maxJobNoteRunes))
	}
}

// foldLine folds text onto one line for a list: whitespace and line breaks
// collapse to single spaces, nothing is cut.
func foldLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// shorten cuts a note to what a list can carry, on a rune boundary and visibly,
// so nobody reads a cut line as the whole text. The full wording stands in the
// conversation and in what the terminal itself shows.
func shorten(text string, limit int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes)
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}

// cutRunes is shorten for a text whose rest is worth fetching: it says how much
// is shown and which flag brings the rest, the way a cut message in a
// conversation does. An ellipsis alone tells a reader that something is missing
// and not what to do about it.
func cutRunes(text string, limit int, how string) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes)
	}
	return fmt.Sprintf("%s… [cut: %d of %d runes shown, %s]",
		strings.TrimSpace(string(runes[:limit])), limit, len(runes), how)
}

// jobDeadline is what is left of a job's time, in the form a reader can act on.
// A job that is closed has none left, and its state already says what became
// of it.
func jobDeadline(now time.Time, job jobLine) string {
	if !job.Open {
		return "closed"
	}
	if job.ExpiresAt.IsZero() {
		return "no time limit"
	}
	left := job.ExpiresAt.Sub(now).Round(time.Minute)
	if left <= 0 {
		return "time is up"
	}
	if hours := int(left / time.Hour); hours > 0 {
		return fmt.Sprintf("%dh %02dm left", hours, int(left/time.Minute)%60)
	}
	return fmt.Sprintf("%dm left", int(left/time.Minute))
}
