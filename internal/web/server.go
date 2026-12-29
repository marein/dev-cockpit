package web

import (
	"context"
	"embed"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-contrib/gzip"
	ginsessions "github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/activity"
	"github.com/marein/dev-cockpit/internal/approval"
	"github.com/marein/dev-cockpit/internal/askpass"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/backup"
	"github.com/marein/dev-cockpit/internal/browserextension"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/cost"
	"github.com/marein/dev-cockpit/internal/cost/price"
	"github.com/marein/dev-cockpit/internal/docker"
	"github.com/marein/dev-cockpit/internal/editorintelligence"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/forge"
	"github.com/marein/dev-cockpit/internal/hostinfo"
	"github.com/marein/dev-cockpit/internal/linecomment"
	"github.com/marein/dev-cockpit/internal/notify"
	"github.com/marein/dev-cockpit/internal/ollama"
	"github.com/marein/dev-cockpit/internal/pluginhost"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/push"
	"github.com/marein/dev-cockpit/internal/recent"
	"github.com/marein/dev-cockpit/internal/restore"
	"github.com/marein/dev-cockpit/internal/settings"
	"github.com/marein/dev-cockpit/internal/setup"
	"github.com/marein/dev-cockpit/internal/share"
	"github.com/marein/dev-cockpit/internal/shell"
	"github.com/marein/dev-cockpit/internal/slack"
	"github.com/marein/dev-cockpit/internal/sshagent"
	"github.com/marein/dev-cockpit/internal/telegram"
	"github.com/marein/dev-cockpit/internal/trust"
	"github.com/marein/dev-cockpit/internal/update"
	"github.com/marein/dev-cockpit/internal/voice"
	"github.com/marein/dev-cockpit/internal/web/render"
)

//go:embed static
var staticAssets embed.FS

// recentEntries is how many names the two area stores below keep. More than
// one, so a deleted project or a stopped terminal still has a predecessor the
// entry can open instead; few enough that the file stays a hint of where
// somebody was and never a history of everything they touched.
const recentEntries = 5

