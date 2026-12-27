package render

import (
	"strings"

	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/share"
)

// EditorData is the model for the code editor page of a project or a workspace.
type EditorData struct {
	Page
	Project project.Project
	// Workspace is set for the workspace of an assistant or a global trigger,
	// Project is empty then.
	Workspace  *EditorWorkspace
	MaxEditKiB int64
	// MaxEditSize is the same limit as the file tree writes its sizes, so the
	// sentence in the empty editor reads like the rows next to it rather than
	// as a five digit KiB number.
	MaxEditSize string
	// Projects feeds the project switcher in the file tree header, one entry
	// per selectable project linking to its editor page.
	Projects []EditorProject
	// The diff's limits ride along as page data: the diff itself is computed in
	// the browser, so this is where the values have to be. How it looks, the
	// view and the folding, is not here, that is per device in the editor's own
	// settings.
	DiffMaxLines int
	DiffMaxKiB   int
	// Autosave rides along like the limits above, so a page that is already
	// open keeps what it was rendered with.
	Autosave bool
	// LSPExts is the code navigation surface as comma joined `ext:Label`
	// pairs of the enabled language server profiles, so the client never
	// mirrors the registry and a disabled profile leaves no surface.
	LSPExts string
	// LSPNames lists the extensions, comma joined, whose language server
	// names classes, so the editor offers copying a class name there alone.
	LSPNames string
	// Terminal is the session id a panel-marked coder create handed back via
	// ?terminal=, rendered into the page because the client must not read it
	// from the URL: a boosted navigation swaps the body before it pushes the
	// URL, so the editor's init still sees the previous address. The editor
	// opens that session as a tab.
	Terminal string
	// View is the panel the page opens on, "commit" or "compare", rendered
	// for the same reason the terminal id is: the projects page's git menu
	// links into a view, and the client reads it off the page, never the URL.
	// Empty is the plain editor.
	View string
	// File is the project relative path a terminal link asks the page to open,
	// at Line and Col when they are above 0.
	File string
	Line int
	Col  int
	// Suggested says the compare view opens on the pair the repository
	// suggests, as a file of an assistant's Changes does.
	Suggested bool
	// From and To are the pair the compare view opens on where a link names
	// one, as a commit of an assistant's Changes does, both empty otherwise.
	From string
	To   string
}

type EditorWorkspace struct {
	// Key is the kind and the id of the owner with a slash between them.
	Key string
	// Name is the owner's name. Noun is "assistant" or "global trigger".
	Name string
	Noun string
	// URL is the owner's page, ListURL and ListName the area it belongs to.
	URL      string
	ListURL  string
	ListName string
	// Path is the workspace on this host.
	Path string
	// FilesDir is the folder the tree unfolds on the first visit.
	FilesDir string
	// Generated names assistant.GeneratedFiles, separated by spaces. Note says
	// why they are read only.
	Generated string
	Note      string
	// Bare says which files will show here, while there are none.
	Bare string
}

func (d EditorData) RootName() string {
	if d.Workspace != nil {
		return d.Workspace.Name
	}
	return d.Project.Name
}

func (d EditorData) RootPath() string {
	if d.Workspace != nil {
		return d.Workspace.Path
	}
	return d.Project.Path
}

// Grants is the files grant alone for a workspace.
func (d EditorData) Grants() string {
	if d.Workspace != nil {
		return string(share.Files)
	}
	return d.Access.Grants()
}

// EditorProjectsData feeds the switcher fragment, the very rows the editor
// page renders for its project palette. The client pulls it when the project
// set changes instead of building the markup a second time in the browser.
type EditorProjectsData struct {
	Projects []EditorProject
}

// EditorProject is one row of the editor's project palette. The rows render
// with the data-project-* attributes @dc/project-sort reads, so the client
// orders them like every other project listing, and they carry the git facts a
// worktree is told apart by. Every fact here comes from the file reads the
// project list already did (internal/gitfacts), no git process runs for the
// palette.
type EditorProject struct {
	Name         string
	URL          string
	Current      bool
	Active       bool
	LastUsedUnix int64
	// Repo is the repository the row belongs to as a reader names it: the main
	// project's name for a worktree that has one in the cockpit, the last path
	// element of the main repository otherwise, the project's own name for a
	// repository, empty for a directory that is no repository at all.
	Repo string
	// Branch is the checked out branch, or a short hash on a detached HEAD.
	Branch string
	// Worktree marks a linked worktree, WorktreeOf names its main project when
	// that project lies in the cockpit, and WorktreeMain is the main
	// repository's path on disk for the worktree whose main does not.
	Worktree     bool
	WorktreeOf   string
	WorktreeMain string
	// Search is what the palette's query is matched against: the project's
	// name, its repository, its branch and its tags in one line, so "dev
	// htmx" lands on the one worktree of dev-cockpit that stands on the htmx
	// branch.
	Search string
	// Tags are the project's tags, a worktree carries none.
	Tags []project.Tag
}

// WorktreeName is what a worktree's row names ahead of its repository: the
// name without a leading "<repo>-", the whole name when it does not start so.
func (p EditorProject) WorktreeName() string {
	if rest, ok := strings.CutPrefix(p.Name, p.Repo+"-"); ok && p.Repo != "" && rest != "" {
		return rest
	}
	return p.Name
}

// EditorTerminalsData feeds the editor's terminals fragment: the live coders
// and shells of one project in tab strip order, plus the project's inactive
// coders, as the picker's rows and the views of terminal tabs.
type EditorTerminalsData struct {
	Sessions  []EditorTerminal
	Inactive  []EditorInactiveCoder
	CSRFToken string
	Access    Access
}

// EditorInactiveCoder is one resumable coder of the picker and its tab.
type EditorInactiveCoder struct {
	ID       string
	Name     string
	Coder    string
	Launcher string
	URL      string
	HasNews  bool
}

// EditorTerminal is one session of the editor's terminals: the picker's row
// and the view a terminal tab mounts its island into.
type EditorTerminal struct {
	ID string
	// Launch names the terminal from its start to its end, a coder's ID follows
	// the session it runs (coder.Running.Launch). The view and its tab hold the
	// launch. Held lists the other addresses a coder's terminal answers to.
	Launch    string
	Held      string
	Name      string
	Kind      string // "coder" or "shell"
	Coder     string
	Launcher  string
	URL       string
	StreamURL string
	ResizeURL string
	InputURL  string
	// TextURL serves the copy view's text face, ConversationURL its
	// conversation face, coders only.
	TextURL         string
	ConversationURL string
	ScrollHistory   bool
	HasNews         bool
	Working         int64
	Steered         bool
	SteeredBy       *Steerer
	SteerPrefill    string
	// FilesData feeds a coder's files modal, the same one the attach pages
	// carry; nil for shells and for coders whose files cannot be listed.
	FilesData *CoderFilesData
}
