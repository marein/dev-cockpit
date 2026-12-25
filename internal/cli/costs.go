package cli

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/cost"
	costclaude "github.com/marein/dev-cockpit/internal/cost/claude"
	"github.com/marein/dev-cockpit/internal/cost/price"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/localapi"
	"github.com/marein/dev-cockpit/internal/plaintext"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/web/render"
	"github.com/spf13/cobra"
)

// costPollInterval is how often the cost books read what the CLIs appended,
// short enough that a new call shows within seconds, long enough to cost
// nothing.
const costPollInterval = 10 * time.Second

// costSources are the coder CLIs whose spend is read. Every source reads its
// CLI's own records under the home directory, whether or not the CLI is
// installed right now: a record left behind was still spent.
func costSources(prices *price.Book, places func() []string, keepMonths func() int) []cost.Source {
	home, err := filesystem.HomeDir()
	if err != nil {
		return nil
	}
	return []cost.Source{costclaude.NewSource(filepath.Join(home, ".claude", "projects"), prices.Table, places, keepMonths)}
}

// costPlaces are the directories a session may have run in: every project,
// every assistant's and every global trigger's workspace, and the same with a
// wildcard for the ones that are gone, so a record without a directory of its
// own still finds the project it was spent on.
func costPlaces(conversations *assistant.Service, workspace *assistant.Workspace, projects *project.Repository) func() []string {
	return func() []string {
		places := projects.SelectablePaths()
		for _, a := range conversations.List() {
			places = append(places, workspace.Dir(a.ID))
		}
		for _, trigger := range conversations.Events().ListGlobal() {
			places = append(places, workspace.TriggerDir(trigger.ID))
		}
		if root, err := projects.EnsureRoot(); err == nil {
			places = append(places, filepath.Join(root, "*"))
		}
		return append(places, workspace.Dir("*"), workspace.TriggerDir("*"))
	}
}

// watchSessionDeletes books what a session spent last right before its
// records go, on every coder that announces a delete.
func watchSessionDeletes(coders []coder.Coder, costs *cost.Service) {
	for _, c := range coders {
		watcher, ok := c.(coder.SessionDeleteWatcher)
		if !ok {
			continue
		}
		coderID := c.ID()
		watcher.BeforeSessionDelete(func(sessionID string) {
			if err := costs.BookSession(coderID, sessionID); err != nil {
				log.Printf("cost: %v", err)
			}
		})
	}
}

// costPlacer reads a session's directory for the cost books: an assistant's or
// a global trigger's workspace, gone or not, else the project it lies in. Every
// answer reads the path alone.
func costPlacer(workspace *assistant.Workspace, projects *project.Repository) cost.Placer {
	return func(cwd string) cost.Place {
		assistantID, triggerID := workspace.WorkdirOwner(cwd)
		if assistantID != "" || triggerID != "" {
			return cost.Place{Assistant: assistantID, Trigger: triggerID}
		}
		return cost.Place{Project: projects.ProjectNameFor(cwd)}
	}
}

// costOwners lists for the cost books what the cockpit runs right now:
// every coder session, running or stored, and the name of every assistant and
// every global trigger.
func costOwners(coders []*coder.Manager, conversations *assistant.Service) func() cost.Owners {
	return func() cost.Owners {
		owners := cost.Owners{Assistants: map[string]string{}, Triggers: map[string]string{}}
		for _, m := range coders {
			snap := m.Snapshot()
			for _, r := range snap.Running {
				owners.Coders = append(owners.Coders, cost.CoderSession{Coder: m.ID(), Session: r.Identifier, Name: r.Name, CWD: r.CWD})
			}
			for _, st := range snap.Resumable {
				owners.Coders = append(owners.Coders, cost.CoderSession{Coder: m.ID(), Session: st.SessionID, Name: st.Name, CWD: st.CWD})
			}
		}
		for _, a := range conversations.List() {
			owners.Assistants[a.ID] = a.Title
		}
		for _, trigger := range conversations.Events().ListGlobal() {
			owners.Triggers[trigger.ID] = trigger.Label()
		}
		return owners
	}
}

// costsPath answers the cost summary to a local caller as JSON.
const costsPath = "/costs"

const maxCostEntries = 5

type costFilter struct {
	contains string
	all      bool
}

