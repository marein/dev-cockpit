// Package notify records that a target has news, whether it finished the
// current request, asks a question, or waits for a permission, and fans that
// out to the web UI. Events are deliberately not classified further. They are
// produced by provider-native signals: Claude Code Stop/Notification hooks
// dropping JSON files into the provider inbox, the copilot terminal bell, and
// shell prompt marks. State is one small JSON file in the dev-cockpit state
// directory, read and written through the file on every call so a fresh
// process picks up the latest entries.
package notify

import (
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/statefile"
)

const maxStored = 100

// dedupeWindow swallows follow-up signals for a target that already has a
// fresh unread entry: a question dialog and the turn end can ring within
// seconds of each other, and one piece of news deserves one toast. What says
// the opposite of the entry standing there is no follow-up and passes it: a
// failure after news that did not fail, and news the resolver marked urgent,
// see TargetInfo.Urgent. A success after a failure is still swallowed, the
// failure is the word the user must not miss.
const dedupeWindow = 30 * time.Second

// Notification is one entry in the notification center: this target (a
// coder or shell) has news. URL is the page the entry links to. Every entry
// is written as two lines: Title says what happened, Detail says what it
// happened to. Title, when set, replaces the generic "Something new in ..."
// wording everywhere the entry surfaces; an entry without one is a target
// nobody could resolve or an entry from an older build, and falls back to it.
type Notification struct {
	ID         string `json:"id"`
	TargetID   string `json:"targetId"`
	TargetName string `json:"targetName"`
	Title      string `json:"title,omitempty"`
	// Detail is the line below the title, shown where the project would
	// stand (list, toast, push body). The title says what happened and
	// nothing else, so this line says what it happened to: the identifier
	// of the coder, the shell, the job, the trigger, and behind it the text
	// that was written where there is one, an assistant's answer, a check's
	// report, a reaction's answer. A target that writes no text is that
	// identifier alone.
	Detail    string    `json:"detail,omitempty"`
	Project   string    `json:"project"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"createdAt"`
	Read      bool      `json:"read"`
	// Silent marks an entry that was written read from the start, see
	// SetSilent. It is what lets the next silent entry of the same target
	// replace this one without touching the lines a person really read.
	Silent bool `json:"silent,omitempty"`
	// Failed marks news that reports a failure, said by the place that knows
	// it failed, so every surface can draw it red. An entry of an older build
	// carries none and reads as plain news.
	Failed bool `json:"failed,omitempty"`
	// Key names the news an entry was rung for, where whoever rings cannot
	// tell whether it already did, see AddOnce.
	Key string `json:"key,omitempty"`
}

// BackupTarget is the well known target id for finished backup jobs. It is
// no terminal, so the restore prune keeps it alive explicitly and it can
// never collide with the UUID shaped session ids.
const BackupTarget = "backup"

// DockerTargetPrefix names the targets of finished docker compose runs, one
// per project (`docker:<project>`), under the same rules as BackupTarget.
//
// One target per project and not one for all of docker, because a target is
// what holds at most one unread entry: bringing two projects down at the same
// moment is two pieces of news and has to read as two, while a down and an up
// of the same project seconds apart is one and still collapses.
const DockerTargetPrefix = "docker:"

// DockerTarget is the target id one project's compose runs report under.
func DockerTarget(project string) string { return DockerTargetPrefix + project }

// IsDockerTarget reports whether an id is one of them.
func IsDockerTarget(targetID string) bool { return strings.HasPrefix(targetID, DockerTargetPrefix) }

// DockerTargetProject answers the project such an id names.
func DockerTargetProject(targetID string) string {
	return strings.TrimPrefix(targetID, DockerTargetPrefix)
}

// GitPromptTargetPrefix names the targets of standing askpass questions, one
// per project (`gitprompt:<project>`), under the same rules as the docker
// targets: per project because a target holds at most one unread entry, and
// two projects asking at the same moment are two pieces of news.
//
// The entry is how a question reaches somebody with no page open at all, the
// phone in the pocket: the unread entry rides the push channels, and any page
// it opens shows the app-wide dialog. A question that is answered, cancelled
// or timed out marks its target read again, so the bell never claims a
// question that no longer stands.
const GitPromptTargetPrefix = "gitprompt:"

