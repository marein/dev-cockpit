package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/askpass"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/markdown"
	"github.com/marein/dev-cockpit/internal/notify"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// GlobalTriggersPath is the area of the global triggers: its entry, the list
// and the actions on them, and where `trigger-new --global` posts to.
const GlobalTriggersPath = "/triggers"

const noGlobalTrigger = "There is no such global trigger."

// GlobalTriggerURL is the page of a global trigger, on one of its answers
// where one is named.
func GlobalTriggerURL(id, answer string) string {
	page := GlobalTriggersPath + "/" + url.PathEscape(id)
	if answer == "" {
		return page
	}
	return page + "#message-" + url.PathEscape(answer)
}

// triggerPage is where a request that changed a trigger lands: the thread of
// its assistant, or the trigger's own page for a global one.
func triggerPage(trigger assistant.Trigger) string {
	if trigger.Global() {
		return GlobalTriggerURL(trigger.ID, "")
	}
	return "/assistants/" + trigger.Owner
}

// asksGlobal reports whether a request is about the global triggers.
func asksGlobal(c *gin.Context) bool { return c.FullPath() == GlobalTriggersPath }

// newTriggerOwner is who a new trigger belongs to: nobody for a global one,
// else the one steerOwner names. Over the socket a global one still takes a
// caller, by, whose coder and model stand in for what the call does not name.
func (s *Server) newTriggerOwner(c *gin.Context) (owner, by string, err error) {
	if !asksGlobal(c) {
		owner, err = s.steerOwner(c)
		return owner, "", err
	}
	if s.localCall(c) {
		if by, err = s.actingCaller(c); err != nil {
			return "", "", err
		}
	}
	return assistant.GlobalOwner, by, nil
}

// handleGlobalTriggers answers the area's own address: one of its forms, the
// list `trigger-list --global` reads, or the trigger looked at last, the way
// handleAssistantsEntry answers for the assistants. Without any trigger the
// area opens on itself.
func (s *Server) handleGlobalTriggers(c *gin.Context) {
	if form := strings.TrimSpace(c.Query("form")); form != "" {
		s.assistantTriggerForm(c, form == "edit")
		return
	}
	if wantsJSON(c.Request) {
		s.assistantTriggersJSON(c, assistant.GlobalOwner, listsAll(c))
		return
	}
	c.Header("Cache-Control", "no-store")
	if id := s.triggerEntryTarget(); id != "" {
		c.Redirect(http.StatusSeeOther, GlobalTriggerURL(id, ""))
		return
	}
	c.HTML(http.StatusOK, "global_triggers.gohtml", s.globalTriggersCtx(s.page(c, "Global triggers", "triggers"), GlobalTriggersPath))
}

// triggerEntryTarget names the trigger the area opens: the one looked at last
// that is still there, else the first row of the list.
func (s *Server) triggerEntryTarget() string {
	list := s.assistants.Events().ListGlobal()
	for _, id := range s.triggerRecent.Names() {
		if slices.ContainsFunc(list, func(t assistant.Trigger) bool { return t.ID == id }) {
			return id
		}
	}
	if len(list) == 0 {
		return ""
	}
	return list[0].ID
}

// globalTriggersCtx is the list column beside the page at path, on the page
// and in the phone's sheet.
func (s *Server) globalTriggersCtx(page render.Page, path string) render.GlobalTriggersData {
	data := render.GlobalTriggersData{Page: page, Path: path, NewURL: triggerFormURL(GlobalTriggersPath, ""), Examples: triggerExampleRows()}
	unread := s.notifier.UnreadTargets()
	asking := map[string]bool{}
	for _, a := range s.approvals.Waiting() {
		asking[a.Owner] = true
	}
	for _, trigger := range s.assistants.Events().ListGlobal() {
		row := s.globalTriggerRow(trigger)
		row.News = unread[row.Target]
		row.Asks = asking[trigger.ID]
		row.Active = path == row.URL || strings.HasPrefix(path, row.URL+"/")
		data.Rows = append(data.Rows, row)
	}
	return data
}

