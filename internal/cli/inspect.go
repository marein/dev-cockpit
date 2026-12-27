package cli

import (
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/clirun"
	"github.com/marein/dev-cockpit/internal/coder"
	coderantigravity "github.com/marein/dev-cockpit/internal/coder/antigravity"
	coderclaude "github.com/marein/dev-cockpit/internal/coder/claude"
	codercodex "github.com/marein/dev-cockpit/internal/coder/codex"
	codercopilot "github.com/marein/dev-cockpit/internal/coder/copilot"
	coderopencode "github.com/marein/dev-cockpit/internal/coder/opencode"
	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/localapi"
	"github.com/marein/dev-cockpit/internal/notify"
	"github.com/marein/dev-cockpit/internal/ollama"
	"github.com/marein/dev-cockpit/internal/plaintext"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/recent"
	"github.com/marein/dev-cockpit/internal/shell"
	"github.com/marein/dev-cockpit/internal/terminalstate"
	"github.com/marein/dev-cockpit/internal/tmux"
	"github.com/spf13/cobra"
)

// The inspection commands are the cockpit's read only view of itself, meant to
// be run by the assistant while it answers. They never write: the state
// belongs to the serve process, and a second writer would bypass its caches
// and its event stream. They read the same files and the same tmux the server
// reads, so a fresh process always sees the current picture.

// inspectOptions is which cockpit a command talks to and who is calling. One
// instance is shared by the whole assistant command group, filled from its
// persistent flags.
type inspectOptions struct {
	stateDir    string
	projectsDir string
	// assistantID is the assistant running the command, from --as. Empty for
	// a person at a shell, who is nobody in particular.
	assistantID string
}

func newStatusCommand(opts *inspectOptions) *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show the version, coders, shells and projects of a running cockpit",
		Long: "Show the cockpit's version and what it holds right now: running coders and shells, " +
			"conversations that can be resumed, which of them have unread news, and the projects. " +
			"The inactive coders are capped at the recent ones; `--all` lists every one. " +
			"Reads only, changes nothing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			limit := maxInactiveShown
			if all {
				limit = 0
			}
			return runStatus(cmd.OutOrStdout(), *opts, limit)
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "list every inactive coder instead of the recent ones")
	return cmd
}

// newActivityCommand reads through the running server, unlike the other
// inspection commands: which coder owns a session and how its record is read
// live there, and a second reader would have to repeat both. It still only
// reads, the route changes nothing.
func newActivityCommand(opts *inspectOptions) *cobra.Command {
	entries := 0
	full := false
	cmd := &cobra.Command{
		Use:   "coder-activity <terminal>",
		Short: "Show what a session last did, from its own record",
		Long: "Ask the coder what one of its sessions last did and whether its turn is over, " +
			"read from the session's own record instead of the screen. The screen carries the " +
			"coder's input line with the coder's own draft in it; the record does not, and it " +
			"is still there after the terminal stopped. The reading is capped by default, and " +
			"a cut entry says how much of the message is shown; `--full` lifts the cap and " +
			"composes with `--entries`: `--entries 1 --full` is the whole last message. " +
			"Reads only, changes nothing.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runActivity(cmd.OutOrStdout(), *opts, args[0], entries, full)
		},
	}
	cmd.Flags().IntVar(&entries, "entries", 0, "how many recorded messages to show (default the coder's own cap)")
	cmd.Flags().BoolVar(&full, "full", false, "show the messages whole, without the cap on the reading")
	return cmd
}

func runActivity(out io.Writer, opts inspectOptions, target string, entries int, full bool) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	path := "/coders/" + strings.TrimSpace(target) + "/activity"
	query := ""
	if entries > 0 {
		query = "entries=" + strconv.Itoa(entries)
	}
	if full {
		if query != "" {
			query += "&"
		}
		query += "full=1"
	}
	if query != "" {
		path += "?" + query
	}
	answer, err := client.GetJSON(path, activityTimeout)
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, formatActivity(strings.TrimSpace(target), answer))
	return err
}