// GitPromptTarget is the target id one project's standing questions report
// under.
func GitPromptTarget(project string) string { return GitPromptTargetPrefix + project }

// IsGitPromptTarget reports whether an id is one of them.
func IsGitPromptTarget(targetID string) bool {
	return strings.HasPrefix(targetID, GitPromptTargetPrefix)
}

// GitPromptTargetProject answers the project such an id names.
func GitPromptTargetProject(targetID string) string {
	return strings.TrimPrefix(targetID, GitPromptTargetPrefix)
}

// ApprovalTargetPrefix names the targets of standing approval questions, one
// per action an assistant waits to take, a compose run or a project delete
// (`approval:<id>`), under the
// same rules as the git question targets: the entry is how the question
// reaches somebody with no page open, phone included, and it marks itself
// read again the moment the question is decided, expired or lost.
const ApprovalTargetPrefix = "approval:"

// ApprovalTarget is the target id one action's approval question reports
// under.
func ApprovalTarget(id string) string { return ApprovalTargetPrefix + id }

// IsApprovalTarget reports whether an id is one of them.
func IsApprovalTarget(targetID string) bool {
	return strings.HasPrefix(targetID, ApprovalTargetPrefix)
}

// ApprovalTargetID answers the action such an id names.
func ApprovalTargetID(targetID string) string {
	return strings.TrimPrefix(targetID, ApprovalTargetPrefix)
}

// SSHKeyTargetPrefix names the targets of the standing questions a terminal
// or an assistant's turn asks the cockpit's ssh agent (`ssh-key:<id>`), one
// per question, under the rules of the approval targets.
const SSHKeyTargetPrefix = "ssh-key:"

// SSHKeyTarget is the target id one such question reports under.
func SSHKeyTarget(id string) string { return SSHKeyTargetPrefix + id }

// IsSSHKeyTarget reports whether an id is one of them.
func IsSSHKeyTarget(targetID string) bool {
	return strings.HasPrefix(targetID, SSHKeyTargetPrefix)
}

// SSHKeyTargetID answers the question such an id names.
func SSHKeyTargetID(targetID string) string {
	return strings.TrimPrefix(targetID, SSHKeyTargetPrefix)
}

// WorktreeTarget is the target id a new worktree project's missing files and
// failed post script report under.
func WorktreeTarget(project string) string { return "worktree:" + project }

// PipelineTarget is the target id a project's failed pipelines report under,
// one per project like the docker targets: the forge keeps one branch of a
// project, and two projects failing at the same moment are two pieces of
// news.
func PipelineTarget(project string) string { return "pipeline:" + project }

// CommentsTarget is the target id the line comments guests write on a
// project report under, one per project like the pipelines.
func CommentsTarget(project string) string { return "comments:" + project }

// TriggerTargetPrefix names the targets of the global triggers' answers, one
// per trigger (`trigger:<id>`). An assistant's trigger rings as its assistant.
const TriggerTargetPrefix = "trigger:"

// TriggerTarget is the target id one global trigger's answers report under.
func TriggerTarget(id string) string { return TriggerTargetPrefix + id }

// TriggerTargetID answers the global trigger such an id names, false for an
// id that is none of them.
func TriggerTargetID(targetID string) (string, bool) {
	return strings.CutPrefix(targetID, TriggerTargetPrefix)
}

// SetupTarget is the target id of the news about Setup.
const SetupTarget = "setup"

// PluginTargetPrefix names the targets of the events a compiled plugin's
// handler skipped, one per plugin (`plugin:<id>`).
const PluginTargetPrefix = "plugin:"

// PluginTarget is the target id one plugin's skipped events report under.
func PluginTarget(id string) string { return PluginTargetPrefix + id }

// PluginTargetID answers the plugin such an id names, false for an id that
// is none of them.
func PluginTargetID(targetID string) (string, bool) {
	return strings.CutPrefix(targetID, PluginTargetPrefix)
}