// globalTriggerRow is one global trigger with the newest answer of its history.
// The message about a failed condition is none, the row's condition says it for
// as long as it holds.
func (s *Server) globalTriggerRow(trigger assistant.Trigger) render.GlobalTriggerRow {
	row := render.GlobalTriggerRow{
		Trigger: s.assistantTriggerView(trigger, false),
		URL:     GlobalTriggerURL(trigger.ID, ""),
		Target:  notify.TriggerTarget(trigger.ID),
	}
	kept := s.assistants.Events().History(trigger.ID)
	for _, m := range slices.Backward(kept) {
		if m.IsNote() || (m.Origin != nil && m.Origin.ConditionFailed) {
			continue
		}
		row.Answer, _ = markdown.Excerpt(s.workspace.TriggerFiles(trigger.ID).LinkSpaces(m.Content), assistant.PreviewRunes)
		row.AnsweredAt = machineTime(m.CreatedAt)
		if m.Error != "" {
			row.Answer, row.Failed = m.Error, true
		}
		break
	}
	return row
}

// handleGlobalTrigger shows one global trigger with the history it keeps, the
// newest first. The page pulls what moved with after, the newest entry it
// holds, and gets what came since. Like an assistant's page it marks nothing
// read, a window in the background may have loaded it: the browser reads the
// news of what it shows.
func (s *Server) handleGlobalTrigger(c *gin.Context) {
	if wantsJSON(c.Request) {
		s.globalTriggerJSON(c)
		return
	}
	trigger, ok := s.assistants.Events().Global(strings.TrimSpace(c.Param("id")))
	if !ok {
		s.renderError(c, http.StatusNotFound, "Global trigger not found", noGlobalTrigger)
		return
	}
	if after, pull := c.GetQuery("after"); pull {
		c.HTML(http.StatusOK, "global_trigger_body.gohtml", s.globalTriggerData(trigger, after))
		return
	}
	s.triggerRecent.Touch(trigger.ID)
	data := s.globalTriggerData(trigger, "")
	data.Page = s.page(c, data.Trigger.Heading+" - Global trigger", "triggers")
	data.Ctx = s.globalTriggersCtx(data.Page, data.URL)
	c.HTML(http.StatusOK, "global_trigger.gohtml", data)
}

// triggerFolder is the path of the folder for the files of a global trigger. It
// makes a missing folder and is empty if that fails, so a path it returns exists.
func (s *Server) triggerFolder(id string) string {
	if err := s.assistants.Events().EnsureWorkdir(id); err != nil {
		return ""
	}
	return s.workspace.TriggerFiles(id).FolderPath()
}

// triggerFolderPattern is one path for all of list, with <id> in place of the
// id. It is empty if one of the folders cannot be made.
func (s *Server) triggerFolderPattern(list []assistant.Trigger) string {
	for _, trigger := range list {
		if s.triggerFolder(trigger.ID) == "" {
			return ""
		}
	}
	return s.workspace.TriggerFolderPattern()
}

// globalTriggerJSON is what `trigger-show` reads: the row `trigger-list` prints
// and the history, windowed and cut the way `assistant-show` reads a thread.
func (s *Server) globalTriggerJSON(c *gin.Context) {
	trigger, ok := s.assistants.Events().Get(strings.TrimSpace(c.Param("id")))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "There is no trigger with that id, trigger-list --global lists the global ones."})
		return
	}
	if !trigger.Global() {
		c.JSON(http.StatusNotFound, gin.H{"error": "That trigger belongs to an assistant. Its answers land in that assistant's thread, read them there: assistant-show " + trigger.Owner + "."})
		return
	}
	entries, budget, ok := transcriptWindow(c)
	if !ok {
		return
	}
	shown, dropped, total := s.assistants.Events().ReadHistory(trigger.ID, c.Query("contains"), entries, budget)
	messages := make([]gin.H, 0, len(shown))
	for _, m := range shown {
		messages = append(messages, gin.H{
			"note":      m.IsNote(),
			"content":   m.Content,
			"createdAt": m.CreatedAt,
			"headline":  m.Occasion(),
			"state":     string(m.State),
			"error":     m.Error,
		})
	}
	c.JSON(http.StatusOK, gin.H{
		"trigger":       s.triggerRow(trigger, false),
		"files":         s.triggerFolder(trigger.ID),
		"messages":      messages,
		"messageCount":  total,
		"dropped":       dropped,
		"reactingFor":   trigger.ReactingFor(),
		"reactingSince": machineTime(trigger.ReactingSince),
	})
}