// activityTimeout is generous because the screen fallback reads a terminal
// three times with a settle gap between the reads.
const activityTimeout = 30 * time.Second

// formatActivity renders the answer of the activity route. A reading that came
// from the screen says so before the text: it carries the coder's input line,
// and whoever reads it has to know that the draft there is nobody's message. A
// record that holds no message yet says that instead of judging a turn: the
// coder booted and no prompt has reached it, so neither running nor over would
// be true, see coder.Activity.Empty.
func formatActivity(target string, answer map[string]any) string {
	text, _ := answer["text"].(string)
	finished, _ := answer["finished"].(bool)
	screen, _ := answer["screen"].(bool)
	empty, _ := answer["empty"].(bool)

	var b strings.Builder
	switch {
	case screen:
		state := "the picture was still changing while it was read"
		if finished {
			state = "the picture stood still while it was read"
		}
		fmt.Fprintf(&b, "Session %s keeps no record of its own, so this is its screen; %s.\n", target, state)
		b.WriteString("The line at the bottom is the coder's input box, and whatever stands in it is the coder's own draft, not a message.\n\n")
	case empty:
		fmt.Fprintf(&b, "Session %s has not recorded a message yet: no prompt has reached it since it started, so nothing says whether a turn is running.\n", target)
		return b.String()
	default:
		state := "its turn is still running"
		if finished {
			state = "its turn is over"
		}
		fmt.Fprintf(&b, "What session %s last recorded, newest last; %s.\n\n", target, state)
	}
	if strings.TrimSpace(text) == "" {
		b.WriteString("This session has not recorded anything yet.\n")
		return b.String()
	}
	b.WriteString(strings.TrimSpace(text))
	b.WriteString("\n")
	return b.String()
}

// The conversation commands read through the running server, like coder-activity:
// which conversations exist and what stands in them lives in the assistant
// service, and a second reader would have to repeat its rules. They still only
// read, the routes change nothing.

// assistantReadTimeout bounds the two assistant reads. Generous, because a
// contains search reads every transcript once.
const assistantReadTimeout = 30 * time.Second

// maxAssistantsShown bounds the assistant list the same way the status list
// bounds the inactive coders: the recent ones carry the information, the tail
// is only cost, and what is dropped is printed as a count, never silently.
const maxAssistantsShown = maxInactiveShown

func newAssistantsCommand(opts *inspectOptions) *cobra.Command {
	contains := ""
	cmd := &cobra.Command{
		Use:   "assistant-list",
		Short: "Show every assistant that lives right now",
		Long: "Show the assistants in the order the list is sorted into: the id, the name, " +
			"the coder, when the last message was, and a preview. Yours is marked. Every one " +
			"of them is live and takes messages, so this is also how you see who else is " +
			"working and what they hold. The list is capped at the first ones of that order " +
			"and says how many it dropped. `--contains` keeps only the assistants where a word " +
			"appears in the name or in a message, compared case insensitively, and the cap " +
			"applies after that. Reads only, changes nothing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAssistants(cmd.OutOrStdout(), *opts, contains)
		},
	}
	cmd.Flags().StringVar(&contains, "contains", "", "list only assistants carrying this word in the name or a message")
	return cmd
}

func runAssistants(out io.Writer, opts inspectOptions, contains string) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	path := assistantsPath
	contains = strings.TrimSpace(contains)
	if contains != "" {
		path += "?contains=" + url.QueryEscape(contains)
	}
	answer, err := client.GetJSON(path, assistantReadTimeout)
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, formatAssistants(contains, opts.assistantID, answer))
	return err
}

