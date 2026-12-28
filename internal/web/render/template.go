// Package render contains HTML template models and parsing.
package render

import (
	"embed"
	"html/template"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/clirun"
	"github.com/marein/dev-cockpit/internal/hostinfo"
	"github.com/marein/dev-cockpit/internal/markdown"
	"github.com/marein/dev-cockpit/internal/pluginhost"
)

//go:embed templates/*.gohtml
var templatesFS embed.FS

// HTMLTemplate returns the parsed template set used by Gin's HTML renderer.
// The plugin funcs read plugins at every render, since live plugins come and
// go. pluginElements binds the elements of the compiled plugins always on to
// their starter in the import map, which is how the lazy element loader
// finds them. pluginSlot is their slot markup, pluginMounts and
// pluginPageMount the markup of the live ones, pluginVersion what the live
// regions compare. rename answers how a coder's sessions are renamed
// (coder.RenameMode), nil for no way at all.
func HTMLTemplate(assetPath func(string) string, version, assetBuild string, plugins *pluginhost.Set, rename func(coder string) string) *template.Template {
	funcMap := template.FuncMap{
		"asset":          assetPath,
		"assetBuild":     func() string { return assetBuild },
		"appVersion":     func() string { return version },
		"pluginElements": func() []pluginhost.Element { return pluginhost.Elements(plugins.Serves(), assetPath) },
		"pluginSlot":     func(slot string) template.HTML { return pluginhost.SlotHTML(plugins.Serves(), slot) },
		"pluginMounts": func(slot string) []pluginhost.MountView {
			return pluginhost.SlotMounts(plugins.Serves(), slot, assetPath)
		},
		"pluginPageMount": func(id string) *pluginhost.MountView {
			if p := plugins.Lookup(id); p != nil {
				if view, ok := pluginhost.PageMountView(p, assetPath); ok {
					return &view
				}
			}
			return nil
		},
		"pluginVersion": plugins.Version,
		"pluginPages":   func() []pluginhost.PageLink { return pluginhost.Pages(plugins.Serves()) },
		"pluginPageTab": func(tab string) bool { return pluginhost.IsPageTab(plugins.Serves(), tab) },
		"coderLabel":    CoderLabel,
		"coderRename": func(coder string) string {
			if rename == nil {
				return ""
			}
			return rename(coder)
		},
		"fileOpen":       func(open markdown.FileOpen) template.HTML { return template.HTML(open.Control()) },
		"clipView":       func() template.HTML { return template.HTML(markdown.ClipViewControl) },
		"list":           func(values ...any) []any { return values },
		"join":           strings.Join,
		"shellWord":      clirun.ShellWord,
		"visible":        VisibleLine,
		"worktreeChoice": WorktreeChoice,
		"projectName": func(path string) string {
			p := strings.TrimSpace(path)
			if p == "" {
				return ""
			}
			return filepath.Base(filepath.Clean(p))
		},
		"hostBarClass": HostBarClass,
		"hostBarStyle": HostBarStyle,
		"hostTabClass": HostTabClass,
		"hostTabLabel": HostTabLabel,
		"hostAlert":    HostAlert,
		"dict": func(pairs ...any) map[string]any {
			m := make(map[string]any, len(pairs)/2)
			for i := 0; i+1 < len(pairs); i += 2 {
				key, _ := pairs[i].(string)
				m[key] = pairs[i+1]
			}
			return m
		},
	}
	return template.Must(template.New("").Funcs(funcMap).ParseFS(templatesFS, "templates/*.gohtml"))
}

// CoderLabel names a coder id for display. One implementation for the
// templates and the handlers, so a label never differs by surface. A brand
// casing the plain capitalization cannot produce is special cased.
func CoderLabel(id string) string {
	if id == "opencode" {
		return "OpenCode"
	}
	if id == "" {
		return ""
	}
	return strings.ToUpper(id[:1]) + id[1:]
}

// Flash carries a one-shot notice from a previous request.
type Flash struct {
	Message string
	Level   string // "success" | "error" | "info"
}

