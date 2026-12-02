package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/settings"
	"github.com/marein/dev-cockpit/internal/turndiff"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// assistantJobsSettingsPath is the jobs tab of the assistant settings.
const assistantJobsSettingsPath = "/settings/assistant/jobs"

// The assistant's install wide settings, edited on a tab of /settings/assistant
// and stored as flat values in the shared settings store, like the editor's.
const assistantChecksKey = "assistant-max-checks"

// assistantChecksRange is what the setting accepts. One is the floor because a
// zero would stop every check and a job nothing checks is the promise this
// feature exists to keep; the ceiling is a guard against a typo, not a
// judgement about the machine, because every check is a paid turn and twenty of
// them at once is already far past what a person watches.
const (
	assistantChecksMin = 1
	assistantChecksMax = 20
)

// ConcurrentChecks is how many checks may run at once across every assistant.
// It is read again before every check, so a change applies without a restart,
// and it is a plain function of the store because the watcher is wired in main,
// before a server exists. A store that is not there, which the handler tests
// build, answers with the default.
func ConcurrentChecks(store *settings.Store) int {
	if store == nil {
		return assistant.DefaultConcurrentChecks
	}
	value, err := strconv.Atoi(store.Get(assistantChecksKey))
	if err != nil {
		return assistant.DefaultConcurrentChecks
	}
	if value < assistantChecksMin {
		return assistantChecksMin
	}
	if value > assistantChecksMax {
		return assistantChecksMax
	}
	return value
}

// assistantReportsOpenKey is the settings store key that shows the report
// of a job's check unfolded (value "on"). Off by default, as a thread of many
// reports reads by their headlines.
const assistantReportsOpenKey = "assistant-reports-open"

func (s *Server) reportsOpen() bool {
	return s.settings.Get(assistantReportsOpenKey) == "on"
}

// jobsSwitchErrors is the refusal of each switch of the jobs tab, empty for
// one that took its value.
type jobsSwitchErrors struct {
	turnChanges string
	reportsOpen string
}

func (s *Server) handleSettingsAssistantJobs(c *gin.Context) {
	s.renderAssistantJobsSettings(c, http.StatusOK, jobsSwitchErrors{})
}

func (s *Server) renderAssistantJobsSettings(c *gin.Context, status int, errs jobsSwitchErrors) {
	c.HTML(status, "settings_assistant_jobs.gohtml", render.SettingsAssistantJobsData{
		Page:             s.page(c, "Settings", "settings"),
		SettingsNav:      s.settingsNav("assistant"),
		Section:          "jobs",
		MaxChecks:        ConcurrentChecks(s.settings),
		Min:              assistantChecksMin,
		Max:              assistantChecksMax,
		Default:          assistant.DefaultConcurrentChecks,
		TurnChanges:      s.settings.Get(turndiff.SettingKey) == "on",
		TurnChangesError: errs.turnChanges,
		ReportsOpen:      s.reportsOpen(),
		ReportsOpenError: errs.reportsOpen,
	})
}

// postedSwitch reads a switch of a form: the last value posted, as the hidden
// field in front of the box is what makes an unticked box a posted value.
// posted is false when the form did not carry the switch, valid whether it
// was 0 or 1.
func postedSwitch(c *gin.Context, name string) (on, posted, valid bool) {
	values := c.PostFormArray(name)
	if len(values) == 0 {
		return false, false, true
	}
	last := values[len(values)-1]
	return last == "1", true, last == "0" || last == "1"
}

func (s *Server) storeSwitch(key string, on, posted bool) {
	switch {
	case !posted:
	case on:
		s.settings.Set(key, "on")
	default:
		s.settings.Delete(key)
	}
}

// handleSettingsAssistantJobsSave leaves a switch alone when the form did not
// post it.
func (s *Server) handleSettingsAssistantJobsSave(c *gin.Context) {
	turnChanges, turnChangesPosted, turnChangesValid := postedSwitch(c, "turn_changes")
	reportsOpen, reportsOpenPosted, reportsOpenValid := postedSwitch(c, "reports_open")
	if !turnChangesValid || !reportsOpenValid {
		var errs jobsSwitchErrors
		if !turnChangesValid {
			errs.turnChanges = "The switch takes 0 or 1."
		}
		if !reportsOpenValid {
			errs.reportsOpen = "The switch takes 0 or 1."
		}
		s.renderAssistantJobsSettings(c, http.StatusBadRequest, errs)
		return
	}
	s.storeInt(assistantChecksKey, c.PostForm("max_checks"), assistantChecksMin, assistantChecksMax)
	s.storeSwitch(turndiff.SettingKey, turnChanges, turnChangesPosted)
	s.storeSwitch(assistantReportsOpenKey, reportsOpen, reportsOpenPosted)
	s.redirectWithFlash(c, assistantJobsSettingsPath, "Settings saved.", "")
}