// formatAssistants renders the assistant list, at most maxAssistantsShown
// entries, the dropped tail counted. The cap sits here and not in the route,
// like the status cap: the route reports what there is, the command decides
// what a page of it may cost. own marks the caller's own row, so a turn reading
// this list knows which line is itself without comparing ids by eye.
func formatAssistants(contains, own string, answer map[string]any) string {
	raw, _ := answer["assistants"].([]any)
	var b strings.Builder
	if contains != "" {
		fmt.Fprintf(&b, "Assistants containing %q (%d)\n", contains, len(raw))
	} else {
		fmt.Fprintf(&b, "Assistants (%d)\n", len(raw))
	}
	if len(raw) == 0 {
		b.WriteString("  none\n")
		return b.String()
	}
	shown := raw
	if len(shown) > maxAssistantsShown {
		shown = shown[:maxAssistantsShown]
	}
	for _, entry := range shown {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		title, _ := m["title"].(string)
		coder, _ := m["coderId"].(string)
		id, _ := m["id"].(string)
		mark := " "
		if own != "" && id == own {
			mark = "*"
		}
		fmt.Fprintf(&b, " %s%-9s %s", mark, orDash(coder), quoted(plaintext.Visible(title)))
		if jobs := jsonCount(m["openJobs"]); jobs > 0 {
			fmt.Fprintf(&b, "  steering %d", jobs)
		}
		if when := jsonTime(m["lastMessageAt"]); when != "" {
			fmt.Fprintf(&b, "  last message %s", when)
		}
		fmt.Fprintf(&b, "  id %s\n", id)
		if preview, _ := m["preview"].(string); strings.TrimSpace(preview) != "" {
			fmt.Fprintf(&b, "    %s\n", preview)
		}
	}
	if rest := len(raw) - len(shown); rest > 0 {
		fmt.Fprintf(&b, "  and %d older, narrow the list with --contains\n", rest)
	}
	isOwn := func(entry any) bool {
		m, _ := entry.(map[string]any)
		id, _ := m["id"].(string)
		return own != "" && id == own
	}
	if slices.ContainsFunc(raw, isOwn) {
		b.WriteString("  * is you. You read the others, you write only your own.\n")
	}
	return b.String()
}

func newAssistantCommandShow(opts *inspectOptions) *cobra.Command {
	entries := 0
	full := false
	contains := ""
	cmd := &cobra.Command{
		Use:   "assistant-show <id>",
		Short: "Show the messages of one assistant",
		Long: "Show what was said in one assistant's thread, newest last, each message with " +
			"its role. The id is from `assistant-list`, and it may be your own or another " +
			"assistant's: reading across is allowed, writing is not. The reading is capped " +
			"by default, and a cut message says how much of it is shown; `--full` lifts the cap " +
			"and composes with `--entries`: `--entries 1 --full` is the whole last message. " +
			"`--contains` keeps only the messages carrying a word, in the text or in the " +
			"headline a note of the cockpit and an answer a trigger pushed stand under, " +
			"compared case insensitively the way `assistant-list --contains` compares. It " +
			"narrows before the cap, so it reaches messages the capped reading never shows, " +
			"and it composes with `--entries` and `--full`. The first line then says how many " +
			"messages carry the word and how many the thread holds, so a short list is never " +
			"read as the whole thread. Reads only, changes nothing.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAssistantShow(cmd.OutOrStdout(), *opts, args[0], contains, entries, full)
		},
	}
	cmd.Flags().IntVar(&entries, "entries", 0, "how many messages to show (default the recent ones)")
	cmd.Flags().BoolVar(&full, "full", false, "show the messages whole, without the cap on each one")
	cmd.Flags().StringVar(&contains, "contains", "", "show only the messages carrying this word in the text or in a headline")
	return cmd
}

func runAssistantShow(out io.Writer, opts inspectOptions, id, contains string, entries int, full bool) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	contains = strings.TrimSpace(contains)
	answer, err := client.GetJSON(transcriptPath(assistantsPath, id, contains, entries, full), assistantReadTimeout)
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, formatAssistantThread(contains, answer))
	return err
}