// Server wires HTTP handling against the domain services.
type Server struct {
	cfg    config.Config
	coders []*coder.Manager
	// unusable is why an installed coder is not served, by its id.
	unusable map[string]string
	shells   *shell.Shells
	// assistants drives the cockpit's own assistants, workspace owns the
	// directory and the memory they share.
	assistants *assistant.Service
	workspace  *assistant.Workspace
	templates  *assistant.MessageTemplates
	// watcher owns the steered jobs: what an assistant keeps an eye on and
	// what wakes it.
	watcher  *assistant.Watcher
	projects *project.Repository
	// quickOpen keeps one file path index per project so the quick open palette
	// can reach every file without walking the tree on every keystroke.
	quickOpen *filesystem.QuickOpenCache
	notifier  *notify.Service
	// activity holds which sessions are being worked in right now, the
	// signal behind the working mark on the terminal icons.
	activity     *activity.Tracker
	bus          *eventbus.Bus
	settings     *settings.Store
	ollama       *ollama.Client
	pusher       *push.Service
	restorer     *restore.Service
	version      string
	updater      *update.Updater
	backups      *backup.Service
	costs        *cost.Service
	prices       *price.Book
	assets       staticAssetManifest
	loginLimiter rateLimiter
	termTheme    terminalTheme
	// gitWatchers keeps the editor's per-project git poller alive only while a
	// client says it is watching.
	gitWatchers *gitWatchers
	// fileWatchers keeps the editor's per-project file tick alive only while a
	// client says it is watching, and holds the union of what those clients
	// have on the screen.
	fileWatchers   *fileWatchers
	workspaceFiles *workspaceFiles
	// gitWrites serializes the editor's git writes per working copy. The
	// editor's own lock is one page's, and a working copy has more than one
	// page on it.
	gitWrites *gitWrites
	// commitDrafts is the commit panel's unsent state per project, message and
	// picked paths, so another device takes the panel over where this one left
	// it.
	commitDrafts *commitDrafts
	// searchDrafts is the editor palette's inputs per project, so a search
	// survives a jump into a hit, a reload and the walk from one device to
	// the next.
	searchDrafts *searchDrafts
	trust        *trust.Store
	// lineComments is the editor's line comments per project, one note per
	// file line, so a pass over the code survives a reload and a device
	// switch.
	lineComments *linecomment.Service
	// worktreeFailed rings the news of a new worktree that misses files or
	// whose post script failed.
	worktreeFailed  func(WorktreeFailure)
	worktreeCreates worktreeCreates
	// guestComment rings the news of a note a guest wrote.
	guestComment func(GuestComment)
	guestMessage func(GuestMessage)
	// editorRecent is where the editor was last opened, the projects by name,
	// and terminalRecent the terminals last looked at, by id. They are what
	// the two area entries of the rail resolve to, so a phone picked up in
	// the evening opens what the desktop was on: server state, no cookie, no
	// browser storage. Both keep a few names, not one, so the entry still
	// lands somewhere sensible when the last one is gone.
	editorRecent   *recent.Store
	terminalRecent *recent.Store

	exampleTerminals  exampleStarts
	exampleAssistants exampleStarts

	// assistantRecent is which assistants were opened last, by id. The area
	// entry does not resolve through it, it opens the list; what reads it is
	// the plus button, which offers the coder the assistant opened last runs
	// on instead of whichever the list happens to return first.
	assistantRecent *recent.Store
	// triggerRecent is which global triggers were opened last, what their
	// area's address resolves through.
	triggerRecent *recent.Store
	// guestFiles is which files each message of a shared assistant's
	// conversation links, so a guest's request of one renders only the
	// messages that moved.
	guestFiles chatFiles
	shownFiles shownFiles
	// askpassBroker and askpassScript are the bridge a user-triggered git
	// action may ask the browser through; nil keeps every prompt failing
	// fast, which is also what the tests run with.
	askpassBroker *askpass.Broker
	askpassScript string
	// sshAgent is the cockpit's ssh agent, nil in the tests. A git action
	// gets the socket of its caller's kind from it, see beginPrompt.
	sshAgent *sshagent.Service
	// gitPromptNoticed is which notification targets of standing askpass
	// questions (questionTarget: a proxied git question's project, an
	// approval's run) have an unread entry right now, guarded by its own
	// mutex because the broker's change hook fires from git's helpers.
	gitPromptNoticedMu sync.Mutex
	gitPromptNoticed   map[string]bool
	// host reads load, memory and disk. It is read from the event stream, so
	// an idle cockpit with no browser on it reads nothing at all.
	host *hostinfo.Cache
	// docker is the one connection to the daemon, its cache feeds the
	// container chips on the projects page and the action handlers.
	docker *docker.Service
	// intel owns the language server connections behind the editor's code
	// navigation.
	intel *editorintelligence.Service
	// voice owns the speech engine containers behind the assistant's talk
	// button and spoken answers.
	voice *voice.Service
	// audioBusy holds the answers being spoken right now, one entry per
	// answer and voice, so concurrent asks share one synthesis instead of
	// paying for two; guarded by audioMu.
	audioMu   sync.Mutex
	audioBusy map[string]*spokenAnswer
	// plugins is the set of compiled and live plugins, asked at every render
	// and route.
	plugins *pluginhost.Set
	// createProject is the one project creation path, shared with the plugin
	// facade; see NewProjectCreator.
	createProject func(ctx context.Context, name string) (string, error)
	// lspWalks caches the per project language detection walk, guarded by
	// lspWalksMu; see lspWalkLanguages.
	lspWalksMu sync.Mutex
	lspWalks   map[string]lspWalkEntry
	// deletes are the project deletions that run past their request, the ones
	// that bring compose stacks down first.
	deletes *projectDeletes
	// approvals are the actions assistants asked for that wait for the
	// user's approval.
	approvals *approval.Service
	// shares are the links a guest opens one project through.
	shares *share.Store
	// htmlKeys open the files beside the pages the editors' previews run.
	htmlKeys htmlKeys
	// browserExtensionTokens open the routes under /api/, never a session.
	browserExtensionTokens  *browserextension.Store
	browserExtensionControl *browserextension.Control
	// setup keeps which setup items are done or hidden and which tips were read.
	setup *setup.Service
	// slack and telegram are the chat bots the owner talks to the assistants
	// through.
	slack    *slack.Service
	telegram *telegram.Service
	// forge answers which forge a project's origin lives on, and
	// forgeHeads where the branches its poller keeps were last pushed.
	forge      *forge.Service
	forgeHeads *forgeHeads
	// forgePublishMu holds one publish of line comments at a time, so a
	// comment two of them name is posted once.
	forgePublishMu sync.Mutex
	handler        http.Handler
}

// localCallKey marks a request that arrived on the local socket, see
// LocalHandler.
type localCallKeyType struct{}

var localCallKey localCallKeyType