func newCostShowCommand(opts *inspectOptions) *cobra.Command {
	var period, from, to string
	var filter costFilter
	cmd := &cobra.Command{
		Use:   "cost-show",
		Short: "Show what the coders spent today, this week and this month",
		Long: "Show the coders' spend at API list price, as their CLIs report it: today, " +
			"this week and this month, then one period with its total and what projects, assistants and " +
			"global triggers spent of it. That is this month, or what " +
			"`--range` or `--from` and `--to` name, in days of the assistant time zone. " +
			"Spend without a project counts with the projects, " +
			"an assistant's checks and triggers count with the assistant. " +
			"An assistant or a coder a global trigger starts counts on its own, not with the trigger. " +
			"Then come lists by project, by assistant, by global trigger and by model, " +
			"each names the five that spent most, `--all` lists every one. A list without spend is left out. " +
			"`--contains` compares case insensitively, narrows the four lists before that cap and changes no amount. " +
			"Only claude reports spend so far. " +
			"Reads only, changes nothing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			named := cmd.Flags().Changed
			query := url.Values{}
			switch {
			case named("range") && (named("from") || named("to")):
				return errors.New("Give --range, or --from and --to, not both.")
			case named("to") && !named("from"):
				return errors.New("--to needs --from.")
			case named("from"):
				query.Set("from", from)
				if named("to") {
					query.Set("to", to)
				}
			default:
				query.Set("range", period)
			}
			return runCostShow(cmd.OutOrStdout(), *opts, query, filter)
		},
	}
	cmd.Flags().StringVar(&period, "range", cost.RangeMonth, "the period: "+strings.Join(render.CostRanges(), ", "))
	cmd.Flags().StringVar(&from, "from", "", "first day of a span, YYYY-MM-DD, it runs until today without --to")
	cmd.Flags().StringVar(&to, "to", "", "last day of the span, YYYY-MM-DD, included")
	cmd.Flags().StringVar(&filter.contains, "contains", "", "list only projects, assistants, global triggers and models carrying this word in the name")
	cmd.Flags().BoolVar(&filter.all, "all", false, "list every project, assistant, global trigger and model instead of the first five")
	return cmd
}

func runCostShow(out io.Writer, opts inspectOptions, query url.Values, filter costFilter) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	answer, err := client.GetJSON(costsPath+"?"+query.Encode(), inputTimeout)
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, costLines(answer, filter))
	return err
}

func costLines(answer map[string]any, filter costFilter) string {
	var b strings.Builder
	b.WriteString("Spend at API list price.\n")
	fmt.Fprintf(&b, "Today %s, this week %s, this month %s.\n",
		usd(answer["today"]), usd(answer["week"]), usd(answer["month"]))
	if models, _ := answer["models"].([]any); len(models) == 0 {
		fmt.Fprintf(&b, "%s: nothing booked.\n", costPeriod(answer))
		return b.String()
	}
	areas, _ := answer["areas"].(map[string]any)
	fmt.Fprintf(&b, "%s: %s in total, projects %s, assistants %s, global triggers %s.\n", costPeriod(answer), usd(answer["total"]),
		usd(areas[string(cost.AreaProjects)]), usd(areas[string(cost.AreaAssistants)]), usd(areas[string(cost.AreaTriggers)]))

	filter.contains = strings.TrimSpace(filter.contains)
	projects := newCostList(answer["projects"], "project", "(no project)", filter)
	assistants := newCostList(answer["assistants"], "assistant", "(unnamed)", filter)
	triggers := newCostList(answer["triggers"], "global trigger", "(unnamed)", filter)
	models := newCostList(answer["models"], "model", "(unnamed)", filter)
	if filter.contains != "" {
		sought := quoted(plaintext.Visible(filter.contains))
		if projects.found+assistants.found+triggers.found+models.found == 0 {
			fmt.Fprintf(&b, "No project, assistant, global trigger or model that spent in this period has %s in its name.\n", sought)
			return b.String()
		}
		fmt.Fprintf(&b, "%s, %s, %s and %s with %s in the name:\n",
			projects.count(), assistants.count(), triggers.count(), models.count(), sought)
	}
	for _, list := range []costList{projects, assistants, triggers, models} {
		b.WriteString(list.text())
	}
	if n := count(answer["unpriced"]); n > 0 {
		fmt.Fprintf(&b, "%d sessions ran a model without a list price, their tokens are counted, no spend.\n", n)
	}
	return b.String()
}

type costList struct {
	noun  string
	found int
	lines []string
}

// newCostList lists the shares whose name carries the word, none where all of
// them together spent nothing.
func newCostList(shares any, noun, unnamed string, filter costFilter) costList {
	list := costList{noun: noun}
	entries, _ := shares.([]any)
	spent := false
	for _, e := range entries {
		share, _ := e.(map[string]any)
		if n, _ := share["usd"].(float64); n > 0 {
			spent = true
		}
		name := word(share["name"])
		if !strings.Contains(strings.ToLower(name), strings.ToLower(filter.contains)) {
			continue
		}
		list.found++
		if name == "" {
			name = unnamed
		}
		if filter.all || list.found <= maxCostEntries {
			list.lines = append(list.lines, fmt.Sprintf("  %s %s\n", plaintext.Visible(name), usd(share["usd"])))
		}
	}
	if !spent {
		return costList{noun: noun}
	}
	return list
}

func (l costList) count() string {
	return fmt.Sprintf("%d %s%s", l.found, l.noun, plural(l.found))
}

func (l costList) text() string {
	if l.found == 0 {
		return ""
	}
	text := "By " + l.noun + ":\n" + strings.Join(l.lines, "")
	if rest := l.found - len(l.lines); rest > 0 {
		text += fmt.Sprintf("  and %d more, --all lists every one\n", rest)
	}
	return text
}

func costPeriod(answer map[string]any) string {
	days := word(answer["from"])
	if to := word(answer["to"]); to != days {
		days += " to " + to
	}
	if label := word(answer["period"]); label != "" {
		return label + ", " + days
	}
	return days
}

func usd(value any) string {
	n, _ := value.(float64)
	return fmt.Sprintf("$%.2f", n)
}