// transcriptPath is the address of one reading of messages: the ones of id
// under base, with what the three flags ask for.
func transcriptPath(base, id, contains string, entries int, full bool) string {
	path := base + "/" + url.PathEscape(strings.TrimSpace(id))
	var query []string
	if entries > 0 {
		query = append(query, "entries="+strconv.Itoa(entries))
	}
	if full {
		query = append(query, "full=1")
	}
	if contains != "" {
		query = append(query, "contains="+url.QueryEscape(contains))
	}
	if len(query) > 0 {
		path += "?" + strings.Join(query, "&")
	}
	return path
}

// assistantsPath is where the assistants are read, the same path the page's
// own list is built from.
const assistantsPath = "/assistants/instances"

// formatAssistantThread renders one transcript: a line saying what is shown,
// then the messages, newest last, each under a line naming who said it and
// when. A headline stands on that line where the message has one, a note of
// the cockpit and an answer a trigger pushed, because it is part of what
// `--contains` searches and a hit has to be readable in what is printed.
//
// Under a filter the first line names the matches and the whole thread, so
// three hits are never read as three messages: the matches are what was shown
// plus what the window dropped, which is the same sum that makes the total
// without one.
func formatAssistantThread(contains string, answer map[string]any) string {
	title, _ := answer["title"].(string)
	coder, _ := answer["coderId"].(string)
	raw, _ := answer["messages"].([]any)
	dropped := jsonCount(answer["dropped"])
	total := jsonCount(answer["messageCount"])

	var b strings.Builder
	fmt.Fprintf(&b, "Assistant %s", quoted(plaintext.Visible(title)))
	if coder != "" {
		fmt.Fprintf(&b, " on coder %s", coder)
	}
	// The three models and their efforts stand in the header where they are
	// set; an assistant on the coder's default says nothing about it, which is
	// the rule.
	for _, pick := range []struct{ key, label string }{
		{"model", "chat model"}, {"effort", "chat effort"},
		{"checkModel", "check model"}, {"checkEffort", "check effort"},
		{"triggerModel", "trigger model"}, {"triggerEffort", "trigger effort"},
	} {
		if value, _ := answer[pick.key].(string); value != "" {
			fmt.Fprintf(&b, ", %s %s", pick.label, value)
		}
	}
	if contains != "" {
		fmt.Fprintf(&b, ", %d of %d messages contain %s.\n", len(raw)+dropped, total, quoted(contains))
	} else {
		fmt.Fprintf(&b, ", %d messages.\n", total)
	}
	writeDropped(&b, contains, len(raw), dropped)
	if len(raw) == 0 {
		if contains != "" {
			b.WriteString("No message carries that word.\n")
			return b.String()
		}
		b.WriteString("This assistant has no messages yet.\n")
		return b.String()
	}
	for _, entry := range raw {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		role, _ := m["role"].(string)
		header := role
		if when := jsonTime(m["createdAt"]); when != "" {
			header += " " + when
		}
		writeMessage(&b, header, word(m["headline"]), word(m["content"]))
	}
	return b.String()
}

// writeDropped says how many older messages the window left out.
func writeDropped(b *strings.Builder, contains string, shown, dropped int) {
	if dropped > 0 {
		fmt.Fprintf(b, "Showing the last %d; %d older %s not shown, --entries brings them back.\n",
			shown, dropped, matchWord(contains, dropped))
	}
}

// writeMessage prints one message of a transcript under its header.
func writeMessage(b *strings.Builder, header, headline, text string) {
	fmt.Fprintf(b, "\n[%s]", header)
	if headline != "" {
		b.WriteString(" " + headline)
	}
	if text == "" {
		text = "(no text)"
	}
	b.WriteString("\n" + text + "\n")
}

// matchWord is what the dropped tail is called: messages without a filter,
// matches under one, so the line says what the window left out and not what
// the thread holds.
func matchWord(contains string, dropped int) string {
	switch {
	case contains == "" && dropped == 1:
		return "is"
	case contains == "":
		return "are"
	case dropped == 1:
		return "match is"
	}
	return "matches are"
}