// globalTriggerData is that page without its shell. The history holds every
// entry's id and renders the ones newer than after, all of them where it is
// not kept any more.
func (s *Server) globalTriggerData(trigger assistant.Trigger, after string) render.GlobalTriggerData {
	kept := s.assistants.Events().History(trigger.ID)
	data := render.GlobalTriggerData{
		Trigger:   s.assistantTriggerView(trigger, false),
		URL:       GlobalTriggerURL(trigger.ID, ""),
		ListURL:   GlobalTriggersPath,
		Approvals: s.triggerApprovals(trigger.ID),
	}
	if trigger.Reacting() && trigger.Turn != nil {
		data.Reacting = trigger.ReactingFor()
		data.ReactingSince = machineTime(trigger.ReactingSince)
	}
	for _, m := range slices.Backward(kept) {
		data.Kept = append(data.Kept, m.ID)
	}
	fresh := kept[slices.IndexFunc(kept, func(m assistant.Message) bool { return m.ID == after })+1:]
	data.Entries = s.globalTriggerEntries(trigger, fresh)
	return data
}

// globalTriggerEntries renders entries of a history as the assistants' bubbles,
// the newest first. The page's title is the trigger's name already, so an answer
// is headed by what fired it. The newest answer and what came after it stand
// open, the ones before fold behind their preview.
func (s *Server) globalTriggerEntries(trigger assistant.Trigger, entries []assistant.Message) []render.AssistantMessageView {
	media := chatMedia{files: s.workspace.TriggerFiles(trigger.ID), base: GlobalTriggerURL(trigger.ID, "") + "/media/", lazy: true}
	views := make([]render.AssistantMessageView, 0, len(entries))
	open := true
	for _, m := range slices.Backward(entries) {
		view := s.messageView(trigger.ID, m, false, false, "", GlobalTriggerURL(trigger.ID, ""), media)
		view.AudioURL = ""
		if view.Origin != nil {
			view.Origin.Headline = m.Origin.Occasion()
			view.Origin.Failed = view.Failed
		}
		for _, note := range []*render.AssistantNoteView{view.Note, view.Origin} {
			if note != nil {
				note.Rest = note.Rest && !open
				note.Unfolded = false
			}
		}
		open = open && m.IsNote()
		views = append(views, view)
	}
	linkChatViews(views, s.mediaPathLinker(media).linkedText)
	var coders []string
	for _, running := range s.runningCoders() {
		coders = append(coders, running.ID)
	}
	linkChatViews(views, newCoderLinker(coders, "").linkedText)
	return views
}

// triggerApprovals are the questions of a global trigger that wait for the
// user, the oldest first, each as the dialog gets it.
func (s *Server) triggerApprovals(id string) []string {
	asked := map[string]gitPromptView{}
	for _, view := range s.gitPromptViews() {
		asked[view.Key] = view
	}
	var out []string
	for _, a := range s.approvals.Waiting() {
		view, ok := asked[askpass.ApprovalKey(a.ID)]
		if a.Owner != id || !ok {
			continue
		}
		if question, err := json.Marshal(view); err == nil {
			out = append(out, string(question))
		}
	}
	return out
}

// handleGlobalTriggerMedia serves a file out of a global trigger's workspace,
// where its answers link to. A page a reaction wrote opens on the cockpit's own
// origin, so it is sandboxed and runs no script there.
func (s *Server) handleGlobalTriggerMedia(c *gin.Context) {
	trigger, ok := s.assistants.Events().Global(c.Param("id"))
	if !ok {
		c.String(http.StatusNotFound, noGlobalTrigger)
		return
	}
	if err := serveWorkspaceFile(c, s.workspace.TriggerFiles(trigger.ID), strings.TrimPrefix(c.Param("path"), "/"), true); err != nil {
		c.String(http.StatusNotFound, err.Error())
	}
}