// TargetInfo carries display context resolved at ingest time.
type TargetInfo struct {
	Name    string
	Title   string
	Detail  string
	Project string
	URL     string
	// Urgent marks news the dedupe window must not swallow: a compose run
	// that failed right after one that went through says the opposite of the
	// fresh unread entry standing there, and that word is owed. The resolver
	// decides at ingest, this service still classifies nothing.
	Urgent bool
	// Failed is written into the entry together with its title, so an entry
	// that replaces or outlasts another never wears a color its words do not
	// say.
	Failed bool
}

// Resolver looks up display context for a target.
type Resolver func(targetID string) TargetInfo

// Event is one fan-out message to SSE subscribers. Targets carries the ids
// of every target with an unread entry, so pages can mark target lists
// live. Added is set only when a new unread notification was ingested (the
// toast trigger); events without it follow a read-state change or an entry
// that was written read.
type Event struct {
	Unread  int           `json:"unread"`
	Targets []string      `json:"targets"`
	Added   *Notification `json:"added,omitempty"`
}

// Service owns the persistent notification list and its subscribers.
// Safe for concurrent use.
type Service struct {
	path     string
	resolver Resolver
	now      func() time.Time
	// signal hears every ingested signal, see SetSignal.
	signal func(targetID string)
	// hook hears every ingested hook, see SetHook.
	hook func(targetID string, ev HookEvent)
	// silent decides whether a target's news is written quietly, see SetSilent.
	silent func(targetID string) bool
	// event hears a signal together with the raw hook name it arrived under
	// and the inbox entry it came in, see SetEvent.
	event func(targetID, kind, entry string)
	// gate decides whether an inbox event lands now, waits for the next pass,
	// or is dropped, see SetInboxGate.
	gate func(coderID, targetID string, ev HookEvent, superseded bool) InboxAction

	mu   sync.Mutex
	subs map[chan Event]struct{}
}

// NewService returns a service persisting to path. The resolver may be nil,
// then names fall back to the target identifier.
func NewService(path string, resolver Resolver) *Service {
	return &Service{
		path:     path,
		resolver: resolver,
		now:      time.Now,
		subs:     map[chan Event]struct{}{},
	}
}

// SetSignal installs a listener that hears every signal this service ingests,
// before anything is collapsed or deduplicated. It exists because the entries
// here are for a person, with their read state and their quiet window, while
// another consumer needs the raw fact that a target reported. This service does
// not know what the listener does with it and must not: it classifies nothing.
// Set it before the pollers start.
func (s *Service) SetSignal(listen func(targetID string)) { s.signal = listen }

// SetHook installs the listener that hears every hook the inbox ingests, the
// ones that make news and the ones that do not, as the raw fact with the
// moment it fired. The inbox is the one channel a coder's own process can
// drop its account of a turn into, which is the only reason it passes
// through here: what a hook means is the coder's rule, this service still
// classifies nothing. Set it before the pollers start.
func (s *Service) SetHook(listen func(targetID string, ev HookEvent)) { s.hook = listen }

// SetInboxGate installs the callback that weighs an inbox event before it
// lands. superseded is true when a newer file for the same target is already
// in the inbox. Set it before the pollers start.
func (s *Service) SetInboxGate(gate func(coderID, targetID string, ev HookEvent, superseded bool) InboxAction) {
	s.gate = gate
}

// SetEvent installs a listener that hears every signal together with the hook
// name it arrived under, "Stop" for a turn that ended and "Notification" for a
// coder that wants attention, the raw names the coders' own hooks use. The
// assistant's triggers listen here. Like the signal listener it is the raw
// fact and nothing else: this service still classifies nothing, it passes the
// name on as it came. A bell has no name, see the caller in main. entry names
// the file of the inbox the signal came in, the coder's inbox and the file's
// own name in it, so the listener can tell one signal from every other; it is
// empty for a signal no file stands behind, a bell. The listener holds what
// it takes of a signal by the time it returns: the file is kept until then
// and gone right after, and a signal whose file outlived the process is
// handed again under the same name, see DrainInbox. Set it before the pollers
// start.
func (s *Service) SetEvent(listen func(targetID, kind, entry string)) { s.event = listen }