// jsonTime renders a timestamp the way the other lists do. The JSON answer
// carries RFC 3339; anything else prints as nothing rather than as a guess.
func jsonTime(v any) string {
	s, _ := v.(string)
	t, err := time.Parse(time.RFC3339, s)
	if err != nil || t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04")
}

// jsonCount reads a number out of a JSON answer, where every number decodes as
// a float64.
func jsonCount(v any) int {
	f, _ := v.(float64)
	return int(f)
}

func newNotificationsCommand(opts *inspectOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "notification-list",
		Short: "Show the unread notifications of a running cockpit",
		Long: "Show what asked for attention while nobody was looking: the unread notifications, " +
			"newest first. Reads only, and it does not mark anything read.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNotifications(cmd.OutOrStdout(), *opts)
		},
	}
}

// terminalLine is one coder or shell in the status output.
type terminalLine struct {
	Kind    string // coder or shell
	Coder   string
	ID      string
	Name    string
	Project string
	News    bool
	// Steered says an open job hangs on this terminal, so the assistant holds
	// it and may write into it.
	Steered bool
	When    time.Time
}

// statusReport is everything the status command prints, kept as data so the
// formatting stays testable without a host, a tmux or a state directory.
type statusReport struct {
	Now      time.Time
	Version  string
	Running  []terminalLine
	Inactive []terminalLine
	Projects []projectLine
	Unread   int
}

type projectLine struct {
	Name   string
	Branch string
	// WorktreeOf names the main repository of a linked worktree, its project
	// name or else its directory, empty for every other project.
	WorktreeOf string
}

// maxInactiveShown bounds the resumable list by default. A host collects
// conversations for months, and the assistant reads this output inside an
// answer: the recent ones carry the information, the tail is only cost. The
// full count is still printed, so nothing is hidden silently, and `--all`
// lifts the cap for the one answer that needs the tail.
const maxInactiveShown = 10

// terminals is the cockpit of one state directory as a fresh process can build
// it for itself: the same coder managers and the same shells the serve process
// holds, reading the same tmux and the same state files. `status` lists from it
// and `terminal-screen` classifies an id against it, so neither needs a running
// cockpit to answer, and the two can never come to different conclusions about
// what a session is.
type terminals struct {
	cfg      config.Config
	projects *project.Repository
	coders   []*coder.Manager
	shells   *shell.Shells
}

func openTerminals(opts inspectOptions) (terminals, error) {
	options := defaultOptions()
	options.StateDir = opts.stateDir
	options.ProjectsDir = opts.projectsDir
	cfg, err := config.Load(options)
	if err != nil {
		return terminals{}, fmt.Errorf("failed to read the cockpit configuration: %w", err)
	}
	projectRepo := project.NewRepository(cfg.ProjectsRoot, recent.New(filepath.Join(cfg.StateDir, "recent-projects.json")))
	tmuxClient := tmux.New()
	hidden := reservedSessions(cfg.StateDir)

	out := terminals{cfg: cfg, projects: projectRepo}
	registry := coder.NewRegistry(codercopilot.New(nil), coderclaude.New(cfg.StateDir, notify.InboxDir(cfg.StateDir, "claude"), nil, ollama.New(nil, ollamaCatalogURL, "")), coderopencode.New(notify.InboxDir(cfg.StateDir, "opencode"), nil), codercodex.New(nil), coderantigravity.New(cfg.StateDir, nil))
	for _, c := range registry.All() {
		if len(clirun.MissingTools(c.RequiredTools())) > 0 {
			continue
		}
		manager := coder.NewManager(cfg, tmuxClient, c, projectRepo)
		manager.SetHidden(func(sessionID string) bool { return hidden[sessionID] })
		out.coders = append(out.coders, manager)
	}
	out.shells = shell.NewShells(cfg, tmuxClient, projectRepo, func() bool { return false })
	return out, nil
}

// available reports whether this host has tmux at all. Without it nothing can be
// running, so there is nothing to list and nothing to look up.
func (t terminals) available() bool {
	return len(clirun.MissingTools(tmux.RequiredTools)) == 0
}

