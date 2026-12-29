package render

// SettingsNav feeds the settings sidebar, the one navigation every settings
// page shares (`settings_nav.gohtml`). Active names the entry to mark, like
// "terminals" or "messengers", and "docs" on the Cockpit sheet. The coder
// pages are settings of one coder, so the sidebar picks the coder first and
// the page then shows that coder's sections: with several coders active the
// entry becomes one row per coder (Selected marks it), a single coder host
// keeps one plain Coder row pointing at Home.
type SettingsNav struct {
	Active   string
	Coders   []SettingsCoder
	Selected string // coder id the page is scoped to, empty off the coder pages
	Section  string // active coder section: "instructions" | "agents" | "skills" | "models" | "statusline"
	// StatusLine says whether the coder this page is scoped to carries the
	// status line section, which only claude does. A section not every coder
	// has is a tab not every coder shows.
	StatusLine bool
	Reviews    int // open backup overwrite reviews, badge on the backup entry
	Ollama     bool
}

// SettingsCoder is one coder row in the settings sidebar. URL keeps the
// section the page is on, so switching the coder stays in the same section.
type SettingsCoder struct {
	ID  string
	URL string
}

// Multi reports whether the coder entry splits into one row per coder. Single
// coder hosts keep the plain Coder row, like every other adaptive surface.
func (n SettingsNav) Multi() bool { return len(n.Coders) > 1 || n.Ollama }

// JingleOption is one selectable notification jingle. The IDs must match the
// tune keys in the client's @dc/jingle module.
type JingleOption struct {
	ID    string
	Label string
}

// PushDevice is one registered Web Push subscription shown on the settings
// page. Endpoint lets the dc-push-settings element recognize the row that
// belongs to the current device. Stale marks devices bound to older VAPID
// keys that can no longer receive pushes.
type PushDevice struct {
	ID       string
	Label    string
	Endpoint string
	Added    string
	Icon     string
	Stale    bool
}

// PushWebhook is one registered notification webhook.
type PushWebhook struct {
	ID  string
	URL string
}

// SettingsCtxData feeds /ctx/settings and the Cockpit sheet.
type SettingsCtxData struct {
	Page
	SettingsNav SettingsNav
}

type SettingsTerminalsData struct {
	Page
	SettingsNav    SettingsNav
	RestoreEnabled bool
	HistoryEnabled bool
	Paste          PasteSetting
}

// Chars is a string because a refused value goes back into the field.
type PasteSetting struct {
	On      bool
	Chars   string
	Error   string
	Min     int
	Max     int
	Default int
}

type SettingsOllamaData struct {
	Page
	SettingsNav SettingsNav
	Address     string
	Models      []OllamaModel
	MaxRunes    int
}

type OllamaModel struct {
	Name   string
	Source string
	Added  bool
}

// SettingsDockerData feeds the docker settings page: which daemon the cockpit
// talks to, and the compose commands its menus offer.
type SettingsDockerData struct {
	Page
	SettingsNav SettingsNav
	// DockerHost is the stored docker-host setting, empty means resolve
	// automatically. DockerStatus is the current connection line under the
	// field, DockerConnected colors it.
	DockerHost      string
	DockerStatus    string
	DockerConnected bool
	// Actions is the configured compose commands, each with the argv it
	// splits into, so the form shows what a line really becomes. Empty means
	// no buttons anywhere, and the page then offers the defaults back.
	Actions []DockerActionRow
	// Icons is the icon vocabulary an entry picks from, name and picture.
	Icons []DockerIcon
	// LinkRules is where a container's own address comes from, each rule with
	// what it finds in what runs right now. Empty means the menus offer the
	// published ports and nothing else.
	LinkRules []DockerLinkRuleRow
	// LinkSchemes is what a rule may pin its links to, the empty one being
	// the page's own scheme.
	LinkSchemes []string
}

// SettingsProjectsData feeds the projects settings pages, one per tab.
type SettingsProjectsData struct {
	Page
	SettingsNav SettingsNav
	// Include is whether a new worktree gets the ignored files its project
	// names.
	Include        bool
	IncludeTimeout string
	PostScript     string
	Timeout        string
	Env            []string
}