// NewServer constructs a Server serving the given coders. bus is the app
// wide event stream; it is built by the caller because the plugins configure
// before this server exists, against the same bus.
func NewServer(cfg config.Config, coders []*coder.Manager, shells *shell.Shells, conversations *assistant.Service, workspace *assistant.Workspace, watcher *assistant.Watcher, projects *project.Repository, notifier *notify.Service, tracker *activity.Tracker, settingsStore *settings.Store, launcher *ollama.Client, pusher *push.Service, restorer *restore.Service, backups *backup.Service, dockerService *docker.Service, intel *editorintelligence.Service, voiceService *voice.Service, plugins *pluginhost.Set, bus *eventbus.Bus, version, updateFeedURL, updateFeedFormat string, devBuild bool) (*Server, error) {
	if len(coders) == 0 {
		return nil, fmt.Errorf("at least one coder is required")
	}
	assets, err := newStaticAssetManifest(plugins.Compiled())
	if err != nil {
		return nil, err
	}
	// An unknown update feed format is a build configuration error and fails
	// the start; only a binary that cannot resolve its own path degrades to a
	// server without self-update.
	feedFormat, err := update.ParseFeedFormat(updateFeedFormat)
	if err != nil {
		return nil, err
	}
	updater, err := update.New(version, updateFeedURL, feedFormat, devBuild)
	if err != nil {
		log.Printf("self-update disabled: %v", err)
		updater = nil
	}
	s := &Server{
		cfg:             cfg,
		coders:          coders,
		shells:          shells,
		assistants:      conversations,
		workspace:       workspace,
		watcher:         watcher,
		projects:        projects,
		createProject:   NewProjectCreator(projects, bus),
		quickOpen:       filesystem.NewQuickOpenCache(),
		notifier:        notifier,
		activity:        tracker,
		bus:             bus,
		settings:        settingsStore,
		ollama:          launcher,
		pusher:          pusher,
		restorer:        restorer,
		version:         version,
		updater:         updater,
		backups:         backups,
		assets:          assets,
		gitWatchers:     newGitWatchers(),
		fileWatchers:    newFileWatchers(),
		workspaceFiles:  newWorkspaceFiles(),
		gitWrites:       newGitWrites(),
		commitDrafts:    newCommitDrafts(cfg.StateDir),
		searchDrafts:    newSearchDrafts(cfg.StateDir),
		trust:           trust.New(cfg.StateDir),
		lineComments:    linecomment.New(cfg.StateDir),
		editorRecent:    recent.NewCapped(filepath.Join(cfg.StateDir, "recent-editor-projects.json"), recentEntries),
		terminalRecent:  recent.NewCapped(filepath.Join(cfg.StateDir, "recent-terminals.json"), recentEntries),
		assistantRecent: recent.NewCapped(filepath.Join(cfg.StateDir, "recent-assistants.json"), recentEntries),
		triggerRecent:   recent.NewCapped(filepath.Join(cfg.StateDir, "recent-triggers.json"), recentEntries),
		host:            hostinfo.NewCache(cfg.ProjectsRoot, hostSampleTTL),
		docker:          dockerService,
		intel:           intel,
		voice:           voiceService,
		plugins:         plugins,
		deletes:         newProjectDeletes(cfg.StateDir),
		shares:          share.NewStore(cfg.StateDir),
		loginLimiter: newLoggingLoginLimiter(
			newLoginLimiter(cfg.LoginRateMaxAttempts, cfg.LoginRateWindow, cfg.LoginRateBlock, time.Now),
			cfg.LoginRateBlock, cfg.LoginRateMaxAttempts,
		),
		browserExtensionTokens:  browserextension.NewStore(cfg.StateDir),
		browserExtensionControl: browserextension.NewControl(),
	}
	s.sweepTrust()
	s.setup = s.newSetup()
	handler, err := s.newHandler()
	if err != nil {
		return nil, err
	}
	s.handler = handler
	if backups != nil {
		backups.SetReviewsChanged(s.publishBackupReviews)
	}
	// A job beginning or ending is ownership changing on a terminal, and the
	// steered mark sits in server rendered fragments. The plain terminals
	// event is what makes every surface pull them, the same way it follows a
	// terminal that starts or stops; the restore snapshot is untouched, no
	// terminal changed.
	watcher.OnStateChange(func(project string) {
		s.bus.Publish(eventbus.Event{Type: "terminals", Data: map[string]string{"project": project}})
	})
	// The marks name the assistant that steers them, so its new title moves
	// them on the same event.
	conversations.OnRetitle(func(id string) {
		for _, job := range watcher.OpenJobs(id) {
			s.bus.Publish(eventbus.Event{Type: "terminals", Data: map[string]string{"project": job.Project}})
		}
	})
	// The docker cache moved: every open projects page pulls its own fresh
	// render, the same way it follows the terminals.
	dockerService.OnChange(func() {
		s.bus.Publish(eventbus.Event{Type: "docker"})
	})
	dockerService.OnComposeDone(s.composeDone)
	// Every write of the links, from a form, a deleted project or assistant,
	// and every expiry moves the list of links an open Settings › Sharing shows
	// and the marks of the shared assistants.
	s.shares.OnChange(func() {
		s.bus.Publish(eventbus.Event{Type: "shares"})
	})
	s.approvals = s.newApprovals(cfg.StateDir)
	// A project's indexing picture moved (a server preparing, announcing
	// progress, dying, closing): every open editor of the project pulls the
	// status itself, the same way it follows the git event. No poll stands
	// behind the indicator.
	intel.OnChange(func(project string) {
		s.bus.Publish(eventbus.Event{Type: "lsp", Data: map[string]string{"project": project}})
	})
	// How long an unused server stays up is a setting, asked before every
	// janitor round, so a save on the LSP tab applies without a restart.
	intel.SetIdleTimeout(s.lspIdleTimeout)
	// How many projects run servers at once is one too, asked on every
	// admission and janitor round.
	intel.SetMaxProjects(s.lspMaxProjects)
	conversations.Events().StoreGlobalPicks(s.assistantDefaultCoderID)
	return s, nil
}