// assistantApprovalsSettingsPath is the approvals tab of the assistant
// settings: one switch per kind of approval, each saying for every assistant
// whether that kind of action waits for the user.
const assistantApprovalsSettingsPath = "/settings/assistant/approvals"

// An approval is one kind of action an assistant may only take once the user
// said yes. Each kind is one entry of approvalKinds and one key in the
// settings store, assistant-approval-<id>, on until it is switched off: the
// key is read against "off", so an install that never saved it asks, and
// switching it on again removes the key rather than storing a copy of the
// default. A new kind is one more entry, the tab and the save read the list,
// Event is what an end of one of its approvals publishes beyond the note
// (approvalEnded), empty for a kind that publishes nothing, and Icon and Tone
// are what its dialog wears unless its request names its own.
type approvalKind struct {
	ID    string
	Label string
	Hint  string
	Event assistant.ApprovalEvent
	Icon  string
	Tone  string
}

// approvalComposeActions is whether a confirm compose action an assistant
// starts waits for the user's approval.
const approvalComposeActions = "compose-actions"

// approvalProjectDelete is whether a project delete an assistant asks for
// waits for the user's approval.
const approvalProjectDelete = "project-delete"

// approvalCoderDelete is whether a coder delete an assistant asks for waits
// for the user's approval.
const approvalCoderDelete = "coder-delete"

// approvalAssistantDelete is whether an assistant delete an assistant asks
// for waits for the user's approval.
const approvalAssistantDelete = "assistant-delete"

// approvalWorktreePostScript is whether a write of the worktree post script
// an assistant asks for waits for the user's approval.
const approvalWorktreePostScript = "worktree-post-script"

// approvalForgeRetry is whether a run of failed jobs again on a forge an
// assistant asks for waits for the user's approval.
const approvalForgeRetry = "forge-retry"

// approvalForgeChange is whether a change request an assistant wants to open
// on a forge waits for the user's approval.
const approvalForgeChange = "forge-change"

// approvalForgePublish is whether line comments an assistant wants to publish
// on a change request of a forge wait for the user's approval.
const approvalForgePublish = "forge-publish"

// approvalForgeThread is whether a reply or a resolve an assistant wants on a
// review thread of a forge waits for the user's approval.
const approvalForgeThread = "forge-thread"

var approvalKinds = []approvalKind{{
	ID:    approvalComposeActions,
	Label: "Compose actions approval",
	Hint:  "Compose commands marked to ask first under Settings › Docker wait for your approval.",
	Event: assistant.ComposeApprovalEvent,
	Icon:  "brand-docker",
	Tone:  "docker",
}, {
	ID:    approvalProjectDelete,
	Label: "Project delete approval",
	Hint:  "A project an assistant wants to delete stays until you approve.",
	Icon:  "trash",
	Tone:  "danger",
}, {
	ID:    approvalCoderDelete,
	Label: "Coder delete approval",
	Hint:  "A coder an assistant wants to delete stays until you approve.",
	Icon:  "trash",
	Tone:  "danger",
}, {
	ID:    approvalAssistantDelete,
	Label: "Assistant delete approval",
	Hint:  "An assistant one of them wants to delete, itself included, stays until you approve.",
	Icon:  "trash",
	Tone:  "danger",
}, {
	ID:    approvalWorktreePostScript,
	Label: "Worktree post script approval",
	Hint:  "A worktree post script an assistant wants to set or delete under Settings › Projects stays as it is until you approve.",
	Icon:  "terminal-2",
	Tone:  "script",
}, {
	ID:    approvalForgeRetry,
	Label: "Pipeline retry approval",
	Hint:  "Failed jobs an assistant wants to run again on a forge stay as they are until you approve.",
	Icon:  "refresh",
	Tone:  "git",
}, {
	ID:    approvalForgeChange,
	Label: "Change request approval",
	Hint:  "A merge or pull request an assistant wants to open stays unopened until you approve.",
	Icon:  "git-pull-request",
	Tone:  "git",
}, {
	ID:    approvalForgePublish,
	Label: "Review comment approval",
	Hint:  "Line comments an assistant wants to publish on a forge stay unpublished until you approve.",
	Icon:  "message-plus",
	Tone:  "git",
}, {
	ID:    approvalForgeThread,
	Label: "Review thread approval",
	Hint:  "A reply or resolve an assistant wants on a forge's review thread waits until you approve.",
	Icon:  "message-reply",
	Tone:  "git",
}}

// approvalKey is where one kind is stored.
func approvalKey(id string) string { return "assistant-approval-" + id }

