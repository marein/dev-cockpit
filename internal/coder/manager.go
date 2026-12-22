package coder

import (
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/ollama"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/terminal"
	"github.com/marein/dev-cockpit/internal/tmux"
)

// ErrNotRunning marks lookups for identifiers without a live coder session.
var ErrNotRunning = errors.New("No active coder")

// Coder panes are marked with tmux user options, mirroring the shell options in
// shells.go, so one list-panes call attributes every pane without a process
// scan. The display name and directory are launch-time values; for panes with a
// store record the store stays the source of truth (it also carries renames).
// The launch moment is a time of its own, see tmux.Pane.StartTime.
const (
	coderOption     = "@dc_coder"
	coderNameOption = "@dc_coder_name"
	coderDirOption  = "@dc_coder_dir"
	coderAtOption   = "@dc_coder_at"
	coderIDsOption  = "@dc_coder_ids"
)

// Manager orchestrates the session lifecycle.
type Manager struct {
	cfg       config.Config
	tmux      *tmux.Client
	coder     Coder
	projects  *project.Repository
	snapshots *snapshotCache
	streams   *terminal.Hub
	// hidden reports provider sessions that belong to another surface and
	// must not appear as coder sessions. Chats set it: a chat drives a real
	// provider session, and without the filter every chat would also show up
	// as a ghost resumable coder in the lists built from this manager.
	hidden func(sessionID string) bool
	// screenGap is the distance between the two reads the activity fallback
	// takes of a terminal, see activity.go. A field, so a test does not have to
	// wait it out.
	screenGap time.Duration
	// now and sleep are the prompt gate's clock, fields so a test does not
	// have to wait the gate out.
	now   func() time.Time
	sleep func(time.Duration)
	// modelDefaults reads the coder's stored defaults, of which a start takes
	// the start default. Read on every start, so a change applies to the
	// next session; nil, which a test manager has, means none is stored.
	modelDefaults func() assistant.ModelDefaults
	// agent is the environment that points a session at the coders' socket
	// of the cockpit's ssh agent, nil where the cockpit serves none.
	agent map[string]string
	// naming holds the panes whose late session is being named right now,
	// see nameLateSessions.
	naming sync.Map
	// changed tells the session watch that the set of sessions may have
	// moved, see RunSessionWatch.
	changed chan struct{}
	// moved and moves are the announcement of a session that took its
	// record's id while its pane stayed, see OnMoved.
	moved   func(from, to string)
	movesMu sync.Mutex
	moves   map[string]string
}

// NewManager wires up a coder Manager with its dependencies.
func NewManager(
	cfg config.Config,
	t *tmux.Client,
	p Coder,
	projects *project.Repository,
) *Manager {
	return &Manager{
		cfg:       cfg,
		tmux:      t,
		coder:     p,
		projects:  projects,
		snapshots: &snapshotCache{ttl: cfg.SnapshotCacheTTL},
		streams:   terminal.NewHub(cfg),
		screenGap: screenSettleGap,
		now:       time.Now,
		sleep:     time.Sleep,
		changed:   make(chan struct{}, 1),
	}
}

// SetHidden installs the session visibility filter. It must be set before the
// first snapshot, and the predicate must never call back into this manager.
func (s *Manager) SetHidden(hidden func(sessionID string) bool) {
	s.hidden = hidden
	s.Invalidate()
}

// SetModelDefaults installs the reading of the coder's stored model defaults,
// see Start.
func (s *Manager) SetModelDefaults(defaults func() assistant.ModelDefaults) {
	s.modelDefaults = defaults
}

// SetAgent hands every session started from now on the coders' socket of the
// cockpit's ssh agent. It is set at wiring time, before the first start.
func (s *Manager) SetAgent(env map[string]string) {
	s.agent = env
}

// visibleSessions is the stored session list with the hidden ones removed.
// Every list the UI builds goes through it, and nothing gets past it: a hidden
// session is an assistant's or a check's, and neither is a coder.
func (s *Manager) visibleSessions() []Session {
	all := s.coder.SessionRepository().List()
	if s.hidden == nil {
		return all
	}
	out := make([]Session, 0, len(all))
	for _, session := range all {
		if s.hidden(session.SessionID) {
			continue
		}
		out = append(out, session)
	}
	return out
}