// Page carries request-scoped metadata shared by all templates.
type Page struct {
	Title     string
	ActiveTab string
	Flash     Flash
	// FlashProject, when set, anchors the flash to a project card on the projects
	// page (rendered there instead of at the top of the page).
	FlashProject string
	CSRFToken    string
	User         string
	// MultiCoder is true when more than one coder is active, switching on the
	// coder badges and selectors across the UI.
	MultiCoder bool
	QuickNav   QuickNav
	// Jingle is the cross-device notification jingle selection, rendered into
	// a meta tag so the client picks the right tune.
	Jingle string
	// HasTabStrip marks the attach pages, which render the terminal tab strip
	// inline. Every other page gets a hidden switcher-only terminal-tabs
	// instance from the layout, so the double Ctrl/Meta switcher works app wide.
	HasTabStrip bool
	// AssistantNews is QuickNav.AssistantNews at render time, what the rail,
	// the tab bar and the switcher's overview row carry as the area's one dot.
	AssistantNews bool
	// TriggerNews says whether a global trigger holds unread news, the dot of
	// the rail's Triggers and of its row in the Cockpit sheet.
	TriggerNews bool
	// BackupReviewCount is the number of open backup overwrite reviews,
	// rendered as a badge on the Settings nav so the pending resolution is
	// visible app wide. Fresh on every navigation (whole body boost).
	BackupReviewCount int
	// Setup is the state of the setup for the ring, its menu and the dots on
	// Settings, Setup and the phone's Cockpit tab.
	Setup SetupStatus
	// SetupWay is the line on the settings pages of a Setup item, nil on every
	// other page.
	SetupWay *SetupWay
	// UnreadNews is the number of unread notifications at render time, what
	// the bell counts. The phone's Cockpit tab carries no bell and reads it for
	// its dot, see CockpitNews.
	UnreadNews int
	// Steered marks the coders an open job holds, keyed by terminal id: the
	// assistant owns those and may write into them, and every surface shows
	// it as the purple steered mark. SteerPrefill carries the stored
	// criterion of a closed job, which is what the steer dialog offers when
	// such a terminal is steered again. Surfaces read both by id
	// (`{{index $.Steered .ID}}`) instead of carrying the values through
	// their own view structs; the fragments refresh on the terminals event,
	// so the marks stay current without client logic.
	Steered      map[string]bool
	SteerPrefill map[string]string
	// Steerers names the assistant behind each mark, read through SteeredBy.
	Steerers map[string]Steerer
	// Working marks the sessions somebody is working in right now, keyed by
	// terminal id, read the same way (`{{index $.Working .ID}}`). It is the
	// state at render time; the client keeps it live from the activity
	// event, toggling the same class on the same icons.
	// The value is the unix millisecond the mark went up, rendered as
	// `data-working-since`, which pins the mark's animation to that moment;
	// see activity.Tracker.Working.
	Working map[string]int64
	// Host is the machine's load, memory and disk at render time, so the status
	// line is right before the first event arrives. It refreshes over
	// the event stream from there.
	Host hostinfo.Stats
	// Links is the status line's links chip at render time, read off the
	// same project browser the quick nav carries. It refreshes over the
	// docker event from there.
	Links StatusLinks
	// Cost is the status line's cost item at render time. It refreshes over
	// the costs event from there.
	Cost CostStatus
	// Access is who the page is for: the owner, or a guest of a shared
	// project who sees the owner's pages under the link's address. Only the
	// guest's page sets it.
	Access Access
	// TerminalExamples are what the empty terminals area offers its owner, on
	// the page and in the phone's sheet.
	TerminalExamples []Example
}

// QuickNav feeds the quick nav floating button: the live sessions and shells you
// can jump to, plus the identifier of the one you are currently attached to.
type QuickNav struct {
	// Active is the flat list of live coders and shells, ordered exactly like the
	// attach page tab strip (same @dc_tab_pos sort), so the quick nav and the tab
	// strip agree and a drag in either persists through POST /terminal-tabs/order.
	Active []TerminalTab
	// Strip is Active folded like the tab strip: split view groups become one
	// entry with their members, so the quick nav renders groups as blocks.
	Strip []StripTab
	// TerminalNews says whether a coder or a shell holds unread news, the one
	// question the Terminals button of the rail and the tabbar asks. A
	// compose action, a backup job, a standing git question and the assistant
	// are no terminals and stay out of it, only the bell counts them in.
	// Rendered server-side so the dot survives a boosted body swap (the
	// app-wide event stream sends its snapshot on connect, not per
	// navigation); the client keeps it live from there.
	TerminalNews bool
	CurrentID    string
	// Focus is the split member whose pane is active on the current page, so
	// the group block can mark that member row and the project context can
	// follow it even when the group's members span several projects.
	Focus string
	// CurrentProject is the project of the page you're on (terminal/editor), used
	// to preselect it in the new-session / new-shell forms. Empty when there is
	// no project context.
	CurrentProject string
	// CurrentProjectPath is that project's working directory, for the direct
	// "new shell in current project" form (which posts a path, not a name).
	CurrentProjectPath string
	// CurrentPath is the path of the page being rendered, passed to the create
	// forms as their Cancel return target.
	CurrentPath string
	// AllProjects feeds the two-level project browser: every project (alpha
	// sorted, like the projects page) with its editor, sessions and shells.
	AllProjects []ProjectNav
	// DockerActions is the configured compose commands, the same list for
	// every project because it describes the install and not one stack. The
	// project detail's docker menu carries them exactly like the projects
	// page's compose button does.
	DockerActions []DockerButton
	// Assistants are every assistant that lives, in the list column's order.
	// The switcher lists each as a destination of its own, found by its name
	// the way a terminal is found by its name and project.
	Assistants []AssistantCard
}

// AssistantNews reports whether any assistant holds an answer nobody has read.
// One mark for the whole area, like the terminals': news in one of them is
// news whichever the entry opens, and which one it is in is what the rows say.
func (q QuickNav) AssistantNews() bool {
	for _, a := range q.Assistants {
		if a.News {
			return true
		}
	}
	return false
}