// Event is one signal with its hook name that came in no inbox file: the
// notification for the person, the raw fact for the signal listener, and the
// named fact for the event listener. Nothing stands behind it that could be
// handed again, so each of them hears it once, and a process that dies here
// takes it along.
func (s *Service) Event(targetID, kind string) {
	s.Signal(targetID)
	if s.event != nil {
		s.event(targetID, kind, "")
	}
}

// SetSilent installs the predicate that decides whether a target's news is
// written read from the start. It exists for the one case where somebody else
// is already looking at that target: the assistant steers a job on it, it looks
// into that coder when it reports, and its report is the message that reaches
// the user. Ringing for the coder as well would say the same thing twice, and
// the raw one would say it first and with less to say. The entry is still
// written so the history stays complete, and it surfaces nowhere: it counts as
// no unread, marks neither coder nor project, and raises no toast, no jingle
// and no push.
//
// Like SetSignal it is set after construction, because this service classifies
// nothing and must not learn what a job is. Set it before the pollers start.
func (s *Service) SetSilent(quiet func(targetID string) bool) { s.silent = quiet }

// Signal is one ingested signal: the notification for the person, and the raw
// fact for whoever else listens. Every source of news goes through here, the
// inbox files a coder's hooks drop and the bell a pane rings.
func (s *Service) Signal(targetID string) {
	s.Add(targetID)
	if s.signal != nil {
		s.signal(targetID)
	}
}

// Add ingests one event, collapses older unread entries of the same target,
// and notifies subscribers. A target therefore holds at most one unread
// entry, no matter how many signals fired. Entries start unread unless the
// silent predicate claims the target; the client marks them read when the
// target's page is visibly open.
func (s *Service) Add(targetID string) {
	info := TargetInfo{}
	if s.resolver != nil {
		info = s.resolver(targetID)
	}
	s.AddResolved(targetID, info)
}

// AddOnce is Add for news that may be rung for a second time: a process that
// died right behind the ring left nothing that says it rang, so the next one
// rings again. key names the news, the id of the message it is about, and
// news an entry already carries the key of has rung: nothing is written and
// nobody hears it twice.
func (s *Service) AddOnce(targetID, key string) {
	info := TargetInfo{}
	if s.resolver != nil {
		info = s.resolver(targetID)
	}
	s.add(targetID, info, key)
}

// AddResolved is Add for news whose words exist only in the moment it
// happens, a failed run nothing keeps for a resolver to look up.
func (s *Service) AddResolved(targetID string, info TargetInfo) {
	s.add(targetID, info, "")
}

// AddResolvedOnce is AddResolved for such news that may be rung for a second
// time, under key like AddOnce.
func (s *Service) AddResolvedOnce(targetID string, info TargetInfo, key string) {
	s.add(targetID, info, key)
}

func (s *Service) add(targetID string, info TargetInfo, key string) {
	name := info.Name
	if name == "" {
		name = shortID(targetID)
	}
	url := info.URL
	if url == "" {
		url = "/coders/" + targetID
	}
	silent := s.silent != nil && s.silent(targetID)
	n := Notification{
		ID:         statefile.NewID(),
		TargetID:   targetID,
		TargetName: name,
		Title:      info.Title,
		Detail:     info.Detail,
		Project:    info.Project,
		URL:        url,
		CreatedAt:  s.now().UTC(),
		Read:       silent,
		Silent:     silent,
		Failed:     info.Failed,
		Key:        key,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.load()
	if key != "" && slices.ContainsFunc(list, func(existing Notification) bool { return existing.Key == key }) {
		return
	}
	if !silent && !info.Urgent {
		for _, existing := range list {
			if !existing.Read && existing.TargetID == targetID && s.now().UTC().Sub(existing.CreatedAt) < dedupeWindow && (existing.Failed || !info.Failed) {
				return
			}
		}
	}
	kept := list[:0]
	for _, existing := range list {
		if silent {
			// A silent entry is history and nothing else, so it leaves the
			// lines a person still has to read alone and replaces only the
			// target's previous silent one. Without that a steered coder that
			// reports ten times would write ten read lines and push real
			// history off the end of the list.
			if existing.Silent && existing.TargetID == targetID {
				continue
			}
		} else if !existing.Read && existing.TargetID == targetID {
			continue
		}
		kept = append(kept, existing)
	}
	list = append([]Notification{n}, kept...)
	if len(list) > maxStored {
		list = list[:maxStored]
	}
	s.save(list)
	ev := Event{Unread: countUnread(list), Targets: unreadIDs(list)}
	if !silent {
		// Added is the toast trigger on the client and what the push channels
		// deliver on, so the silent entry carries none: it only joins the list.
		ev.Added = &n
	}
	s.publishLocked(ev)
}

// List returns the stored notifications, newest first, capped at limit
// (0 means all).
func (s *Service) List(limit int) []Notification {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.load()
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	return list
}

// UnreadCount returns how many stored notifications are unread.
func (s *Service) UnreadCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return countUnread(s.load())
}