// Handler returns the fully-wired HTTP handler.
func (s *Server) Handler() http.Handler { return s.handler }

// LocalHandler serves the same routes for callers on this machine, over the
// socket in the state directory (see internal/localapi). Reaching that socket is
// the whole credential: it lives in a directory only the owner of this process
// may enter, so a caller that can open it is already allowed to change what the
// cockpit holds. The request is marked here, at the door, and that marker is
// what the session check and the CSRF check read.
func (s *Server) LocalHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), localCallKey, true)))
	})
}

func (s *Server) newHandler() (http.Handler, error) {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.HandleMethodNotAllowed = true
	r.SetHTMLTemplate(render.HTMLTemplate(s.assets.assetPath, s.version, s.assets.digest, s.plugins, s.coderRename))
	if err := r.SetTrustedProxies(s.cfg.TrustedProxies); err != nil {
		return nil, fmt.Errorf("set trusted proxies: %w", err)
	}
	redactStandardLog()
	r.Use(gin.LoggerWithWriter(redactingWriter{gin.DefaultWriter}), gin.CustomRecoveryWithWriter(redactingWriter{gin.DefaultErrorWriter}, s.recoveryHandler))
	// No WithMinLength: gin-contrib/gzip (<= v1.2.6) drops its buffered prefix
	// when a single write of minLength+ bytes arrives while the buffer is still
	// below the threshold, truncating responses whose head is small chunks
	// followed by one large one (e.g. the quicknav fragment with an inline SVG).
	r.Use(gzip.Gzip(gzip.DefaultCompression, gzip.WithCustomShouldCompressFn(shouldGzip)))

	store := cookie.NewStore(s.cfg.AuthCookieKey)
	store.Options(s.sessionCookieOptions(false))
	r.Use(ginsessions.Sessions(s.cfg.AuthSessionCookie, store))
	r.Use(s.sessionCookieOptionsMiddleware())

	r.Use(s.bodyLimit())

	s.registerRoutes(r)
	return r, nil
}

func (s *Server) bodyLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		// The backup import legitimately carries whole host archives (it can
		// hold the complete projects directory), that one authenticated
		// route runs without a request cap.
		if c.Request.Method == http.MethodPost && c.Request.URL.Path == "/settings/backup" {
			c.Next()
			return
		}
		if c.Request.ContentLength > s.cfg.MaxRequestBodySize {
			s.renderError(c, http.StatusRequestEntityTooLarge, "File too large",
				"The upload exceeds the maximum allowed size.")
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, s.cfg.MaxRequestBodySize)
		c.Next()
	}
}

func shouldGzip(c *gin.Context) bool {
	req := c.Request

	if !strings.Contains(req.Header.Get("Accept-Encoding"), "gzip") ||
		strings.Contains(req.Header.Get("Connection"), "Upgrade") ||
		strings.Contains(req.Header.Get("Accept"), "text/event-stream") ||
		strings.HasSuffix(req.URL.Path, "/download") ||
		// Already compressed or byte ranged: the editor's tar.gz would be gzipped
		// a second time, and the raw endpoint serves images, video and audio.
		strings.HasSuffix(req.URL.Path, "/editor/archive") ||
		strings.HasSuffix(req.URL.Path, "/editor/raw") ||
		// The assistant serves images, audio and video from here, byte ranged.
		strings.Contains(req.URL.Path, "/assistants/") && strings.Contains(req.URL.Path, "/media/") {
		return false
	}

	return true
}

