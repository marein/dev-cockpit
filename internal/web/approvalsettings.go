package web

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/settings"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// settingsApprovalsPath is the approvals section of the settings: one switch
// per kind of approval, each saying for every assistant and global trigger
// whether that kind of action waits for the user.
const settingsApprovalsPath = "/settings/approvals"

// An approval is one kind of action an assistant or a global trigger may only
// take once the user said yes. Each kind is one entry of approvalKinds and one key in the
// settings store, assistant-approval-<id>, on until it is switched off: the
// key is read against "off", so an install that never saved it asks, and
// switching it on again removes the key rather than storing a copy of the
// default. A new kind is one more entry, the page and the save read the list,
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

// approvalTagDelete is whether a project tag delete an assistant asks for
// waits for the user's approval.
const approvalTagDelete = "tag-delete"

// approvalTagMerge is whether a project tag merge an assistant asks for waits
// for the user's approval.
const approvalTagMerge = "tag-merge"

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
}, {
	ID:    approvalTagDelete,
	Label: "Tag delete approval",
	Hint:  "A project tag an assistant wants to delete stays until you approve.",
	Icon:  "trash",
	Tone:  "danger",
}, {
	ID:    approvalTagMerge,
	Label: "Tag merge approval",
	Hint:  "Project tags an assistant wants to merge stay separate until you approve.",
	Icon:  "arrow-merge",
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

func (s *Server) handleSettingsApprovals(c *gin.Context) {
	data := render.SettingsApprovalsData{
		Page:         s.page(c, "Settings", "settings"),
		SettingsNav:  s.settingsNav("approvals"),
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
	c.HTML(http.StatusOK, "settings_approvals.gohtml", data)
}

// handleSettingsApprovalsSave moves the switches the form carried.
// The hidden field in front of every switch is what makes an unticked box a
// posted value, and a kind the form did not post is left alone. A tool's
// Remove posts forget-tool alone, and that tool is asked about again.
func (s *Server) handleSettingsApprovalsSave(c *gin.Context) {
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
		s.redirectWithFlash(c, settingsApprovalsPath, toolRemoved, "")
		return
	}
	for _, kind := range approvalKinds {
		if values := c.PostFormArray("approval-" + kind.ID); len(values) > 0 {
			setApprovalAsks(s.settings, kind.ID, values[len(values)-1] == "1")
		}
	}
	s.redirectWithFlash(c, settingsApprovalsPath, "Settings saved.", "")
}

// approvalLocalRefusal is what a local call reads when it tries to answer an
// approval or to move an approval switch: both are the user's word, given in a
// browser.
const approvalLocalRefusal = "Approvals are the user's to give, in the browser. Ask the user."