// UnreadTargets returns the ids of every target with an unread
// notification, so lists can mark targets that have news.
func (s *Service) UnreadTargets() map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]bool{}
	for _, n := range s.load() {
		if !n.Read {
			out[n.TargetID] = true
		}
	}
	return out
}

// UnreadFailed returns the ids of every target whose unread notification
// reports a failure, so a mark of the target can wear red while it is unread.
func (s *Service) UnreadFailed() map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]bool{}
	for _, n := range s.load() {
		if !n.Read && n.Failed {
			out[n.TargetID] = true
		}
	}
	return out
}

// MarkRead marks one notification read and reports the new unread count.
func (s *Service) MarkRead(id string) int {
	return s.mark(func(n *Notification) bool { return n.ID == id })
}

// MarkAllRead marks every notification read.
func (s *Service) MarkAllRead() int {
	return s.mark(func(n *Notification) bool { return true })
}

// MarkTargetRead marks every notification of one target read. Called when
// the target's attach page is opened, so seen targets clear themselves.
func (s *Service) MarkTargetRead(targetID string) int {
	return s.mark(func(n *Notification) bool { return n.TargetID == targetID })
}

// PruneTargets drops the stored notifications whose target alive does not
// answer for. The startup terminal restore calls it with everything that
// still resolves: the live and resumable terminals, the backup target, the
// docker and git prompt targets of every project that still exists, and the
// assistants that are not deleted. What it does not answer for would link
// nowhere forever, a dead terminal's entry and a deleted project's compose
// run alike. An entry that stays keeps its read state. Returns how many
// entries were removed.
func (s *Service) PruneTargets(alive func(targetID string) bool) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.load()
	kept := list[:0]
	for _, n := range list {
		if alive(n.TargetID) {
			kept = append(kept, n)
		}
	}
	removed := len(list) - len(kept)
	if removed > 0 {
		s.save(kept)
		s.publishLocked(Event{Unread: countUnread(kept), Targets: unreadIDs(kept)})
	}
	return removed
}

func (s *Service) mark(match func(*Notification) bool) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.load()
	changed := false
	for i := range list {
		if !list[i].Read && match(&list[i]) {
			list[i].Read = true
			changed = true
		}
	}
	unread := countUnread(list)
	if changed {
		s.save(list)
		s.publishLocked(Event{Unread: unread, Targets: unreadIDs(list)})
	}
	return unread
}

// UnreadEvent returns the current unread state as a fan-out event, used as
// the initial SSE payload.
func (s *Service) UnreadEvent() Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.load()
	return Event{Unread: countUnread(list), Targets: unreadIDs(list)}
}

// Subscribe registers a fan-out channel. The returned cancel func must be
// called when the subscriber goes away.
func (s *Service) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 16)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	cancel := func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}
	return ch, cancel
}

func (s *Service) publishLocked(ev Event) {
	for ch := range s.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (s *Service) load() []Notification {
	var list []Notification
	statefile.Load(s.path, &list)
	return list
}

func (s *Service) save(list []Notification) {
	statefile.Save(s.path, 0o644, list)
}

func countUnread(list []Notification) int {
	unread := 0
	for _, n := range list {
		if !n.Read {
			unread++
		}
	}
	return unread
}

func unreadIDs(list []Notification) []string {
	ids := make([]string, 0, len(list))
	for _, n := range list {
		if !n.Read {
			ids = append(ids, n.TargetID)
		}
	}
	return ids
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
