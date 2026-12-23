package render

import (
	"slices"
	"strings"

	"github.com/marein/dev-cockpit/internal/share"
)

// Access is who a page is rendered for and what that one may do. The zero
// value is the signed in owner, who may do everything. A guest of a link reads
// the link's projects and assistants under the link's address and does in the
// project or the assistant its request is bound to what the link grants
// there, which a template asks with Can and a script reads from Grants.
type Access struct {
	Guest bool
	// Base stands in front of every address of the cockpit a page links or
	// calls: empty for the owner, the link's own address for a guest.
	Base string
	// Project is the project of the link a guest's request is bound to, empty
	// on a page that belongs to none of them.
	Project string
	// Projects and Assistants say which kinds the guest's link carries, the
	// areas its rail offers.
	Projects   bool
	Assistants bool
	grants     []share.Permission
}

// GuestAccess is a guest's on the link at base, in the resource of the link
// its request is bound to, none for an empty target.
func GuestAccess(base string, sh share.Share, kind share.Kind, target string) Access {
	r, _ := sh.Resource(kind, target)
	project := ""
	if kind == share.KindProject {
		project = target
	}
	return Access{
		Guest:      true,
		Base:       base,
		Project:    project,
		Projects:   len(sh.Targets(share.KindProject)) > 0,
		Assistants: len(sh.Targets(share.KindAssistant)) > 0,
		grants:     r.Permissions,
	}
}

// Can reports whether p is granted.
func (a Access) Can(p share.Permission) bool {
	return !a.Guest || slices.Contains(a.grants, p)
}

// Grants lists the permissions in effect, space separated, the way a data
// attribute carries them to a script.
func (a Access) Grants() string {
	var names []string
	for _, p := range share.All {
		if a.Can(p) {
			names = append(names, string(p))
		}
	}
	return strings.Join(names, " ")
}

// ShareUnit is one choice of the unit the lifetime is counted in.
type ShareUnit struct {
	Value string
	Label string
}

// SharePermission is one permission a link can grant on a resource, the way a
// form offers it. Hint names what it lets the guest do, Warning stands under
// the switch and says what else comes with it. On marks it switched on.
type SharePermission struct {
	Value   share.Permission
	Label   string
	Hint    string
	Warning string
	Icon    string
	On      bool
}

// ShareResource is one project or assistant on a link, Target what a form
// names it by, Name what the list shows. Permissions are what it can be
// granted, each on or off.
type ShareResource struct {
	Kind        string
	Target      string
	Name        string
	Permissions []SharePermission
}

// Key is how a form names the resource, its kind and its target.
func (r ShareResource) Key() string {
	return r.Kind + ":" + r.Target
}

// ShareRow is one standing link of the list, Soon when it ends within a day.
type ShareRow struct {
	ID        string
	Name      string
	EditURL   string
	Resources []ShareResource
	CreatedAt string
	ExpiresAt string
	Soon      bool
}

// ShareCreated is a link just made, shown this once: the token is in no file
// and nowhere else after this answer. Opens are its projects and assistants.
type ShareCreated struct {
	URL       string
	Name      string
	Opens     []ShareOpened
	ExpiresAt string
}

// ShareOpened is a project or an assistant of a link just made, Grants what
// the link grants there, empty when that is reading alone.
type ShareOpened struct {
	Name   string
	Grants string
}

// Granted reports whether any of them grants more than reading.
func (c ShareCreated) Granted() bool {
	return slices.ContainsFunc(c.Opens, func(o ShareOpened) bool { return o.Grants != "" })
}

// ReadOnly reports whether any project or assistant grants reading alone.
func (c ShareCreated) ReadOnly() bool {
	return slices.ContainsFunc(c.Opens, func(o ShareOpened) bool { return o.Grants == "" })
}

// SettingsSharingData feeds the list of links. Open is the New link the page
// opens at once, from a project's or an assistant's Share, empty otherwise.
type SettingsSharingData struct {
	Page
	SettingsNav SettingsNav
	Open        string
	Shares      []ShareRow
}

// ShareNewData feeds the form that makes a link, in the dialog (Modal) and as
// a page, with what the address named picked, and the link it made (Created).
// Entries are the picked ones as the form lists them, Offers every choice as
// the entry a pick adds. ExpiresAt is what the expiry the form stands on gives
// from now.
type ShareNewData struct {
	Page
	SettingsNav SettingsNav
	Modal       bool
	Opens       Picker
	Entries     []ShareResource
	Offers      []ShareResource
	Units       []ShareUnit
	Amount      int
	Unit        string
	ExpiresAt   string
	NameMax     int
	Created     *ShareCreated
}

// ShareEditData feeds a link's Edit, in the dialog (Modal) and as a page: what
// it opens, what could still go on it (Add) with the entry each pick adds
// (Offers), its expiry and its revoke. Unit is what the unit select stands
// on, the number starts empty and keeps the expiry.
type ShareEditData struct {
	Page
	SettingsNav SettingsNav
	Modal       bool
	ID          string
	Name        string
	URL         string
	CreatedAt   string
	ExpiresAt   string
	Resources   []ShareResource
	Add         Picker
	Offers      []ShareResource
	Units       []ShareUnit
	Unit        string
}

// GuestAssistantData feeds a guest's page of an assistant on a link: the
// conversation from its window or further back with the button over it, the
// stream it follows and the page it pulls again from PullFrom on, the owner's
// list column of the link's assistants, the turn running since when, and the
// aside of the owner's page under the names AssistantData gives it, read only.
// Composer is nil where the link does not grant writing.
type GuestAssistantData struct {
	Page
	ID               string
	Name             string
	StreamURL        string
	PageURL          string
	PullFrom         string
	Messages         []AssistantMessageView
	Earlier          AssistantEarlier
	Later            AssistantLater
	Ctx              *AssistantCtxData
	Running          int64
	Jobs             []AssistantJobView
	JobsOpen         int
	JobsOlder        int
	JobsListURL      string
	Triggers         AssistantTriggersData
	TriggersListURL  string
	Pins             AssistantPinsData
	PinsListURL      string
	Projects         AssistantProjectsData
	ProjectsListURL  string
	ProjectsWatchURL string
	ProjectViewURL   string
	ProjectDiffURL   string
	FilesURL         string
	WatchingOpen     int
	Composer         *GuestComposer
}

// GuestComposer is the message box of a guest whose link grants writing to
// the assistant: As the link's name every message carries, Text and Error a
// refused message and why, Blocked while the assistant takes none, Stop the
// answer the guest may stop right now, by its id. UploadURL takes the files of
// a message, each up to MaxUploadBytes, and a paste longer than PasteFileChars
// becomes one, 0 leaves it text. SkillsURL answers the skills / lists,
// MentionQuery is the query of the addresses @ asks, it names the assistant.
// Context is the ring beside the box.
type GuestComposer struct {
	As             string
	Text           string
	Error          string
	MaxBytes       int
	Blocked        bool
	Stop           string
	UploadURL      string
	MaxUploadBytes int64
	PasteFileChars int
	SkillsURL      string
	MentionQuery   string
	Context        GuestContext
}

// GuestContext is the context ring beside a guest's message box and its menu,
// each field as AssistantData gives it to the owner's.
type GuestContext struct {
	CoderID string
	Percent int
	Pending bool
	Models  *AssistantModels
	Compact *AssistantCompact
}

// InTab is false, a guest's assistant stands on its page alone.
func (GuestAssistantData) InTab() bool { return false }

// DOMID starts the ids of the guest's page, the owner's page's own.
func (GuestAssistantData) DOMID() string { return "assistant" }