// ApprovalAsks is one kind's switch, read fresh on every action it guards. A
// store that is not there, which the handler tests build, asks.
func ApprovalAsks(store *settings.Store, id string) bool {
	return store == nil || store.Get(approvalKey(id)) != "off"
}

// setApprovalAsks stores one kind's switch.
func setApprovalAsks(store *settings.Store, id string, ask bool) {
	if store == nil {
		return
	}
	if ask {
		store.Delete(approvalKey(id))
		return
	}
	store.Set(approvalKey(id), "off")
}

func (s *Server) handleSettingsAssistantApprovals(c *gin.Context) {
	data := render.SettingsAssistantApprovalsData{
		Page:         s.page(c, "Settings", "settings"),
		SettingsNav:  s.settingsNav("assistant"),
		Section:      "approvals",
		AllowedTools: allowedToolRows(s.settings),
	}
	for _, kind := range approvalKinds {
		data.Approvals = append(data.Approvals, render.ApprovalRow{
			ID:    kind.ID,
			Label: kind.Label,
			Hint:  kind.Hint,
			Ask:   ApprovalAsks(s.settings, kind.ID),
		})
	}
	c.HTML(http.StatusOK, "settings_assistant_approvals.gohtml", data)
}

// handleSettingsAssistantApprovalsSave moves the switches the form carried.
// The hidden field in front of every switch is what makes an unticked box a
// posted value, and a kind the form did not post is left alone. A tool's
// Remove posts forget-tool alone, and that tool is asked about again.
func (s *Server) handleSettingsAssistantApprovalsSave(c *gin.Context) {
	if s.localCall(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": approvalLocalRefusal})
		return
	}
	if tool, ok := c.GetPostForm("forget-tool"); ok {
		forgetTool(s.settings, tool)
		if wantsJSON(c.Request) {
			c.JSON(http.StatusOK, gin.H{"message": toolRemoved})
			return
		}
		s.redirectWithFlash(c, assistantApprovalsSettingsPath, toolRemoved, "")
		return
	}
	for _, kind := range approvalKinds {
		if values := c.PostFormArray("approval-" + kind.ID); len(values) > 0 {
			setApprovalAsks(s.settings, kind.ID, values[len(values)-1] == "1")
		}
	}
	s.redirectWithFlash(c, assistantApprovalsSettingsPath, "Settings saved.", "")
}

// approvalLocalRefusal is what a local call reads when it tries to answer an
// approval or to move an approval switch: both are the user's word, given in a
// browser.
const approvalLocalRefusal = "Approvals are the user's to give, in the browser. Ask the user."

// composeActionsLocalRefusal is what a local call reads when it tries to
// change the compose commands: which of them ask first is the approval's
// ground, so they are the user's to configure, in the browser.
const composeActionsLocalRefusal = "The compose commands are the user's to configure, in the browser. Ask the user."

// assistantTimezoneKey holds the zone a new schedule is read in when nobody
// named one for it. It is stored and not derived so that a schedule keeps
// meaning what it said: the name is resolved once, onto the trigger, and
// moving this afterwards moves nothing that already stands.
const assistantTimezoneKey = "assistant-timezone"

// AssistantTimezone is the zone a new schedule falls back to and whether
// somebody stored it. Two sources, in this order: what was stored, then the
// zone this server runs in. A caller naming one of its own stands in front of
// both, which is the surface's business, not this one's. The stored name is
// checked before it is handed out: a zone that does not load any more would
// refuse every schedule made after it, and the server's own zone always does.
func AssistantTimezone(store *settings.Store) (string, bool) {
	if store != nil {
		if name, ok := store.Lookup(assistantTimezoneKey); ok {
			if _, err := assistant.LoadZone(name); err == nil {
				return name, true
			}
		}
	}
	return assistant.ServerZone(), false
}

// assistantZone is that default, for the surface that fills a create in.
func (s *Server) assistantZone() string {
	name, _ := AssistantTimezone(s.settings)
	return name
}

// rememberAssistantZone moves the stored default, and only an explicit choice
// moves it: the zone somebody picked in the form, which they saw, and the
// `timezone-set` command, which says where the user sits. What a turn passes
// on one trigger is that trigger's zone and nothing more, because a turn reads
// a zone out of a sentence for the user, and a choice somebody derived must
// never become everybody's default.
func (s *Server) rememberAssistantZone(c *gin.Context, chosen string) {
	if s.settings == nil || s.localCall(c) {
		return
	}
	name := strings.TrimSpace(chosen)
	if name == "" {
		return
	}
	if _, err := assistant.LoadZone(name); err != nil {
		return
	}
	if stored, ok := s.settings.Lookup(assistantTimezoneKey); ok && stored == name {
		return
	}
	s.settings.Set(assistantTimezoneKey, name)
}
