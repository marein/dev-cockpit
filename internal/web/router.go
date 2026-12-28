package web

import (
	"bytes"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// coderPagePaths are a coder's scoped pages relative to their base. The
// canonical routes are registered by hand below, method by method; this list
// is what the two redirect families replay, so a page can never move without
// its old links moving with it.
var coderPagePaths = []string{
	"/instructions",
	"/agents", "/agents/new", "/agents/:id", "/agents/:id/edit", "/agents/:id/delete",
	"/skills", "/skills/new", "/skills/:id", "/skills/:id/edit", "/skills/:id/delete",
	"/models", "/models/add", "/models/delete",
}

// apiPathPrefix holds the routes a token opens and no session does, and a
// token opens nothing outside it.
const apiPathPrefix = "/api"

// registerRoutes attaches all HTTP routes to the Gin router.
func (s *Server) registerRoutes(r *gin.Engine) {
	r.NoRoute(s.handleNotFound)
	r.NoMethod(s.handleMethodNotAllowed)
	r.GET("/health", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	s.registerStaticRoutes(r)

	// TODO(v2.0.0): drop the redirects from the pre-coder URLs. 308 keeps the
	// method, so stale forms and bookmarks replay against the new paths; both
	// old shapes map 1:1 (/sessions/X/... and /resumable/X/... -> /coders/X/...).
	legacyRedirect := func(c *gin.Context) {
		target := "/coders" + c.Param("rest")
		if q := c.Request.URL.RawQuery; q != "" {
			target += "?" + q
		}
		c.Redirect(http.StatusPermanentRedirect, target)
	}
	r.Any("/sessions/*rest", legacyRedirect)
	r.Any("/resumable/*rest", legacyRedirect)

	s.registerShareRoutes(r)
	s.registerBrowserExtensionRoutes(r)
	r.GET(htmlPreviewPath+"/:key/*path", s.handleHTMLPreview)

	browser := r.Group("/", s.csrfMiddleware())
	browser.GET("/login", s.handleLoginGet)
	browser.POST("/login", s.handleLoginPost)

	auth := browser.Group("/", s.requireAuth, s.refuseTrigger)
	auth.GET("/", func(c *gin.Context) { c.Redirect(http.StatusSeeOther, "/projects") })
	auth.POST("/logout", s.handleLogout)
	auth.GET("/ctx/:area", s.handleCtx)
	// TODO(v2.0.0): the quick nav served its menu from here before the
	// areas got list columns of their own, and the projects column is what
	// it opened on.
	auth.GET("/quicknav", retiredPath("/ctx/projects"))
	auth.GET("/docs", s.handleDocs)
	auth.GET("/costs", s.handleCosts)
	auth.GET("/costs/board", s.handleCostsBoard)
	auth.GET("/costs/status", s.handleCostStatus)
	auth.GET("/terminal-tabs", s.handleTerminalTabsFragment)
	auth.POST("/terminal-tabs/order", s.handleTerminalTabsOrder)
	auth.POST("/terminal-tabs/group", s.handleTerminalTabsGroup)
	auth.POST("/terminal-tabs/ungroup", s.handleTerminalTabsUngroup)
	auth.POST("/terminal-tabs/group/name", s.handleTerminalTabsGroupName)
	auth.GET("/splits/:id", s.handleSplitAttach)
	auth.POST("/splits/:id/focus", s.handleSplitFocus)
	auth.POST("/terminal-theme", s.handleTerminalTheme)
	auth.GET("/terminal-link", s.handleTerminalLink)

	auth.GET("/coders/new", s.handleCoderNew)
	auth.POST("/coders/new", s.handleCoderCreate)

	// Canonical coder pages, one subtree per active coder:
	// /settings/coders/<coder>/{instructions,agents,skills}. They are the
	// settings of one coder, so they live under the settings and the sidebar
	// picks the coder like it picks any other settings section.
	for i := range s.coders {
		co := s.coders[i]
		home := s.coderBase(co) + "/instructions"
		base := auth.Group(s.coderBase(co))
		base.GET("", func(c *gin.Context) { c.Redirect(http.StatusSeeOther, home) })
		base.GET("/instructions", s.handleInstructionsEdit(co))
		base.POST("/instructions", s.handleInstructionsUpdate(co))
		base.GET("/agents", s.handleAgentsList(co))
		base.GET("/agents/new", s.handleAgentNew(co))
		base.POST("/agents", s.handleAgentCreate(co))
		base.GET("/agents/:id/edit", s.handleAgentEdit(co))
		base.POST("/agents/:id", s.handleAgentUpdate(co))
		base.POST("/agents/:id/delete", s.handleAgentDelete(co))
		base.GET("/skills", s.handleSkillsList(co))
		base.GET("/skills/new", s.handleSkillNew(co))
		base.POST("/skills", s.handleSkillCreate(co))
		base.GET("/skills/:id/edit", s.handleSkillEdit(co))
		base.POST("/skills/:id", s.handleSkillUpdate(co))
		base.POST("/skills/:id/delete", s.handleSkillDelete(co))
		base.GET("/models", s.handleCoderModels(co))
		base.POST("/models", s.handleCoderModelsSave(co))
		base.POST("/models/add", s.handleCoderModelAdd(co))
		base.POST("/models/delete", s.handleCoderModelDelete(co))
		// The status line is claude's own section, so only that coder has its
		// routes. It is deliberately not in coderPagePaths: the page was born
		// under the settings and never lived at one of the two older shapes,
		// so a redirect for it would invent a URL nobody ever linked.
		if coderHasStatusLine(co) {
			base.GET("/"+statusLineSection, s.handleStatusLine(co))
			base.POST("/"+statusLineSection, s.handleStatusLineSave(co))
			base.POST("/"+statusLineSection+"/state", s.handleStatusLineState(co))
		}
	}

	// TODO(v2.0.0): drop the pre-settings coder pages, canonical is
	// /settings/coders/<coder>/... . 308 keeps method and body, so a bookmark
	// and a form of a page loaded before the move replay against the canonical
	// path. Static segments win over the :id session routes below, and session
	// identifiers are UUID-shaped, so the two namespaces cannot collide.
	for i := range s.coders {
		co := s.coders[i]
		old := auth.Group("/coders/" + co.ID())
		old.Any("", s.redirectMovedCoderPath(co))
		for _, p := range coderPagePaths {
			old.Any(p, s.redirectMovedCoderPath(co))
		}
	}

	// TODO(v2.0.0): drop the legacy top-level coder pages, canonical is
	// /settings/coders/<coder>/... . 308 keeps the method, so stale forms and
	// bookmarks replay against the canonical paths.
	for _, p := range coderPagePaths {
		auth.Any(p, s.redirectLegacyCoderPath)
	}

	auth.GET("/coders/:id", s.coderPageAddress, s.handleCoderAttach)
	// Typing finds its coder through the stream it types into, under the
	// key the page holds and without a lookup, see coderForInput.
	auth.POST("/coders/:id/input", s.handleCoderInput)
	coderRoutes := auth.Group("/coders/:id", s.coderAddress)
	coderRoutes.GET("/name", s.handleCoderName)
	coderRoutes.GET("/activity", s.handleCoderActivity)
	coderRoutes.GET("/steered", s.handleCoderSteeredMark)
	coderRoutes.GET("/steered-by", s.handleCoderSteeredBy)
	coderRoutes.GET("/copy", s.handleTerminalCopy)
	coderRoutes.POST("/file-links", s.handleFileLinks)
	coderRoutes.GET("/conversation", s.handleCoderConversation)
	coderRoutes.POST("/resize", s.handleCoderResize)
	coderRoutes.GET("/stream", s.handleCoderStream)
	sessionRoutes := auth.Group("/coders/:id", s.coderSessionAddress)
	sessionRoutes.POST("/stop", s.handleCoderStop)
	sessionRoutes.POST("/rename", s.handleCoderRename)
	sessionRoutes.GET("/files", s.handleCoderFiles)
	sessionRoutes.POST("/files", s.handleCoderFileUpload)
	sessionRoutes.GET("/files/download", s.handleCoderFileDownload)
	sessionRoutes.POST("/files/delete", s.handleCoderFileDelete)
	sessionRoutes.POST("/resume", s.handleCoderResume)
	sessionRoutes.POST("/delete", s.handleCoderDelete)
	auth.POST("/coders/delete", s.handleDeletes(s.coderDeleteKind(), "terminal", nil))

	// The assistants are an area, like the terminals: the bare address leads
	// to the one last looked at, an assistant's own address shows that one
	// beside the list column of all of them. Its lists serve themselves as
	// fragments for the self refreshing lists on the page and for the phone's
	// sheet.
	auth.GET("/assistants", s.handleAssistantsEntry)
	auth.GET("/assistants/memory", s.handleAssistantMemory)
	auth.POST("/assistants/memory", s.handleAssistantMemorySave)
	auth.GET("/assistants/templates", s.handleAssistantTemplates)
	auth.POST("/assistants/templates", s.handleAssistantTemplatesSave)
	auth.GET("/assistants/search", s.handleAssistantSearch)
	// The steered jobs sit on a path of their own, one path for every
	// assistant's: a terminal carries at most one job, so who may steer it is a
	// question about all of them at once. Which assistant a job belongs to
	// travels in the request and in the answer. It is also the path
	// `dev-cockpit assistant coder-steer` posts to.
	auth.GET("/assistants/jobs", s.handleAssistantJobs)
	auth.POST("/assistants/jobs", s.handleAssistantJobsAction)
	// The triggers live the same way: one path for every assistant's, the list
	// narrowed with `?assistant=`, the two actions on it, and the path
	// `dev-cockpit assistant trigger-new` posts to.
	auth.GET("/assistants/triggers", s.handleAssistantTriggers)
	auth.POST("/assistants/triggers", s.handleAssistantTriggersAction)
	auth.GET(assistantTriggersPath+"/:id/condition", s.handleTriggerCondition)
	auth.GET(assistantProjectsPath, s.handleAssistantProjects)
	auth.POST(assistantProjectsWatchPath, s.handleAssistantProjectsWatch)
	auth.GET(assistantProjectViewPath, s.handleAssistantProjectView)
	auth.GET(assistantProjectDiffPath, s.handleAssistantProjectDiff)
	// The two reads answer the `assistant-list` and `assistant-show` commands
	// as JSON: this is how assistants see each other. The page renders its own
	// list from fragments, not from these.
	auth.POST("/assistants/order", s.handleAssistantOrder)
	auth.POST(toolApprovalsPath, s.handleToolApproval)
	auth.POST(assistantExtensionTabOpenPath, s.handleAssistantExtensionTabOpen)
	auth.POST(assistantExtensionTabReadPath, s.handleAssistantExtensionTabRead)
	auth.POST(assistantExtensionTabClickPath, s.handleAssistantExtensionTabClick)
	auth.POST(assistantExtensionTabTypePath, s.handleAssistantExtensionTabType)
	auth.POST(assistantExtensionTabPressPath, s.handleAssistantExtensionTabPress)
	auth.POST(assistantExtensionTabScreenshotPath, s.handleAssistantExtensionTabScreenshot)
	auth.POST(assistantExtensionTabListPath, s.handleAssistantExtensionTabList)
	auth.POST(assistantExtensionTabClosePath, s.handleAssistantExtensionTabClose)
	auth.POST(assistantExtensionTabWaitPath, s.handleAssistantExtensionTabWait)
	auth.POST(assistantExtensionTabConsolePath, s.handleAssistantExtensionTabConsole)
	auth.POST(assistantExtensionTabScrollPath, s.handleAssistantExtensionTabScroll)
	auth.POST("/assistants/delete", s.handleDeletes(s.assistantDeleteKind(), "assistant", nil))
	auth.GET(assistantNewPath, s.handleAssistantNewForm)
	auth.POST(assistantNewPath, s.handleAssistantNew)
	auth.GET("/assistants/instances", s.handleAssistantInstances)
	auth.GET("/assistants/instances/:id", s.handleAssistantInstanceRead)
	auth.GET("/assistants/models", s.handleAssistantModels)
	auth.GET("/assistants/models/resolved", s.handleAssistantModelsResolved)
	// The assistants as the editor lists them, and one of them as an editor
	// tab shows it. Like every address of the area they are the owner's
	// alone, no link reaches them.
	auth.GET("/assistants/editor", s.handleEditorAssistants)
	auth.GET("/assistants/:id/tab", s.handleAssistantTab)
	auth.GET("/assistants/:id", s.handleAssistantPage)
	auth.POST("/assistants/:id", s.handleAssistantAction)
	auth.GET("/assistants/:id/stream", s.handleAssistantStream)
	auth.GET("/assistants/:id/messages", s.handleAssistantEarlier)
	auth.GET("/assistants/:id/pins", s.handleAssistantPins)
	auth.GET("/assistants/:id/messages/:messageId", s.handleAssistantMessage)
	auth.GET("/assistants/:id/draft", s.handleAssistantDraft)
	auth.GET("/assistants/:id/skills", s.handleAssistantSkills)
	auth.GET("/assistants/:id/share-mark", s.handleAssistantShareMark)
	auth.POST("/assistants/:id/user-upload", s.handleAssistantUpload)
	// The two voice routes: a recorded clip in and its transcript out, and
	// one answer spoken, synthesized per request.
	auth.POST("/assistants/:id/stt", s.handleAssistantSTT)
	auth.GET("/assistants/:id/messages/:messageId/audio", s.handleAssistantMessageAudio)
	auth.GET("/assistants/:id/media/*path", s.handleAssistantMedia)
	auth.GET("/assistants/:id/editor", s.refuseLocalEditor, s.handleAssistantEditor)
	auth.GET("/assistants/:id/editor/name", s.refuseLocalEditor, s.handleWorkspaceEditorName)
	s.registerEditorFiles(auth.Group("/assistants/:id/editor", s.refuseLocalEditor, s.invalidateQuickOpenAfterWrite))
	s.registerAssistantFiles(func(method, path string, handlers ...gin.HandlerFunc) { auth.Handle(method, path, handlers...) }, s.refuseLocalEditor)
	// The global triggers belong to no assistant and are an area of their own:
	// the bare address leads to the one looked at last, its answers stand on
	// its page with the files they link to.
	auth.GET(GlobalTriggersPath, s.handleGlobalTriggers)
	auth.POST(GlobalTriggersPath, s.handleAssistantTriggersAction)
	auth.POST(GlobalTriggersPath+"/order", s.handleGlobalTriggerOrder)
	auth.GET(GlobalTriggersPath+"/:id", s.handleGlobalTrigger)
	auth.GET(GlobalTriggersPath+"/:id/media/*path", s.handleGlobalTriggerMedia)
	auth.GET(GlobalTriggersPath+"/:id/editor", s.refuseLocalEditor, s.handleTriggerEditor)
	auth.GET(GlobalTriggersPath+"/:id/editor/name", s.refuseLocalEditor, s.handleWorkspaceEditorName)
	s.registerEditorFiles(auth.Group(GlobalTriggersPath+"/:id/editor", s.refuseLocalEditor, s.invalidateQuickOpenAfterWrite))
	// The @ of a message box: the projects as rows, then one project's files
	// out of the quick open index, each with the text that names it.
	auth.GET("/mention/projects", s.handleMentionProjects)
	auth.GET("/mention/files", s.handleMentionFiles)

	// TODO(v2.0.0): the area was /assistant while there was one assistant, and
	// every address under it answers with a 308 to its plural twin. A stored
	// push message and a notification entry point at /assistant/<id>, so the
	// old subtree has to keep landing somewhere; 308 keeps the method, so a
	// form of a page loaded before the move replays against the new path.
	//
	// The overlay the first two served is the page now, so they lead to the
	// area itself and not to a plural twin that never existed.
	auth.GET("/assistant/panel", retiredPath("/assistants"))
	auth.GET("/assistant/history", retiredPath("/assistants"))
	auth.Any("/assistant", movedAssistantPath)
	auth.Any("/assistant/:id", movedAssistantPath)
	auth.Any("/assistant/:id/*rest", movedAssistantPath)

	auth.GET("/shells/new", s.handleShellNew)
	auth.POST("/shells/new", s.handleShellCreate)
	auth.GET("/shells/:id", s.handleShellAttach)
	auth.GET("/shells/:id/name", s.handleShellName)
	auth.POST("/shells/:id/delete", s.handleShellDelete)
	auth.POST("/shells/:id/rename", s.handleShellRename)
	auth.POST("/shells/:id/input", s.handleShellInput)
	auth.GET("/shells/:id/copy", s.handleTerminalCopy)
	auth.POST("/shells/:id/file-links", s.handleFileLinks)
	auth.POST("/shells/:id/resize", s.handleShellResize)
	auth.GET("/shells/:id/stream", s.handleShellStream)

	auth.GET(setupPath, s.handleSetup)
	auth.POST(setupPath, s.handleSetupSave)
	auth.GET(setupPath+"/items", s.handleSetupItems)
	auth.GET(setupPath+"/ring", s.handleSetupRing)
	auth.GET(setupPath+"/way/:id", s.handleSetupWay)
	auth.GET("/settings", s.handleSettings)
	// The editor settings sit behind a tab, like a coder's sections, so the page
	// can grow more of them; the bare path leads to the one there is.
	auth.GET("/settings/editor", s.handleSettingsEditor)
	auth.GET("/settings/editor/files", s.handleSettingsEditorFiles)
	auth.POST("/settings/editor/files", s.handleSettingsEditorFilesSave)
	auth.GET("/settings/editor/git", s.handleSettingsEditorGit)
	auth.POST("/settings/editor/git", s.handleSettingsEditorGitSave)
	auth.GET("/settings/editor/search", s.handleSettingsEditorSearch)
	auth.POST("/settings/editor/search", s.handleSettingsEditorSearchSave)
	auth.GET("/settings/editor/lsp", s.handleSettingsEditorLSP)
	auth.POST("/settings/editor/lsp", s.handleSettingsEditorLSPSave)
	auth.GET("/settings/projects/worktrees", s.handleSettingsProjectsWorktrees)
	auth.POST("/settings/projects/worktrees", s.handleSettingsProjectsWorktreesSave)
	auth.GET(settingsTagsPath, s.handleSettingsProjectsTags)
	auth.POST(settingsTagsPath, s.handleSettingsProjectsTagsSave)
	auth.POST(settingsTagsNewPath, s.handleTagNew)
	auth.POST(settingsTagsEditPath, s.handleTagEdit)
	auth.POST(settingsTagsDeletePath, s.handleDeletes(s.tagDeleteKind(), "tag", nil))
	auth.POST(settingsTagsMergePath, s.handleTagMerge)
	auth.GET(settingsForgesPath, s.handleSettingsForges)
	auth.GET(settingsForgesNewPath, s.handleForgeHostNew)
	auth.POST(settingsForgesNewPath, s.handleForgeHostCreate)
	auth.GET(settingsForgesPath+"/:id", s.handleForgeHostEdit)
	auth.POST(settingsForgesPath+"/:id", s.handleForgeHostSave)
	auth.GET(settingsForgesPath+"/:id/token", s.handleForgeToken)
	auth.POST(settingsForgesPath+"/:id/token", s.handleForgeTokenSave)
	auth.GET(settingsSharingPath, s.handleSettingsSharing)
	auth.GET(settingsSharingNewPath, s.handleShareNew)
	auth.POST(settingsSharingNewPath, s.handleShareCreate)
	auth.GET(settingsSharingPath+"/:id", s.handleShareEdit)
	auth.POST(settingsSharingPath+"/:id", s.handleShareSave)
	auth.GET(settingsTrustPath, s.handleSettingsTrust)
	auth.POST(settingsTrustPath, s.handleSettingsTrustSave)
	auth.GET("/settings/notifications", s.handleSettingsNotifications)
	auth.POST("/settings/notifications", s.handleSettingsNotificationsSave)
	// The assistant's settings sit behind a tab like the editor's, so the page
	// can grow more of them; the bare path leads to the one there is.
	auth.GET("/settings/assistant", s.handleSettingsAssistant)
	auth.GET("/settings/assistant/voice", s.handleSettingsVoice)
	auth.POST("/settings/assistant/voice", s.handleSettingsVoiceSave)
	auth.GET("/settings/assistant/jobs", s.handleSettingsAssistantJobs)
	auth.POST("/settings/assistant/jobs", s.handleSettingsAssistantJobsSave)
	// TODO(v2.0.0): the approvals were a tab of the assistants' settings.
	auth.GET("/settings/assistant/approvals", retiredPath(settingsApprovalsPath))
	auth.POST("/settings/assistant/approvals", retiredPath(settingsApprovalsPath))
	auth.GET("/settings/assistant/models", s.handleSettingsAssistantModels)
	auth.POST("/settings/assistant/models", s.handleSettingsAssistantModelsSave)
	auth.GET("/settings/assistant/thread", s.handleSettingsAssistantThread)
	auth.POST("/settings/assistant/thread", s.handleSettingsAssistantThreadSave)
	auth.GET(slackSettingsPath, s.handleSettingsAssistantSlack)
	auth.POST(slackSettingsPath, s.handleSettingsAssistantSlackSave)
	auth.GET(slackSettingsPath+"/status", s.handleSettingsAssistantSlackStatus)
	auth.GET(slackSettingsPath+"/members", s.handleSettingsAssistantSlackMembers)
	auth.GET(telegramSettingsPath, s.handleSettingsAssistantTelegram)
	auth.POST(telegramSettingsPath, s.handleSettingsAssistantTelegramSave)
	auth.GET(telegramSettingsPath+"/status", s.handleSettingsAssistantTelegramStatus)
	// TODO(v2.0.0): Slack and Telegram were tabs of the assistants' settings.
	auth.GET("/settings/assistant/slack", retiredPath(slackSettingsPath))
	auth.POST("/settings/assistant/slack", retiredPath(slackSettingsPath))
	auth.GET("/settings/assistant/slack/status", retiredPath(slackSettingsPath+"/status"))
	auth.GET("/settings/assistant/slack/members", retiredPath(slackSettingsPath+"/members"))
	auth.GET("/settings/assistant/telegram", retiredPath(telegramSettingsPath))
	auth.POST("/settings/assistant/telegram", retiredPath(telegramSettingsPath))
	auth.GET("/settings/assistant/telegram/status", retiredPath(telegramSettingsPath+"/status"))
	auth.GET(settingsApprovalsPath, s.handleSettingsApprovals)
	auth.POST(settingsApprovalsPath, s.handleSettingsApprovalsSave)
	auth.GET(settingsTerminalsPath, s.handleSettingsTerminals)
	auth.POST(settingsTerminalsPath, s.handleSettingsTerminalsSave)
	// TODO(v2.0.0): General was the page of the settings on Terminals and of the
	// assistants' paste threshold.
	auth.GET(settingsGeneralPath, retiredPath(settingsTerminalsPath))
	auth.POST(settingsGeneralPath, s.handleSettingsGeneralSave)
	auth.GET(settingsBrowserPath, s.handleSettingsBrowser)
	auth.POST(settingsBrowserPath, s.handleSettingsBrowserSave)
	auth.GET(settingsBrowserExtensionDownloadPath, s.handleBrowserExtensionDownload)
	auth.GET("/settings/costs", s.handleSettingsCosts)
	auth.POST("/settings/costs", s.handleSettingsCostsSave)
	auth.GET(sshAgentPath, s.handleSettingsSSHAgent)
	auth.POST(sshAgentPath, s.handleSettingsSSHAgentSave)
	auth.GET(sshAgentPath+"/keys", s.handleSettingsSSHAgentKeys)
	// Docker is a section of its own: the daemon and the compose commands.
	auth.GET("/settings/docker", s.handleSettingsDocker)
	auth.POST("/settings/docker", s.handleSettingsDockerSave)
	auth.GET(settingsOllamaPath, s.handleSettingsOllama)
	auth.POST(settingsOllamaPath, s.handleSettingsOllamaSave)
	auth.POST("/settings/coders/ollama/models/add", s.handleSettingsOllamaModelAdd)
	auth.POST("/settings/coders/ollama/models/delete", s.handleSettingsOllamaModelDelete)
	auth.GET("/settings/backup", s.handleSettingsBackup)
	auth.POST("/settings/backup", s.handleSettingsBackupSave)
	auth.GET("/settings/backup/new", s.handleSettingsBackupNew)
	auth.POST("/settings/backup/new", s.handleSettingsBackupCreate)
	auth.GET("/settings/backup/list", s.handleSettingsBackupList)
	auth.GET("/settings/backup/download", s.handleSettingsBackupDownload)
	auth.GET("/settings/backup/merge", s.handleSettingsBackupMerge)
	auth.POST("/settings/backup/merge", s.handleSettingsBackupMergeSave)

	// One wildcard route serves every plugin's subtree and resolves the
	// plugin per request, since live plugins come and go. It sits in the auth
	// group, so a plugin page is signed in and CSRF protected.
	auth.Any("/plugins/:id/*path", s.servePlugins)
	auth.GET("/plugin-regions/:region", s.handlePluginRegion)
	auth.GET(settingsPluginsPath, s.handleSettingsPlugins)
	auth.POST(settingsPluginsPath, s.handleSettingsPluginsSave)
	auth.GET(settingsPluginsPath+"/:id/log", s.handleSettingsPluginLog)
	auth.GET(settingsPluginNewPath, s.handleSettingsPluginNew)
	auth.POST(settingsPluginNewPath, s.handleSettingsPluginNewSave)

	auth.GET("/notifications", s.handleNotificationsList)
	auth.POST("/notifications/read", s.handleNotificationsRead)

	// The container actions the docker chips and the editor's docker sheet
	// offer. They address the daemon's container id, which no project owns,
	// so they sit at the top level like the other JS routes; only the compose
	// actions are project scoped and live under the project below.
	// The configured compose commands belong to the install, not to a
	// container, so putting the list back sits next to them.
	// The status line's links chip pulls its render from here on every
	// docker event, the way the tab strip pulls /terminal-tabs.
	auth.GET("/docker/links", s.handleStatusLinks)
	auth.POST("/docker/actions/restore", s.handleDockerActionsRestore)
	auth.POST("/docker/link-rules/restore", s.handleDockerLinkRulesRestore)
	auth.POST("/docker/:id/start", s.handleDockerStart)
	auth.POST("/docker/:id/stop", s.handleDockerStop)
	auth.POST("/docker/:id/restart", s.handleDockerRestart)
	auth.POST("/docker/:id/shell", s.handleDockerShell)
	auth.POST("/docker/:id/logs-shell", s.handleDockerLogsShell)

	// /events is the app-wide server to client stream.
	auth.GET("/events", s.handleEventStream)
	auth.GET("/time", s.handleServerTime)

	// The questions ssh and git ask during a running action are app level like
	// the stream that announces them: any signed-in page shows and answers
	// them, because the page that started the action may be gone or out of
	// reach while the action still waits.
	auth.GET("/git/prompt", s.handleGitPromptList)
	auth.POST("/git/prompt", s.handleGitPromptAnswer)

	// The git proxy behind `dev-cockpit git`: one git command line, run in the
	// working copy of the project the caller stands in, so the askpass bridge
	// can ask the browser. It carries no project in its path because the
	// caller cannot name one: it sends the directory it is in and this server
	// resolves it, out of the projects root it alone is authoritative for.
	auth.POST("/git", s.handleGitProxy)

	auth.POST("/push/subscribe", s.handlePushSubscribe)
	auth.POST("/push/unsubscribe", s.handlePushUnsubscribe)
	auth.POST("/push/test", s.handlePushTest)

	auth.GET("/update/check", s.handleUpdateCheck)
	auth.POST("/update/apply", s.handleUpdateApply)

	// The shell's Editor and Terminals entries, two fixed addresses the
	// server resolves to a project and to a session, so no page has to carry
	// a link that ages.
	auth.GET("/editor", s.handleEditorEntry)
	auth.GET("/terminals", s.handleTerminalsEntry)
	auth.GET(terminalNewPath, s.handleTerminalNewForm)
	auth.POST(terminalNewPath, s.handleTerminalNew)

	auth.GET("/projects", s.handleProjectsList)
	auth.GET("/projects/new", s.handleProjectNew)
	auth.POST("/projects/new", s.handleProjectExample)
	auth.GET("/projects/new/repositories", s.handleProjectRepositories)
	auth.POST("/projects", s.handleProjectCreate)
	auth.POST("/projects/delete", s.handleDeletes(s.projectDeleteKind(), "project", s.handleProjectDelete))
	auth.POST("/projects/getting-started", s.handleGettingStartedHide)
	auth.GET("/projects/:name/editor", s.handleProjectEditor)
	// The navigation routes stay off the editor group below on purpose: its
	// middleware drops the quick open index after every POST (a navigation
	// request writes nothing) and counts editor action for the language
	// server lifetime, which the status poll must not.
	auth.POST("/projects/:name/editor/lsp/definition", s.handleEditorLSPDefinition)
	auth.POST("/projects/:name/editor/lsp/references", s.handleEditorLSPReferences)
	auth.POST("/projects/:name/editor/lsp/class-name", s.handleEditorLSPClassName)
	auth.POST("/projects/:name/editor/lsp/structure", s.handleEditorLSPStructure)
	auth.POST("/projects/:name/editor/lsp/close", s.handleEditorLSPClose)
	auth.GET("/projects/:name/editor/lsp/status", s.handleEditorLSPStatus)
	auth.GET("/projects/:name/editor/lsp/types", s.handleEditorLSPTypes)
	// The file behind a target outside the project, read out of the source
	// directories the language servers themselves work from and nowhere
	// else. It is a read like the lookups above and belongs beside them.
	auth.GET("/projects/:name/editor/lsp/source", s.handleEditorLSPSource)
	auth.POST("/projects/:name/editor/lsp/reindex", s.handleEditorLSPReindex)
	// The switcher's rows stay off the group for the same reason: an open
	// editor pulls them whenever a project changes anywhere in the app, which
	// is the app moving and not somebody working in this project.
	auth.GET("/projects/:name/editor/projects", s.handleEditorProjects)
	// The create form's two branch pickers and their resync. They are the one
	// project scoped pair outside the editor that asks git: a GET that reads
	// the names a new worktree could stand on, matched server side like every
	// other search here, and a POST that brings the remotes down first,
	// because a branch nobody fetched is a branch the pickers cannot offer.
	// They sit off the editor group on purpose, the create form is no editor
	// and its reads must not count as somebody working in that project.
	auth.GET("/projects/:name/branches", s.handleProjectBranches)
	auth.POST("/projects/:name/fetch", s.handleProjectFetch)
	auth.GET("/projects/:name/tags", s.handleProjectTags)
	auth.POST("/projects/:name/tags", s.handleProjectTagsSave)
	auth.POST("/projects/:name/tags/set", s.handleProjectTagsSet)
	auth.GET("/projects/:name/forge", s.handleProjectForge)
	auth.POST("/projects/:name/forge", s.handleProjectForgeSave)
	auth.GET("/projects/:name/forge/status", s.handleProjectForgeStatus)
	auth.GET("/projects/:name/forge/branch", s.handleProjectForgeBranch)
	auth.GET("/projects/:name/forge/log", s.handleProjectForgeLog)
	auth.POST("/projects/:name/forge/retry", s.handleProjectForgeRetry)
	auth.GET("/projects/:name/forge/change", s.handleProjectForgeChange)
	auth.POST("/projects/:name/forge/change", s.handleProjectForgeChangeOpen)
	auth.POST("/projects/:name/forge/publish", s.handleProjectForgePublish)
	auth.POST("/projects/:name/forge/thread", s.handleProjectForgeThread)
	auth.GET("/projects/:name/docker", s.handleProjectDocker)
	auth.POST("/projects/:name/docker/compose", s.handleDockerCompose)
	auth.POST("/projects/:name/docker/logs", s.handleDockerComposeLogs)
	// A compose run outlives the request that started it, so its output is a
	// place of its own: the page reads the file the detached run writes into,
	// and the cancel goes at the hold process holding it.
	auth.GET("/projects/:name/docker/runs/:id", s.handleDockerRun)
	auth.GET("/projects/:name/docker/runs/:id/output", s.handleDockerRunOutput)
	auth.POST("/projects/:name/docker/runs/:id/stop", s.handleDockerRunStop)
	// Grouped so that every write below /editor drops the project's quick open
	// index on its way out. Putting it here rather than in each handler means a
	// route added later cannot forget to invalidate.
	editor := auth.Group("/projects/:name/editor", s.invalidateQuickOpenAfterWrite)
	s.registerEditorFiles(editor)
	editor.GET("/terminals", s.handleEditorTerminals)
	editor.GET("/docker", s.handleEditorDocker)
	editor.GET("/comments", s.handleEditorComments)
	editor.GET("/comments/text", s.handleEditorCommentsText)
	editor.GET("/comments/thread", s.handleEditorCommentThread)
	editor.POST("/comments", s.handleEditorCommentSave)
	editor.POST("/comments/delete", s.handleEditorCommentsDelete)
	editor.POST("/comments/move", s.handleEditorCommentsMove)
	editor.POST("/comments/reply", s.handleEditorCommentReply)
	editor.POST("/comments/reply/delete", s.handleEditorCommentReplyDelete)
	editor.POST("/comments/resolve", s.handleEditorCommentResolve)
	editor.GET("/git/changes", s.handleEditorGitChanges)
	editor.GET("/git/blame", s.handleEditorGitBlame)
	editor.GET("/git/file", s.handleEditorGitFile)
	editor.GET("/git/log", s.handleEditorGitLog)
	editor.GET("/git/refs", s.handleEditorGitRefs)
	editor.GET("/git/compare", s.handleEditorGitCompare)
	editor.POST("/git/base", s.handleEditorGitBase)
	editor.GET("/git/commit", s.handleEditorGitCommitInfo)
	editor.POST("/git/commit", s.handleEditorGitCommit)
	editor.GET("/git/commit-draft", s.handleEditorGitCommitDraft)
	editor.POST("/git/commit-draft", s.handleEditorGitCommitDraftSave)
	editor.POST("/git/push", s.handleEditorGitPush)
	editor.POST("/git/fetch", s.handleEditorGitFetch)
	editor.POST("/git/pull", s.handleEditorGitPull)
	editor.POST("/git/checkout", s.handleEditorGitCheckout)
	editor.POST("/git/branch", s.handleEditorGitBranch)
	editor.POST("/git/tag", s.handleEditorGitTag)
	editor.POST("/git/tag/push", s.handleEditorGitTagPush)
	editor.POST("/git/tag/delete", s.handleEditorGitTagDelete)
	editor.POST("/git/revert", s.handleEditorGitRevert)
	editor.POST("/git/clone", s.handleEditorGitClone)
	editor.POST("/git/watch", editorPoll, s.handleEditorGitWatch)
}

// registerEditorFiles adds the routes a project and a workspace share, see
// findEditorRoot.
func (s *Server) registerEditorFiles(editor *gin.RouterGroup) {
	editor.GET("/list", s.handleEditorList)
	editor.GET("/file", s.handleEditorReadFile)
	editor.GET("/raw", s.handleEditorRaw)
	editor.GET("/archive", s.handleEditorArchive)
	editor.POST("/file", s.handleEditorSaveFile)
	editor.POST("/create", s.handleEditorCreateFile)
	editor.POST("/mkdir", s.handleEditorCreateDir)
	editor.POST("/delete", s.handleEditorDeletePath)
	editor.POST("/rename", s.handleEditorRename)
	editor.POST("/move", s.handleEditorMove)
	editor.POST("/copy", s.handleEditorCopy)
	editor.POST("/extract", s.handleEditorExtract)
	editor.GET("/files", s.handleEditorFiles)
	editor.GET("/search", s.handleEditorSearch)
	editor.GET("/filters", s.handleEditorFilters)
	editor.POST("/replace", s.handleEditorReplace)
	editor.GET("/search-draft", s.handleEditorSearchDraft)
	editor.POST("/search-draft", s.handleEditorSearchDraftSave)
	editor.POST("/upload", s.handleEditorUpload)
	editor.POST("/preview", s.handleEditorPreview)
	editor.GET("/html-preview", s.handleEditorHTMLPreview)
	editor.GET("/trust", s.handleTrust)
	editor.POST("/trust", s.handleTrustSave)
	editor.POST("/headings", editorPoll, s.handleEditorHeadings)
	// The two watch renewals, this one and the git one, write nothing, so they
	// are marked as the polls they are and leave the quick open index alone,
	// see editorPoll. The file watch is what makes an open editor follow the
	// disk without a reload: the git event moves for a first modification and
	// stands still for every write after it, which is the everyday case when a
	// coder works in an open file.
	editor.POST("/watch", editorPoll, s.handleEditorWatch)
}

func (s *Server) registerStaticRoutes(r *gin.Engine) {
	for assetURL, asset := range s.assets.byURL {
		// Plugin assets live in the manifest too, but their subtree is one
		// wildcard route in the auth group; registering them here would
		// collide with it and serve them without the session.
		if strings.HasPrefix(assetURL, "/plugins/") {
			continue
		}
		assetURL, asset := assetURL, asset
		r.GET(assetURL, func(c *gin.Context) { serveStaticAsset(c, asset) })
		r.HEAD(assetURL, func(c *gin.Context) { serveStaticAsset(c, asset) })
	}
}

// movedAssistantPath forwards an address under the old /assistant subtree to
// its plural twin, query kept. It is a named function so the route table says
// which routes lead here.
// TODO(v2.0.0): drop together with the old subtree.
func movedAssistantPath(c *gin.Context) {
	target := "/assistants" + strings.TrimPrefix(c.Request.URL.Path, "/assistant")
	if q := c.Request.URL.RawQuery; q != "" {
		target += "?" + q
	}
	c.Redirect(http.StatusPermanentRedirect, target)
}

// retiredPath forwards one address the restructure retired to what replaced
// it, query kept. 308 keeps the method, so a stale form replays against the
// new path, and a page still holding the old address reads a redirect instead
// of a 404. What answers is shaped for the new surface, so this is the move
// written down, not a promise that old JS can read the body.
// TODO(v2.0.0): drop together with the retired paths.
func retiredPath(target string) gin.HandlerFunc {
	return func(c *gin.Context) {
		to := target
		if q := c.Request.URL.RawQuery; q != "" {
			to += "?" + q
		}
		c.Redirect(http.StatusPermanentRedirect, to)
	}
}

func serveStaticAsset(c *gin.Context, asset staticAsset) {
	if asset.immutable {
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		c.Header("Cache-Control", "no-cache")
	}
	if contentType := mime.TypeByExtension(path.Ext(asset.name)); contentType != "" {
		c.Header("Content-Type", contentType)
	}
	http.ServeContent(c.Writer, c.Request, path.Base(asset.name), time.Time{}, bytes.NewReader(asset.content))
}