// SettingsEditorData feeds the editor settings pages, one per tab. The values
// are the effective ones, so a form always shows what applies, not what happens
// to be stored. Section marks the open tab the way the coder pages mark theirs,
// so the page can grow more of them.
type SettingsEditorData struct {
	Page
	SettingsNav    SettingsNav
	Section        string
	GitPollSeconds int
	// FilePollSeconds is the interval of the settings' Files tab, how often an
	// open editor's tabs and unfolded folders are looked at on disk and the
	// workspace of an assistant's open Files tab is listed. Deliberately not
	// the git one: the two cost different things.
	FilePollSeconds int
	// Autosave is the Files tab's switch, on unless it was switched off.
	Autosave     bool
	DiffMaxLines int
	DiffMaxKiB   int
	// Exclusions is the newline joined folder list the search tab edits.
	Exclusions string
	// LSPProfiles are the code navigation's language server profiles the
	// LSP tab offers a server select for.
	LSPProfiles []EditorLSPProfile
	// LSPIdleSeconds is how long a project's language servers stay up
	// without editor action, with its default and the range the field
	// accepts.
	LSPIdleSeconds int
	LSPIdleDefault int
	LSPIdleMin     int
	LSPIdleMax     int
	// LSPMaxProjects is how many projects may run language servers at
	// once, with its default and the range the field accepts.
	LSPMaxProjects        int
	LSPMaxProjectsDefault int
	LSPMaxProjectsMin     int
	LSPMaxProjectsMax     int
}

// EditorLSPProfile is one language on the LSP tab: its select offers
// Automatic, Server over Docker, and Off, with Selected carrying the
// stored pick, "auto" while nothing explicit is stored. Command is the
// full line the description names, DockerOK whether the local daemon
// answers right now.
type EditorLSPProfile struct {
	ID       string
	Label    string
	Command  string
	Server   string
	Selected string
	DockerOK bool
}

// SettingsVoiceData feeds the assistant settings page's voice tab: one select
// per speech engine, the same three way choice the editor LSP page offers.
// Section marks the open tab the way the editor pages mark theirs, so the
// page can grow more of them.
type SettingsVoiceData struct {
	Page
	SettingsNav SettingsNav
	Section     string
	// Engines are the speech engines, each with its select. Selected carries
	// the stored pick, "auto" while nothing explicit is stored.
	Engines []VoiceEngine
	// DockerOK is whether the local daemon answers right now, named in the
	// description under each select.
	DockerOK   bool
	AutoSubmit bool
}

// SettingsApprovalsData is the Approvals section: one switch per kind of
// approval, each for every assistant and global trigger, and the tools allowed
// for good.
type SettingsApprovalsData struct {
	Page
	SettingsNav  SettingsNav
	Approvals    []ApprovalRow
	AllowedTools []AllowedToolRow
}

// AllowedToolRow is one tool allowed for good: Tool its full name, Name its own
// and Server the MCP server it comes from, empty for a coder's own tool.
type AllowedToolRow struct {
	Tool   string
	Name   string
	Server string
}

// ApprovalRow is one kind of approval on that page; Ask is whether it waits for
// the user.
type ApprovalRow struct {
	ID    string
	Label string
	Hint  string
	Ask   bool
}

// SettingsAssistantThreadData is the Thread tab: one switch per kind of
// message the cockpit writes into a thread unasked, and when a paste into the
// message box becomes a file.
type SettingsAssistantThreadData struct {
	Page
	SettingsNav SettingsNav
	Section     string
	Kinds       []NoteKindRow
	Paste       PasteSetting
}

// NoteKindRow is one kind on that tab; Unfolded is whether it arrives
// unfolded.
type NoteKindRow struct {
	ID       string
	Label    string
	Hint     string
	Unfolded bool
}

// SettingsAssistantJobsData feeds the assistant settings page's jobs tab. One
// number: how many checks may run at once across every assistant. Section marks
// the open tab the way the voice tab does.
type SettingsAssistantJobsData struct {
	Page
	SettingsNav SettingsNav
	Section     string
	// MaxChecks is the stored limit, Min and Max what the field accepts, and
	// Default what it falls back to, named in the help text so the number is
	// never a mystery.
	MaxChecks int
	Min       int
	Max       int
	Default   int
}

// VoiceEngine is one engine on the voice page.
type VoiceEngine struct {
	// Key is the form field and settings suffix ("stt", "tts").
	Key string
	// Label names what the engine does, Detail what runs behind it.
	Label  string
	Detail string
	// Server is the engine's short name, the value scheme's Docker option.
	Server   string
	Selected string
	// OptionKey is the form field of the engine's second select, empty for an
	// engine with nothing to pick; OptionLabel names it, OptionDetail stands
	// under it, Options are the fixed choices and OptionSelected the one in
	// force, which is the engine's own default while nothing is stored.
	OptionKey      string
	OptionLabel    string
	OptionDetail   string
	Options        []VoiceOption
	OptionSelected string
}

// VoiceOption is one choice of an engine's second select: the stored id and
// what the page calls it.
type VoiceOption struct {
	ID    string
	Label string
}