// coderLookups hands the managers to the classifier, which reads two of their
// methods and nothing else.
func (t terminals) coderLookups() []terminalstate.CoderLookup {
	out := make([]terminalstate.CoderLookup, 0, len(t.coders))
	for _, manager := range t.coders {
		out = append(out, manager)
	}
	return out
}

func runStatus(out io.Writer, opts inspectOptions, inactiveLimit int) error {
	picture, err := openTerminals(opts)
	if err != nil {
		return err
	}
	cfg, projectRepo := picture.cfg, picture.projects
	news := notify.NewService(notify.StorePath(cfg.StateDir), nil)
	unread := news.UnreadTargets()
	steered := steeredTerminals(cfg.StateDir)

	report := statusReport{Now: time.Now(), Version: resolveVersion(), Unread: news.UnreadCount()}
	for _, p := range projectRepo.List() {
		branch := p.GitBranch
		if !p.GitRepo {
			branch = ""
		}
		line := projectLine{Name: p.Name, Branch: branch}
		if p.GitWorktree {
			line.WorktreeOf = p.GitWorktreeOf
			if line.WorktreeOf == "" {
				line.WorktreeOf = p.GitWorktreeMain
			}
		}
		report.Projects = append(report.Projects, line)
	}

	if picture.available() {
		for _, manager := range picture.coders {
			snap := manager.Snapshot()
			for _, r := range snap.Running {
				report.Running = append(report.Running, terminalLine{
					Kind: "coder", Coder: manager.ID(), ID: r.Identifier, Name: r.Name,
					Project: projectRepo.ProjectNameFor(r.CWD), News: unread[r.Identifier],
					Steered: steered[r.Identifier], When: r.StartedAt,
				})
			}
			for _, r := range snap.Inactive {
				report.Inactive = append(report.Inactive, terminalLine{
					Kind: "coder", Coder: manager.ID(), ID: r.SessionID, Name: r.Name,
					Project: projectRepo.ProjectNameFor(r.CWD), News: unread[r.SessionID],
					Steered: steered[r.SessionID], When: r.UpdatedAt,
				})
			}
		}
		for _, sh := range picture.shells.List() {
			report.Running = append(report.Running, terminalLine{
				Kind: "shell", ID: sh.Identifier, Name: sh.Name,
				Project: projectRepo.ProjectNameFor(sh.CWD), News: unread[sh.Identifier],
				Steered: steered[sh.Identifier], When: sh.StartedAt,
			})
		}
	}

	sortTerminals(report.Running)
	// Newest first, because only the head of this list is printed.
	sort.SliceStable(report.Inactive, func(i, j int) bool {
		return report.Inactive[i].When.After(report.Inactive[j].When)
	})
	_, err = io.WriteString(out, formatStatus(report, inactiveLimit))
	return err
}

// steeredTerminals reports which terminals an open job steers, read from
// the file the server writes, so the status output and the job-list command can
// never come to different conclusions about what is steered.
func steeredTerminals(stateDir string) map[string]bool {
	out := map[string]bool{}
	for _, job := range assistant.NewJobs(assistant.NewStore(stateDir)).All() {
		if job.State.Open() {
			out[job.Terminal] = true
		}
	}
	return out
}

func sortTerminals(lines []terminalLine) {
	sort.SliceStable(lines, func(i, j int) bool {
		if lines[i].Project != lines[j].Project {
			return lines[i].Project < lines[j].Project
		}
		return lines[i].When.After(lines[j].When)
	})
}