// Snapshot returns the cached view of running/resumable sessions, recomputing
// it after the TTL or an Invalidate.
func (s *Manager) Snapshot() Snapshot {
	snap, gen, ok := s.snapshots.get()
	if ok {
		return snap
	}
	snap = s.compute()
	s.snapshots.putIf(snap, gen)
	return snap
}

// FreshSnapshot recomputes the session view right now, bypassing the cache so
// a caller checking a session whose record just appeared or moved never reads
// a stale snapshot.
func (s *Manager) FreshSnapshot() Snapshot {
	gen := s.snapshots.advance()
	snap := s.compute()
	s.snapshots.putIf(snap, gen)
	return snap
}

// Coder returns the coder definition this manager serves.
func (s *Manager) Coder() Coder { return s.coder }

// ID returns the coder id.
func (s *Manager) ID() string { return s.coder.ID() }

// Invalidate flushes the snapshot cache.
func (s *Manager) Invalidate() {
	s.snapshots.invalidate()
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

// StopIdleStreams clears inherited tmux pipes left by a previous process.
func (s *Manager) StopIdleStreams() error {
	s.Invalidate()
	var errs []error
	for _, r := range s.Snapshot().Running {
		if err := s.tmux.StopPipe(r.TmuxSession); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Manager) compute() Snapshot {
	panes, _ := s.tmux.ListPanes()
	resumable := s.visibleSessions()
	running, inactive := scanRunning(panes, resumable, s.coder)
	s.nameLateSessions(panes, running)
	s.carry(s.announceMoves(running), resumable)
	return Snapshot{Running: running, Inactive: inactive, Resumable: resumable}
}

// ResolveRunning validates the identifier and returns the running coder it
// names, also under an address the coder had before, see Addressed. It is
// the lookup of everything that reaches the coder's terminal.
func (s *Manager) ResolveRunning(rawID string) (Running, error) {
	return s.resolveRunning(rawID, addressed)
}

// ResolveRunningSession is ResolveRunning for an action on a session, a stop,
// a rename, a delete or its files: an address that names a stored session of
// its own is that session, never the coder that once carried it, see KeyedAs.
func (s *Manager) ResolveRunningSession(rawID string) (Running, error) {
	return s.resolveRunning(rawID, keyed)
}

func (s *Manager) resolveRunning(rawID string, address func(Snapshot, string) (Running, bool)) (Running, error) {
	id, err := terminal.ValidateIdentifier(rawID)
	if err != nil {
		return Running{}, err
	}
	snap := s.Snapshot()
	for _, r := range snap.Running {
		if r.Identifier == id {
			return r, nil
		}
	}
	if r, ok := address(snap, id); ok {
		return r, nil
	}
	// Distinguish "no tmux session" from "tmux session is not a coder session".
	// A coder's pane whose process left the session it is named after is a
	// coder all the same, that session just does not run.
	for _, p := range s.listPanesBestEffort() {
		if p.Name == id && p.Coder == "" {
			return Running{}, errors.New("Refusing to interact with a tmux session that is not associated with a coder.")
		}
	}
	return Running{}, fmt.Errorf(`%w with identifier "%s" was found.`, ErrNotRunning, id)
}

// Resolve reports whether a coder session with the given identifier is live.
func (s *Manager) Resolve(rawID string) error {
	_, err := s.ResolveRunning(rawID)
	return err
}

// ResolveResumable looks up a stored session by id.
func (s *Manager) ResolveResumable(rawID string) (Session, error) {
	id := strings.TrimSpace(rawID)
	if id == "" {
		return Session{}, errors.New("Coder identifier is required.")
	}
	for _, r := range s.visibleSessions() {
		if r.SessionID == id {
			return r, nil
		}
	}
	return Session{}, fmt.Errorf(`No inactive coder "%s" was found.`, id)
}

// StartResult is returned by Start.
type StartResult struct {
	Identifier string
	Name       string
	Workdir    string
	AgentID    string
	// Model is the model the session was started on, empty for the CLI's own
	// default, the way AgentID says which agent it came up with, and Effort
	// the level beside it.
	Model  string
	Effort string
}

// Start creates a new coder session. The name is optional: without one the CLI
// gets no name flag, and what the session is called is read back from it, its
// first prompt as a rule. Until there is a prompt DisplayName's fallback
// stands in. The model and the effort are optional the same way, and they are
// checked first, before anything exists: a name no CLI takes and a level the
// coder does not offer are refused with the shared rules' own sentences,
// never started and left to fail in the pane, and so is a level the model
// does not take by the coder's own rule, and any level where the terminal
// takes none (CheckStartEffortFor).
func (s *Manager) Start(rawName, rawProject, rawAgent string, opts StartOptions) (StartResult, error) {
	name := strings.TrimSpace(rawName)
	model, err := assistant.CleanModel(opts.Model)
	if err != nil {
		return StartResult{}, err
	}
	effort, err := assistant.CleanEffort(opts.Effort)
	if err != nil {
		return StartResult{}, err
	}
	// The pick stands above the stored start default, and the default above
	// the CLI's own, which an empty pick leaves the choice to. The start
	// effort goes with the start model: a session started on a model of its
	// own runs at its own effort or at the CLI's, never at a level picked for
	// another model, see assistant.EffortOrigin.
	defaultEffort := false
	if s.modelDefaults != nil && model == "" {
		defaults := s.modelDefaults()
		model = defaults.Start
		if effort == "" && defaults.StartEffort != "" {
			effort, defaultEffort = defaults.StartEffort, true
		}
	}
	if err := CheckStartEffortFor(s.coder, model, effort); err != nil {
		if defaultEffort {
			return StartResult{}, fmt.Errorf("%s Change the start effort under Settings, Coder, Models.", err.Error())
		}
		return StartResult{}, err
	}
	if err := LauncherFor(s.coder).CheckModel(model); err != nil {
		return StartResult{}, err
	}
	workdir, err := s.projects.ValidatePath(rawProject)
	if err != nil {
		return StartResult{}, err
	}
	agentID, err := s.coder.AgentRepository().ValidateSelected(rawAgent)
	if err != nil {
		return StartResult{}, err
	}
	var before []Session
	if !s.coder.SessionRuntime().UsesProvidedSessionID() {
		before = s.sessionCandidates()
	}
	sessionKey, err := terminal.NewKey()
	if err != nil {
		return StartResult{}, err
	}
	for _, p := range s.listPanesBestEffort() {
		if p.Name == sessionKey {
			return StartResult{}, fmt.Errorf(`Coder "%s" already exists.`, sessionKey)
		}
	}
	start := SessionStart{
		SessionID:         sessionKey,
		Name:              name,
		Workdir:           workdir,
		AgentID:           agentID,
		AutomaticApproval: opts.AutomaticApproval,
		Task:              strings.TrimSpace(opts.Task),
		Model:             model,
		Effort:            effort,
	}
	shellCmd := s.coder.SessionRuntime().StartCommand(start)
	s.trustWorkdir(workdir)
	env := terminal.WithAgent(s.coder.SessionRuntime().Env(), s.agent)
	launched := time.Now()
	if err := s.tmux.NewSession(sessionKey, workdir, shellCmd, env); err != nil {
		return StartResult{}, err
	}
	if starter, ok := s.coder.SessionRuntime().(SessionStarter); ok {
		starter.SessionStarted(start)
	}
	if err := s.configureTerminal(sessionKey); err != nil {
		return StartResult{}, err
	}
	if err := s.tagCoderPane(sessionKey, name, workdir, launched); err != nil {
		return StartResult{}, err
	}
	// The pane is a coder's from here on, so it is announced before the wait
	// for its record below: a short task is over while that wait still runs.
	s.Invalidate()
	identifier := sessionKey
	_, late := s.coder.SessionRepository().(LateSessionRecords)
	if !s.coder.SessionRuntime().UsesProvidedSessionID() && !(late && start.Task == "") {
		identifier = s.promoteSessionKey(sessionKey, launched, before, workdir, name)
	}
	if identifier != sessionKey {
		s.nameSession(identifier, name)
	}
	s.Invalidate()
	return StartResult{Identifier: identifier, Name: name, Workdir: workdir, AgentID: agentID, Model: model, Effort: effort}, nil
}

// Resume brings a stored session back to life.
func (s *Manager) Resume(rawID string) (Session, error) {
	stored, err := s.ResolveResumable(rawID)
	if err != nil {
		return Session{}, err
	}
	return s.resume(stored, true)
}

func (s *Manager) ResumeUnchecked(rawID string) (Session, error) {
	stored, err := s.ResolveResumable(rawID)
	if err != nil {
		return Session{}, err
	}
	return s.resume(stored, false)
}

func (s *Manager) resume(stored Session, checked bool) (Session, error) {
	if _, err := terminal.ValidateIdentifier(stored.SessionID); err != nil {
		return Session{}, fmt.Errorf(`Coder "%s" cannot be resumed: its identifier is not usable as a tmux session name.`, stored.SessionID)
	}
	if checked {
		launcher := LauncherFor(s.coder)
		if err := launcher.CheckModel(launcher.SessionModel(stored.SessionID)); err != nil {
			return Session{}, err
		}
	}
	for _, r := range s.Snapshot().Running {
		if r.Identifier == stored.SessionID {
			return Session{}, fmt.Errorf(`Coder "%s" already exists.`, stored.SessionID)
		}
	}
	pane, err := s.resumePane(stored.SessionID)
	if err != nil {
		return Session{}, err
	}
	cmd := s.coder.SessionRuntime().ResumeCommand(stored.SessionID, stored.CWD, true)
	s.trustWorkdir(stored.CWD)
	env := terminal.WithAgent(s.coder.SessionRuntime().Env(), s.agent)
	launched := time.Now()
	if err := s.tmux.NewSession(pane, stored.CWD, cmd, env); err != nil {
		return Session{}, err
	}
	if err := s.configureTerminal(pane); err != nil {
		return Session{}, err
	}
	if pane != stored.SessionID {
		if err := s.tmux.SetOption(pane, coderIDsOption, stored.SessionID); err != nil {
			return Session{}, err
		}
	}
	if err := s.tagCoderPane(pane, stored.Name, stored.CWD, launched); err != nil {
		return Session{}, err
	}
	s.Invalidate()
	return stored, nil
}

// DeleteResumable removes the stored session directory.
func (s *Manager) DeleteResumable(rawID string) (Session, error) {
	stored, err := s.ResolveResumable(rawID)
	if err != nil {
		return Session{}, err
	}
	for _, r := range s.Snapshot().Running {
		if r.Identifier == stored.SessionID {
			return Session{}, fmt.Errorf(`Cannot delete inactive coder "%s" while it is active.`, stored.Name)
		}
	}
	if err := s.coder.SessionRepository().DeleteSession(stored.SessionID); err != nil {
		return Session{}, err
	}
	s.Invalidate()
	return stored, nil
}

// Stop kills the running tmux session and closes its control client.
func (s *Manager) Stop(rawID string) (string, error) {
	r, err := s.ResolveRunningSession(rawID)
	if err != nil {
		return "", err
	}
	if err := s.tmux.Kill(r.TmuxSession); err != nil {
		return "", err
	}
	s.streams.Clear(r.TmuxSession)
	s.Invalidate()
	return r.Name, nil
}

// AttachStream opens the control client and returns the initial snapshot.
func (s *Manager) AttachStream(rawID, rawCols, rawRows string) (terminal.Attachment, error) {
	r, err := s.ResolveRunning(rawID)
	if err != nil {
		return terminal.Attachment{}, err
	}
	return s.streams.Attach(r.TmuxSession, rawCols, rawRows)
}

// WatchStream opens a view on a running coder that only reads, for a guest of
// a shared project: it leaves the pane's size and the owner's browsers alone.
func (s *Manager) WatchStream(rawID string) (*terminal.View, terminal.Attachment, error) {
	r, err := s.ResolveRunning(rawID)
	if err != nil {
		return nil, terminal.Attachment{}, err
	}
	return s.streams.Watch(r.TmuxSession)
}

// RefreshStream returns a new snapshot when another browser reset this stream.
func (s *Manager) RefreshStream(name string, generation int64) (terminal.Attachment, bool) {
	return s.streams.Refresh(name, generation)
}

// DetachStream releases one browser stream and closes the control client after
// the last one.
func (s *Manager) DetachStream(name string) { s.streams.Detach(name) }

// StreamDelta returns buffered output after offset. reset is true when the
// caller fell out of the ring and must re-snapshot.
func (s *Manager) StreamDelta(name string, offset int64) ([]byte, int64, bool) {
	return s.streams.Delta(name, offset)
}

// StreamUpdated returns a channel closed on the next output or exit, plus
// whether the stream is still live.
func (s *Manager) StreamUpdated(name string) (<-chan struct{}, bool) {
	return s.streams.Updated(name)
}

// StreamModes reads the pane's current terminal modes, so a stream can tell the
// browser when a program switched into or out of its full screen UI.
func (s *Manager) StreamModes(name string) (tmux.PaneModes, bool) {
	return s.streams.Modes(name)
}

// StreamExited reports whether the underlying control client has ended.
func (s *Manager) StreamExited(name string) bool {
	return s.streams.Exited(name)
}

// Resnapshot recaptures the screen for a stream that fell out of the ring.
func (s *Manager) Resnapshot(name string) (terminal.Attachment, bool) {
	return s.streams.Resnapshot(name)
}

// Send dispatches a batch of user inputs to a session, in order. It resolves
// the target once and stops at the first failing item. A prompt into a freshly
// started session waits at the gate first, see gatePrompt; keys and raw input
// stay immediate, a dialog answer must not lag behind the dialog.
func (s *Manager) Send(rawID string, items []terminal.Input) error {
	target, sink, err := s.resolveInput(rawID)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Prompt != "" {
			s.gatePrompt(sink, target, rawID)
		}
		if err := terminal.SendInput(sink, s.coder.ControlMapper(), target, item); err != nil {
			return err
		}
	}
	return nil
}

// The measured loss window after a session start (send-timing-report.md, 2026-07-27):
// a prompt is a paste plus a separately sent Enter, the paste always lands in
// the coder's input box, but the TUI binds its input handler some time after it
// comes up, and until then the Enter is dropped. The prompt then sits fully
// typed but unsubmitted, indefinitely. tmux 3.4 exposes no signal for the
// handler being bound: the TUI on the alternate screen is necessary but not
// sufficient, a send at the flip instant still lost the Enter, so a settle
// margin follows the first sighting. At 1s after start everything arrived in
// the measurement; the window and the margin are generous because the boundary
// moves with host load.
const (
	// promptGateWindow is how young a session has to be for the gate to run at
	// all. Prompts into anything older cost nothing.
	promptGateWindow = 5 * time.Second
	// promptGateSettle is the margin between the TUI first being seen on the
	// alternate screen and the send.
	promptGateSettle = time.Second
	promptGatePoll   = 50 * time.Millisecond
	// promptGateMax bounds the whole wait. A pane that never shows the coder's
	// TUI (the CLI crashed at startup) is sent to anyway, exactly as before the
	// gate existed. It stays under the 10s the CLI gives the whole input
	// request (internal/cli/act.go), so even that case answers instead of
	// timing out.
	promptGateMax = 8 * time.Second
)

// gatePrompt holds a prompt back while its session is too young to submit it.
// Best effort on purpose: a session this cannot resolve, or a transport that
// cannot report the pane's foreground, is sent to exactly as before.
func (s *Manager) gatePrompt(sink terminal.Target, target, rawID string) {
	fr, ok := sink.(terminal.ForegroundReporter)
	if !ok {
		return
	}
	r, err := s.ResolveRunning(rawID)
	if err != nil || r.StartedAt.IsZero() {
		return
	}
	awaitPromptReady(r.StartedAt, s.coder.ID(), func() (tmux.PaneForeground, bool) {
		fg, err := fr.PaneForeground(target)
		return fg, err == nil
	}, s.now, s.sleep)
}

// awaitPromptReady is the gate itself, its clock injected so a test does not
// wait it out. Ready is the coder's TUI running on the alternate screen plus
// the settle margin behind it.
func awaitPromptReady(started time.Time, coderID string, foreground func() (tmux.PaneForeground, bool), now func() time.Time, sleep func(time.Duration)) {
	if now().Sub(started) >= promptGateWindow {
		return
	}
	deadline := now().Add(promptGateMax)
	for {
		if fg, ok := foreground(); ok && fg.AltScreen && (fg.Command == coderID || fg.Command == ollama.Executable) {
			sleep(promptGateSettle)
			return
		}
		if !now().Before(deadline) {
			return
		}
		sleep(promptGatePoll)
	}
}

// resolveInput resolves the tmux target and the cheapest transport for input.
// While a browser stream is attached (the normal case when typing) keystrokes
// go over its persistent control connection, so the per-key path forks nothing
// and never runs the process-table snapshot. With no stream attached it falls
// back to the forking CLI, verifying liveness via the (cached) snapshot exactly
// as before.
func (s *Manager) resolveInput(rawID string) (string, terminal.Target, error) {
	id, err := terminal.ValidateIdentifier(rawID)
	if err != nil {
		return "", nil, err
	}
	pane := s.paneOf(id)
	if ctl := s.streams.Control(pane); ctl != nil {
		return pane, terminal.ControlInput{Ctl: ctl, CLI: s.tmux, Gone: ErrNotRunning}, nil
	}
	r, err := s.ResolveRunning(id)
	if err != nil {
		return "", nil, err
	}
	if ctl := s.streams.Control(r.TmuxSession); ctl != nil {
		return r.TmuxSession, terminal.ControlInput{Ctl: ctl, CLI: s.tmux, Gone: ErrNotRunning}, nil
	}
	return r.TmuxSession, s.tmux, nil
}

// OwnsStream reports whether this service has a live browser stream for the
// identifier, letting callers route input without a process-table scan.
func (s *Manager) OwnsStream(rawID string) bool {
	id, err := terminal.ValidateIdentifier(rawID)
	if err != nil {
		return false
	}
	return s.streams.Control(s.paneOf(id)) != nil
}

// Resize sets the tmux window size.
func (s *Manager) Resize(rawID, rawCols, rawRows string) error {
	r, err := s.ResolveRunning(rawID)
	if err != nil {
		return err
	}
	cols, rows, err := terminal.ValidateDimensions(s.cfg, rawCols, rawRows)
	if err != nil {
		return err
	}
	return s.streams.Resize(r.TmuxSession, cols, rows)
}

// --- helpers ---

// trustWorkdir marks the directory a session is about to start in as trusted
// in the coder CLI's own configuration, before the session exists. A CLI that
// asks about an unknown folder asks before it reads the task out of its argv,
// so the coder would sit on a dialog while the caller was told it is working.
//
// Best effort on purpose: a coder that comes up on the dialog is still a coder,
// a project that cannot be opened because its CLI's config is unreadable is
// not. The reason is logged, the session starts either way.
func (s *Manager) trustWorkdir(workdir string) {
	truster, ok := s.coder.SessionRuntime().(WorkdirTruster)
	if !ok {
		return
	}
	if err := truster.TrustWorkdir(workdir); err != nil {
		log.Printf("coder %s: %s was not marked as trusted, the session may come up on the trust dialog: %v",
			s.coder.ID(), workdir, err)
	}
}

func (s *Manager) configureTerminal(name string) error {
	// Enable tmux's mouse option so coder TUIs that probe it at startup (claude)
	// don't nag the user to "scroll with PgUp/PgDn" — the browser already
	// forwards real wheel input. Cosmetic and best-effort; the option is
	// otherwise inert in our control-mode setup (input goes via send-keys).
	_ = s.tmux.SetOption(name, "mouse", "on")
	return s.tmux.SetHistoryLimit(name, s.cfg.TerminalHistoryLimit)
}

// tagCoderPane marks a freshly created tmux session as a pane of this coder so
// the snapshot can attribute it from list-panes alone. launched is taken
// before the session exists, after the life it may resume has ended, so it
// stands between the words of both. It is set first: a pane read as a coder's
// already carries it.
func (s *Manager) tagCoderPane(name, displayName, workdir string, launched time.Time) error {
	if err := s.tmux.SetOption(name, coderAtOption, strconv.FormatInt(launched.UnixMilli(), 10)); err != nil {
		return err
	}
	if err := s.tmux.SetOption(name, coderOption, s.coder.ID()); err != nil {
		return err
	}
	if err := s.tmux.SetOption(name, coderNameOption, displayName); err != nil {
		return err
	}
	return s.tmux.SetOption(name, coderDirOption, workdir)
}

// sessionCandidates is the store view a promote works on, see
// SessionCandidates. Both sides of the comparison read the same view, so a
// record the lists hide cannot look new just because the promote started
// seeing it.
func (s *Manager) sessionCandidates() []Session {
	if candidates, ok := s.coder.SessionRepository().(SessionCandidates); ok {
		return candidates.CandidateSessions()
	}
	return s.coder.SessionRepository().List()
}

func (s *Manager) promoteSessionKey(tempKey string, launched time.Time, before []Session, workdir, displayName string) string {
	// A CLI that cannot carry the cockpit's name into its session record
	// (coder.SessionNaming answering false) never produces a name match, so
	// its fresh session is the one that appeared in the working directory
	// after the start. The other guards stay: it must be new, it must be in
	// this project, and the window is short.
	named := true
	if naming, ok := s.coder.SessionRuntime().(SessionNaming); ok {
		named = naming.NamesSessions()
	}
	// A session started without a name is the same case: there is no name to
	// match, the CLI writes its own, and waiting for one that was never asked
	// for would burn the whole window.
	if displayName == "" {
		named = false
	}
	beforeIDs := map[string]bool{}
	for _, r := range before {
		beforeIDs[r.SessionID] = true
	}
	late, _ := s.coder.SessionRepository().(LateSessionRecords)
	pid := 0
	if late != nil {
		for _, p := range s.listPanesBestEffort() {
			if p.Name == tempKey {
				pid, _ = strconv.Atoi(p.PID)
			}
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		var target Session
		var found, ambiguous bool
		if late != nil {
			target, found = lateTarget(s.sessionCandidates(), beforeIDs, late, pid)
		} else {
			target, found, ambiguous = promoteTarget(s.sessionCandidates(), beforeIDs, workdir, displayName, named)
		}
		if ambiguous {
			return tempKey
		}
		if found {
			if _, err := terminal.ValidateIdentifier(target.SessionID); err != nil {
				return tempKey
			}
			// The pane was already listed under its key, so a page may hold that address.
			_ = s.tmux.SetOption(tempKey, coderIDsOption, launchOf(tempKey, launched)+" "+tempKey)
			if err := s.tmux.Rename(tempKey, target.SessionID); err == nil {
				return target.SessionID
			}
			_ = s.tmux.SetOption(tempKey, coderIDsOption, "")
			return tempKey
		}
		if time.Now().After(deadline) {
			return tempKey
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// promoteTarget picks the record a promote may rename the pane onto. It
// answers with that record, with nothing (wait, it has not appeared yet), or
// with ambiguous, which is a promote that must not happen.
//
// Ambiguous is the unnamed case alone: there the working directory is the
// whole criterion, so it has to point at one record, and two sessions that
// came up in this project inside the same window are a guess this does not
// make. The pane then keeps the key the cockpit minted, which is where it
// stood before. A named start still takes the first record carrying its name,
// as it always did.
func promoteTarget(candidates []Session, seen map[string]bool, workdir, displayName string, named bool) (Session, bool, bool) {
	var target Session
	found := false
	for _, r := range candidates {
		if seen[r.SessionID] || r.CWD != workdir {
			continue
		}
		if named {
			if strings.TrimSpace(r.Name) != displayName {
				continue
			}
			return r, true, false
		}
		if found {
			return Session{}, false, true
		}
		target, found = r, true
	}
	return target, found, false
}