func (s *Server) sessionCookieOptionsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		ginsessions.Default(c).Options(s.sessionCookieOptions(requestIsSecure(c)))
		c.Next()
	}
}

func (s *Server) sessionCookieOptions(secure bool) ginsessions.Options {
	return ginsessions.Options{
		Path:     "/",
		MaxAge:   int(s.cfg.AuthSessionLifetime.Seconds()),
		Secure:   secure,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
}

func requestIsSecure(c *gin.Context) bool {
	if c.Request.TLS != nil {
		return true
	}

	proto := c.GetHeader("X-Forwarded-Proto")
	if i := strings.IndexByte(proto, ','); i >= 0 {
		proto = proto[:i]
	}
	// ClientIP only differs from RemoteIP when Gin accepted the forwarding headers from a trusted proxy.
	return strings.EqualFold(strings.TrimSpace(proto), "https") && c.ClientIP() != c.RemoteIP()
}

// SetAskpass wires the bridge a user-triggered git action may ask the
// browser through. Without it every prompt keeps failing fast. The broker's
// change hook becomes the gitprompt event, which is how a parked, answered
// or expired question reaches every open page at once, and it keeps the
// notification center in step, which is how a question reaches somebody with
// no page open at all. The Slack bot hears it too, an approval an assistant
// tied to a Slack thread asks stands there as well.
//
// The boot sweep marks every unread git question entry read first: the
// broker's questions live in memory, so after a restart none stands, and an
// entry a killed process left unread would claim a question forever.
func (s *Server) SetAskpass(broker *askpass.Broker, script string) {
	for target := range s.notifier.UnreadTargets() {
		if notify.IsGitPromptTarget(target) || notify.IsApprovalTarget(target) || notify.IsSSHKeyTarget(target) {
			s.notifier.MarkTargetRead(target)
		}
	}
	s.gitPromptNoticed = map[string]bool{}
	s.askpassBroker = broker
	s.askpassScript = script
	s.approvals.SetBroker(broker)
	// The hook goes on last and reads the broker it was built from, not the
	// field: a question parked between the two lines would have found the field
	// still empty, and the field is written here while the broker's helper
	// goroutines read it, which is a race whether or not it is ever lost.
	broker.OnChange = func() {
		s.publishGitPrompt()
		s.reconcileGitPromptNews(broker)
		s.kickBots()
	}
}

// reconcileGitPromptNews keeps the notification center in step with the
// standing askpass questions: a project whose first question was just parked
// gets an unread entry, a project whose questions are gone gets it read
// again. The tracking is per project like the bridge itself, so ssh asking a
// second time inside one action writes news again only after the first
// question left, which is exactly when the person did not answer it in time.
//
// Only the questions of an external caller count (askpass.Question.External).
// Those were typed in a terminal or by a coding agent, so nobody is looking at
// a page and the question has to leave the app to be seen at all, push
// channels included. A question from the editor's own git surface is the
// opposite case: somebody started it on a page and that page is showing the
// dialog, so news about it would ring for something the person is already
// looking at.
//
// Reading the questions and writing the entries is one step under one lock,
// and that is what makes it right rather than tidy. Two hooks fire at the same
// moment often enough — one for a question that was just parked, one for the
// answer that took it away — and outside the lock the older of the two can
// write its entry after the newer one cleared it. The bell would then claim a
// question that no longer stands, forever, because the map that clears it no
// longer holds the project, and the push channels would carry it to a phone
// two seconds later. Nothing the broker calls takes this lock, and the broker
// calls its hook outside its own locks, so this order has no other side.
//
// An approval question goes the same way under its own target, one per
// approval (questionTarget), so the map holds target ids and not projects.
func (s *Server) reconcileGitPromptNews(broker *askpass.Broker) {
	s.gitPromptNoticedMu.Lock()
	defer s.gitPromptNoticedMu.Unlock()
	standing := map[string]bool{}
	for _, q := range broker.Questions() {
		if target := questionTarget(q); target != "" {
			standing[target] = true
		}
	}
	for target := range standing {
		if !s.gitPromptNoticed[target] {
			s.gitPromptNoticed[target] = true
			s.notifier.Add(target)
		}
	}
	for target := range s.gitPromptNoticed {
		if !standing[target] {
			delete(s.gitPromptNoticed, target)
			s.notifier.MarkTargetRead(target)
		}
	}
}