// formatStatus renders the report, printing at most inactiveLimit inactive
// coders; zero or less prints them all.
func formatStatus(r statusReport, inactiveLimit int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Cockpit status at %s\n", r.Now.Format("2006-01-02 15:04"))
	if version := strings.TrimSpace(r.Version); version != "" {
		fmt.Fprintf(&b, "Version: %s\n", version)
	}

	fmt.Fprintf(&b, "\nRunning (%d)\n", len(r.Running))
	if len(r.Running) == 0 {
		b.WriteString("  nothing is running\n")
	}
	for _, line := range r.Running {
		writeTerminalLine(&b, line, "")
	}

	fmt.Fprintf(&b, "\nInactive coders (%d)\n", len(r.Inactive))
	if len(r.Inactive) == 0 {
		b.WriteString("  none\n")
	}
	shown := r.Inactive
	if inactiveLimit > 0 && len(shown) > inactiveLimit {
		shown = shown[:inactiveLimit]
	}
	for _, line := range shown {
		writeTerminalLine(&b, line, "last used")
	}
	if rest := len(r.Inactive) - len(shown); rest > 0 {
		fmt.Fprintf(&b, "  and %d older, ask the user before digging them out\n", rest)
	}

	fmt.Fprintf(&b, "\nProjects (%d)\n", len(r.Projects))
	if len(r.Projects) == 0 {
		b.WriteString("  none\n")
	}
	for _, p := range r.Projects {
		fmt.Fprintf(&b, "  %s", p.Name)
		if p.Branch != "" {
			fmt.Fprintf(&b, " (%s)", p.Branch)
		}
		if p.WorktreeOf != "" {
			fmt.Fprintf(&b, " worktree of %s", p.WorktreeOf)
		}
		b.WriteString("\n")
	}

	fmt.Fprintf(&b, "\nUnread notifications: %d\n", r.Unread)
	return b.String()
}

func writeTerminalLine(b *strings.Builder, line terminalLine, whenLabel string) {
	kind := line.Kind
	if line.Coder != "" {
		kind = line.Kind + " " + line.Coder
	}
	fmt.Fprintf(b, "  %-14s %-16s %s", kind, orDash(line.Project), quoted(line.Name))
	if line.News {
		b.WriteString("  [news]")
	}
	if line.Steered {
		// A job hangs on this terminal, so the assistant holds it. The full
		// picture is one command away, see `dev-cockpit assistant job-list`.
		b.WriteString("  [steered]")
	}
	if whenLabel != "" && !line.When.IsZero() {
		fmt.Fprintf(b, "  %s %s", whenLabel, line.When.Local().Format("2006-01-02 15:04"))
	}
	fmt.Fprintf(b, "  id %s\n", line.ID)
}

func runNotifications(out io.Writer, opts inspectOptions) error {
	stateDir, err := filesystem.ExpandHome(opts.stateDir)
	if err != nil {
		return fmt.Errorf("failed to read the cockpit configuration: %w", err)
	}
	service := notify.NewService(notify.StorePath(stateDir), nil)
	var unread []notify.Notification
	for _, n := range service.List(0) {
		if !n.Read {
			unread = append(unread, n)
		}
	}
	_, err = io.WriteString(out, formatNotifications(unread))
	return err
}

func formatNotifications(unread []notify.Notification) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Unread notifications (%d)\n", len(unread))
	if len(unread) == 0 {
		b.WriteString("  nothing new\n")
		return b.String()
	}
	for _, n := range unread {
		title := n.Title
		if title == "" {
			title = fmt.Sprintf("Something new in %s", quoted(n.TargetName))
		}
		// The title says what happened and nothing else, the name of the coder,
		// shell, job or backup stands in the entry's second line, so a line
		// without it would name nothing at all.
		if n.Detail != "" {
			title += "  " + n.Detail
		}
		fmt.Fprintf(&b, "  %s  %-16s %s  %s\n",
			n.CreatedAt.Local().Format("2006-01-02 15:04"), orDash(n.Project), plaintext.Visible(title), n.URL)
	}
	return b.String()
}

// firstLine keeps a tmux error to the sentence a reader needs, the rest is the
// command line that produced it.
func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func quoted(s string) string {
	if strings.TrimSpace(s) == "" {
		return `""`
	}
	return `"` + s + `"`
}