// BackupSection is one selectable export section on the backup form.
// Requires carries the space joined section ids this one depends on, for
// the dc-backup-sections dependency enforcement; RequiresLabels the same
// dependencies as human labels, rendered under the checkbox so the
// relationship is visible before anything toggles.
// Detail carries an extra enumeration line under the checkbox, the dotfiles
// section lists the files it discovered there.
type BackupSection struct {
	ID             string
	Label          string
	Description    string
	Detail         string
	Available      bool
	Requires       string
	RequiresLabels string
}

// BackupGroup groups the export sections on the backup page.
type BackupGroup struct {
	Label    string
	Sections []BackupSection
}

// BackupImportSection is one section found in an uploaded backup archive.
// Requires and RequiresLabels drive the same dependency enforcement and
// hint as the export form, limited to the sections the archive contains.
type BackupImportSection struct {
	ID             string
	Label          string
	Description    string
	Files          int
	Size           string
	Supported      bool
	Requires       string
	RequiresLabels string
}

// BackupImport describes an uploaded archive waiting for the import
// selection, the adaptive part of the import flow.
type BackupImport struct {
	Token    string
	Created  string
	Host     string
	Version  string
	Sections []BackupImportSection
}

// BackupReviewRow is one overwritten file awaiting a keep, restore, or
// merge decision. It carries the CSRF token so the shared row template can
// render its action forms without extra template helpers. Restart marks
// cockpit files, restoring or merging one restarts the server.
type BackupReviewRow struct {
	ID        string
	Path      string
	CSRFToken string
	Restart   bool
}

// BackupRow is one stored backup in the export tab list.
type BackupRow struct {
	ID       string
	Name     string
	Created  string
	Size     string
	Sections int
	Running  bool
	Done     bool
	Error    string
}

// SettingsBackupData feeds the backup settings page. Tab picks the visible
// pane, "export" or "import", resolved server side so every redirect flow
// lands on the right one.
type SettingsBackupData struct {
	Page
	SettingsNav     SettingsNav
	Tab             string
	Backups         []BackupRow
	Import          *BackupImport
	ImportError     string
	Review          []BackupReviewRow
	ReviewMoreCount int
}

// SettingsBackupNewData feeds the create backup form page.
type SettingsBackupNewData struct {
	Page
	SettingsNav SettingsNav
	Groups      []BackupGroup
}

// BackupListData feeds the standalone backup list fragment, pulled live by
// dc-backup-list. It carries no flash, so a live refresh never eats the
// redirect flash of a create or delete.
type BackupListData struct {
	Backups   []BackupRow
	CSRFToken string
}

// BackupMergeData feeds the merge page for one overwritten file. Restart
// marks cockpit files, saving a merge or restoring restarts the server.
type BackupMergeData struct {
	Page
	SettingsNav SettingsNav
	ID          string
	FilePath    string
	Text        bool
	Content     string
	Previous    string
	Restart     bool
}

// SettingsNotificationsData feeds the notifications settings page.
type SettingsNotificationsData struct {
	Page
	SettingsNav    SettingsNav
	Jingles        []JingleOption
	Selected       string
	VAPIDPublicKey string
	Devices        []PushDevice
	StaleDevices   bool
	Webhooks       []PushWebhook
	BaseURL        string
}

// SettingsSSHAgentData feeds the SSH agent settings page: the keys with their
// state, who may sign, and how long an opened key stays open.
type SettingsSSHAgentData struct {
	Page
	SettingsNav SettingsNav
	Agent       SSHAgentView
	Policies    []SSHAgentPolicy
	TTLMinutes  int
	MaxTTL      int
}

// SSHAgentView is the agent's state, the part of the page dc-ssh-keys pulls
// again when a key opened or closed.
type SSHAgentView struct {
	Active    bool
	External  string
	Refused   string
	Failure   string
	Keys      []SSHAgentKey
	CSRFToken string
}

// SSHAgentKey is one default key file. LeftMS is how many milliseconds it
// stays open, counted when the page rendered, the browser counts down from it
// on its own monotonic clock, so a device clock that is off changes nothing.
type SSHAgentKey struct {
	Path        string
	Type        string
	Fingerprint string
	Comment     string
	Protected   bool
	Open        bool
	LeftMS      int64
}

// SSHAgentPolicy is one kind of caller and what the agent does for it.
type SSHAgentPolicy struct {
	Kind  string
	Value string
}

// Label names the kind of caller on the page.
func (p SSHAgentPolicy) Label() string {
	switch p.Kind {
	case "ui":
		return "Git actions of the UI"
	case "shell":
		return "Shells"
	case "coder":
		return "Coders"
	case "assistant":
		return "Assistants and global triggers"
	}
	return p.Kind
}