// HasInactiveCoders reports whether any project carries a resumable session.
// It switches on the resume section in the tab strip's plus menu.
func (q QuickNav) HasInactiveCoders() bool {
	for _, p := range q.AllProjects {
		if len(p.InactiveCoders) > 0 {
			return true
		}
	}
	return false
}

// TerminalTab is one entry in the attach page tab strip: a live coder or shell.
type TerminalTab struct {
	ID        string
	Launch    string // names the terminal from start to end, see coder.Running.Launch
	Name      string
	URL       string
	Project   string // owning project name, shown under the tab name
	Coder     string // owning coder id, empty for shells
	Launcher  string
	Kind      string // "coder" or "shell"
	HasNews   bool
	Working   int64 // since when somebody is working in there, zero for nobody, see Page.Working
	StartedAt time.Time
	TabPos    int    // strip position from @dc_tab_pos, 0 when unset
	Group     string // split view group id from @dc_tab_group, empty when ungrouped
	GroupPos  int    // position inside the group from @dc_tab_gpos, 0 when unset
	GroupName string // group display name from @dc_tab_gname, may be empty
	GroupCol  int    // column inside the group from @dc_tab_gcol, 0 for a column of its own
}

// StripTab is one rendered entry of the tab strip: a single session, or a
// split view group folding several sessions into one tab. Group entries fill
// the embedded TerminalTab with the group's values (ID is the group id, URL
// the split page, Kind "split", HasNews the aggregate) and carry the member
// sessions in group order.
type StripTab struct {
	TerminalTab
	Members []TerminalTab
}

// MemberIDs returns the space separated session ids behind this strip entry,
// the members for a group, the session itself otherwise. The strip client
// posts these expanded ids when it persists the tab order.
func (t StripTab) MemberIDs() string {
	if len(t.Members) == 0 {
		return t.ID
	}
	ids := make([]string, len(t.Members))
	for i := range t.Members {
		ids[i] = t.Members[i].ID
	}
	return strings.Join(ids, " ")
}

// IsActive reports whether this strip entry represents the current page: the
// entry itself, or for a group one of its members, so a member's own page
// keeps its group tab highlighted.
func (t StripTab) IsActive(currentID string) bool {
	if currentID == "" {
		return false
	}
	if t.ID == currentID {
		return true
	}
	for i := range t.Members {
		if t.Members[i].ID == currentID {
			return true
		}
	}
	return false
}

// MemberCols returns the space separated column indices matching MemberIDs (0
// for a member that renders as a column of its own). The strip is the split
// page's live mirror, so a column change made anywhere travels to an open
// split through this attribute, the way the member order does.
func (t StripTab) MemberCols() string {
	if len(t.Members) == 0 {
		return ""
	}
	cols := make([]string, len(t.Members))
	for i := range t.Members {
		cols[i] = strconv.Itoa(t.Members[i].GroupCol)
	}
	return strings.Join(cols, " ")
}

// MemberKinds returns the space separated kinds matching MemberIDs, so the
// strip client knows each member's stop/delete endpoint.
func (t StripTab) MemberKinds() string {
	if len(t.Members) == 0 {
		return t.Kind
	}
	kinds := make([]string, len(t.Members))
	for i := range t.Members {
		kinds[i] = t.Members[i].Kind
	}
	return strings.Join(kinds, " ")
}

// SetupOpen is how many items of the setup are neither done nor hidden.
func (p Page) SetupOpen() int { return len(p.Setup.Open) }

// CockpitNews says whether the phone's Cockpit tab wears its dot: something in the
// sheet it opens wants attention, an unread notification, an open backup
// review or an open setup item. It carries no number, the counts are in the
// sheet.
func (p Page) CockpitNews() bool {
	return p.UnreadNews > 0 || p.BackupReviewCount > 0 || p.SetupOpen() > 0
}

// CockpitLabel is the Cockpit tab's name while it says more than its word:
// the server's state past a threshold and the news the dot stands for, empty
// otherwise so the visible word names the tab. @dc/cockpit builds the same
// from the page once a reading or the news moved.
func (p Page) CockpitLabel() string {
	parts := []string{"Cockpit"}
	switch HostTabClass(p.Host) {
	case "text-red":
		parts = append(parts, "server critical")
	case "text-yellow":
		parts = append(parts, "server busy")
	}
	if p.UnreadNews > 0 || p.BackupReviewCount > 0 {
		parts = append(parts, "news")
	}
	if p.SetupOpen() > 0 {
		parts = append(parts, "something to set up")
	}
	if len(parts) == 1 {
		return ""
	}
	return strings.Join(parts, ", ")
}

// Steerer is the assistant that steers a terminal: its title, which
// assistant_title.gohtml words the way the assistants list does, and its
// thread.
type Steerer struct {
	Title string
	URL   string
}

// SteeredBy is the assistant steering the terminal, nil when none does. A
// guest's page never names it, the title is the owner's own thread title, so
// a guest's map is never read even where a render filled it.
func (p Page) SteeredBy(id string) *Steerer {
	by, ok := p.Steerers[id]
	if !ok || p.Access.Guest {
		return nil
	}
	return &by
}
