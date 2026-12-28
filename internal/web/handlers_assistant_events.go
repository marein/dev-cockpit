package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/notify"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// assistantTriggersPath is where the triggers live: the list, the two actions
// on them, and the path `dev-cockpit assistant trigger-new` posts to. One path
// for every assistant's triggers, like the jobs; which assistant one belongs
// to travels in the request and in the answer.
const assistantTriggersPath = "/assistants/triggers"

// handleAssistantTriggers serves the triggers of one assistant, as the
// fragment the page's aside pulls (`?assistant=<id>`) and as the JSON the
// `trigger-list` command reads. A call over the socket that names no assistant
// lists the caller's own, `all` everybody's. The global ones have an area of
// their own, see handleGlobalTriggers.
func (s *Server) handleAssistantTriggers(c *gin.Context) {
	// The form that makes a trigger and the one that changes it are this same
	// path asked for with `form`, the word the POST dispatches on: the create
	// dialog fetches it with modal=1 and gets the form alone, a plain browser
	// gets the page around it, and both post back here.
	if form := strings.TrimSpace(c.Query("form")); form != "" {
		s.assistantTriggerForm(c, form == "edit")
		return
	}
	// The zone alone, which is what `timezone-get` reads: a caller asking
	// where the user sits must not pay for the whole list to find out, and
	// the two sources stay apart here the way the list keeps them apart.
	if _, ok := c.GetQuery("timezone"); ok {
		zone, stored := AssistantTimezone(s.settings)
		c.JSON(http.StatusOK, gin.H{"timezone": zone, "stored": stored, "server": assistant.ServerZone()})
		return
	}
	owner := strings.TrimSpace(c.Query("assistant"))
	if owner == "" && s.localCall(c) {
		owner = s.callingAssistant(c)
	}
	if owner == "all" {
		owner = ""
	}
	all := listsAll(c)
	if wantsJSON(c.Request) {
		s.assistantTriggersJSON(c, owner, all)
		return
	}
	c.HTML(http.StatusOK, "assistant_triggers_list.gohtml", s.assistantTriggersData(render.Page{CSRFToken: s.csrfToken(c)}, owner, all))
}

// assistantTriggersJSON is what `trigger-list` reads: the rows the aside shows,
// narrowed by a word before the cap and capped the way the aside caps them,
// with what each of the two left out counted. The whole picture is behind the
// two flags and nothing is dropped in silence.
func (s *Server) assistantTriggersJSON(c *gin.Context, owner string, all bool) {
	since, err := querySince(c)
	if err != nil {
		s.assistantJobError(c, err)
		return
	}
	list, dropped, older := narrowTriggers(s.triggersOf(owner), c.Query("contains"), since, all)
	rows := make([]gin.H, 0, len(list))
	for _, trigger := range list {
		rows = append(rows, s.triggerRow(trigger, owner == ""))
	}
	files := ""
	if owner == assistant.GlobalOwner {
		files = s.triggerFolderPattern(list)
	}
	zone, stored := AssistantTimezone(s.settings)
	c.JSON(http.StatusOK, gin.H{
		"triggers": rows, "owners": owner == "", "dropped": dropped, "older": older,
		// What a schedule made now would be read in, and whether anybody said
		// so: a reader that has to pick a zone needs to know the difference
		// between a stored answer and this host's own setting.
		"timezone": zone, "timezoneStored": stored, "files": files,
	})
}

// triggerRow is one trigger as `trigger-list` and `trigger-show` print it.
func (s *Server) triggerRow(trigger assistant.Trigger, owners bool) gin.H {
	view := s.assistantTriggerView(trigger, owners)
	condition := gin.H{"kind": trigger.Condition.Kind(), "says": trigger.ConditionRun.Says(), "running": trigger.Checking()}
	if c := trigger.Condition; c != nil {
		condition["model"], condition["effort"] = c.Model, c.Effort
	}
	if run := trigger.ConditionRun; run != nil {
		condition["at"] = machineTime(run.At)
	}
	return gin.H{
		"id":           trigger.ID,
		"owner":        trigger.Owner,
		"ownerName":    s.assistantName(trigger.Owner),
		"name":         trigger.Name,
		"event":        assistant.EventOption{Source: trigger.Source, Kind: trigger.Kind}.Name(),
		"label":        view.Label,
		"where":        view.Where,
		"targets":      triggerTargets(trigger),
		"all":          trigger.All,
		"project":      trigger.Project,
		"branch":       trigger.Branch,
		"spec":         trigger.Spec,
		"timezone":     trigger.Timezone,
		"task":         trigger.Task,
		"model":        trigger.Model,
		"effort":       trigger.Effort,
		"coder":        trigger.CoderID,
		"once":         trigger.Once,
		"state":        view.State,
		"open":         view.Open,
		"fired":        trigger.Fired,
		"lastFiredAt":  machineTime(trigger.LastFiredAt),
		"nextAt":       machineTime(triggerNext(trigger)),
		"expiresAt":    machineTime(trigger.ExpiresAt),
		"batchSeconds": trigger.BatchSeconds,
		"pending":      trigger.Held(),
		"reacting":     trigger.Reacting(),
		"note":         trigger.Note,
		"answered":     trigger.Answered(),
		"condition":    condition,
	}
}

// spentTriggersShown bounds the spent tail of a trigger list, the number the
// closed jobs are capped at and for the same reason: a trigger that fired its
// one shot or ran past its expiry is history, it fires nothing again, and a
// host collects them for weeks while its task stays stored whole.
const spentTriggersShown = closedJobsShown

// triggersOf are the triggers a reading is about: one assistant's, every
// assistant's where no owner is named, or the global ones. All are sorted
// open first and then newest, so everything past the cap is the oldest
// spent history.
func (s *Server) triggersOf(owner string) []assistant.Trigger {
	if owner == "" {
		return s.assistants.Events().List()
	}
	if owner == assistant.GlobalOwner {
		list := s.assistants.Events().ListGlobal()
		assistant.SortTriggers(list)
		return list
	}
	return s.assistants.Events().ListOf(owner)
}

// narrowTriggers is the one reading both surfaces take: the word and the
// moment narrow before the cap, so they reach triggers the capped list never
// shows, and the spent tail is capped unless all lifts it. It answers the
// rows, how many the two filters left out and how many the cap held back.
func narrowTriggers(list []assistant.Trigger, contains string, since time.Time, all bool) (rows []assistant.Trigger, dropped, older int) {
	contains = strings.ToLower(strings.TrimSpace(contains))
	spent := 0
	for _, trigger := range list {
		if contains != "" && !triggerCarries(trigger, contains) {
			dropped++
			continue
		}
		// What moved since then: a trigger's UpdatedAt is written by every
		// fire, end, edit, pause and resume, which is what "what happened
		// yesterday" is asking about.
		if !since.IsZero() && trigger.UpdatedAt.Before(since) {
			dropped++
			continue
		}
		if !trigger.Open() {
			spent++
			if !all && spent > spentTriggersShown {
				older++
				continue
			}
		}
		rows = append(rows, trigger)
	}
	return rows, dropped, older
}

// querySince is the moment a reading is narrowed to, zero where a caller named
// none. What a person writes, a span back from now or a date, is read where
// the flag is typed (`parseSince` in the cli package) and the resolved moment
// is what travels, so there is one parser; a stamp this cannot read is refused
// rather than read as no filter at all, or a narrowed call would silently
// answer with everything.
func querySince(c *gin.Context) (time.Time, error) {
	raw := strings.TrimSpace(c.Query("since"))
	if raw == "" {
		return time.Time{}, nil
	}
	moment, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("The moment %q cannot be read: a caller sends what it resolved, an RFC 3339 stamp.", raw)
	}
	return moment, nil
}

// triggerCarries answers whether a word stands in what a reading of this
// trigger shows: its name, the event and where it listens, its task and what
// its last fire left. Compared case insensitively, the way `job-list
// --contains` compares, and it searches nothing behind the surface: a hit
// nobody can see is no hit.
func triggerCarries(trigger assistant.Trigger, contains string) bool {
	for _, field := range []string{
		trigger.Name,
		assistant.EventLabel(trigger.Source, trigger.Kind),
		triggerWhere(trigger),
		trigger.Project,
		trigger.Branch,
		trigger.Spec,
		trigger.Timezone,
		trigger.Task,
		trigger.Note,
		trigger.ConditionRun.Says(),
	} {
		if strings.Contains(strings.ToLower(field), contains) {
			return true
		}
	}
	return false
}

// handleTriggerCondition answers the condition of a trigger whole, an
// assistant's or a global one, which trigger-condition-show prints. The lists
// name only its kind and what an AI runs on.
func (s *Server) handleTriggerCondition(c *gin.Context) {
	trigger, ok := s.assistants.Events().Get(strings.TrimSpace(c.Param("id")))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "No trigger has that id."})
		return
	}
	answer := gin.H{"id": trigger.ID, "kind": trigger.Condition.Kind()}
	if trigger.Condition != nil {
		answer["script"], answer["question"] = trigger.Condition.Script, trigger.Condition.Question
	}
	c.JSON(http.StatusOK, answer)
}

// handleAssistantTriggersAction is the POST side of that path, dispatching on
// the hidden form field like every other form of the cockpit, serving the
// page's form and the assistant's own commands through the same handlers.
func (s *Server) handleAssistantTriggersAction(c *gin.Context) {
	switch strings.TrimSpace(c.PostForm("form")) {
	case "new":
		s.assistantTriggerNew(c)
	case "edit":
		s.assistantTriggerEdit(c)
	case "pause", "resume":
		s.assistantTriggerPause(c)
	case "remove":
		s.assistantTriggerDelete(c)
	case "timezone":
		s.assistantTimezoneStore(c)
	default:
		s.renderError(c, http.StatusBadRequest, "Unknown action", "That action isn't available on this page.")
	}
}

// assistantTriggerNew makes one trigger. Who it belongs to is decided the way a
// job's owner is (steerOwner): a turn is itself, the page names one. A global
// one belongs to nobody, see newTriggerOwner. Each coder target has to be a
// running coder, so the row can name it; a job target is checked by the reactor
// against the owner's jobs.
func (s *Server) assistantTriggerNew(c *gin.Context) {
	owner, by, err := s.newTriggerOwner(c)
	if err != nil {
		s.assistantJobError(c, err)
		return
	}
	spec, err := s.assistantTriggerSpec(c, assistant.Trigger{})
	if err != nil {
		s.triggerRefused(c, err)
		return
	}
	spec.Owner, spec.By = owner, by
	// A schedule that named no zone takes the one that is stored, else the one
	// this server runs in. Only a schedule carries one, and a zone on any other
	// event is refused, so nothing is filled in for those.
	if kind, err := assistant.ParseEventOption(spec.Event); err == nil && kind.Source == assistant.EventCron && strings.TrimSpace(spec.Timezone) == "" {
		spec.Timezone = s.assistantZone()
	}
	trigger, err := s.assistants.Events().Add(spec)
	if err != nil {
		s.triggerRefused(c, err)
		return
	}
	s.rememberAssistantZone(c, c.PostForm("timezone"))
	s.rememberTriggerModel(trigger)
	summary := s.assistantTriggerSummary(trigger)
	added := "Trigger added: " + summary + "."
	if trigger.Global() {
		added = "Global trigger added: " + summary + "."
	}
	if trigger.Global() && inFormModal(c) {
		s.createLanded(c, triggerPage(trigger), added, "")
		return
	}
	if s.formStayed(c, added) {
		return
	}
	if wantsJSON(c.Request) {
		// A global one answers what was stored. For an assistant's the model
		// is the trigger's own where it has one, and modelDefault
		// what a reaction would run on without the flag, the assistant default
		// the form's empty entry names: the owner's Triggers pick at the ring
		// where one stands, else the chat as it resolves now, so `trigger-new`
		// names the model in its added line only where the flag made a
		// difference; the effort the same way, read beside the trigger's own model.
		var without assistant.ModelPick
		if inst, err := s.assistants.Get(owner); err == nil {
			defaults := s.modelDefaults(inst.CoderID)
			without.Model = assistant.DefaultModelFor(assistant.RunReaction, inst.Summary, defaults)
			without.Effort = assistant.EffortFor(assistant.RunReaction, inst.Summary, assistant.ModelPick{Model: trigger.Model}, defaults)
		}
		var condition assistant.Condition
		if trigger.Condition != nil {
			condition = *trigger.Condition
		}
		files := ""
		if trigger.Global() {
			files = s.workspace.TriggerFiles(trigger.ID).FolderPath()
		}
		c.JSON(http.StatusOK, gin.H{
			"id": trigger.ID, "summary": summary, "state": string(trigger.State),
			"timezone": trigger.Timezone, "nextAt": machineTime(trigger.NextAt),
			"ignored": assistantTriggerIgnored(c, trigger), "model": trigger.Model, "modelDefault": without.Model,
			"effort": trigger.Effort, "effortDefault": without.Effort, "coder": trigger.CoderID,
			"condition": condition.Kind(), "conditionModel": condition.Model, "conditionEffort": condition.Effort, "files": files,
			"copied": assistant.CopiedFiles(spec.Files),
		})
		return
	}
	s.redirectWithFlash(c, triggerPage(trigger), added, "")
}

// rememberTriggerModel puts the models a trigger and its condition name into the
// repository of the coder it runs on, the way the ring's save does, so a name typed under Other… on
// the trigger form stands in every later list of that coder.
func (s *Server) rememberTriggerModel(trigger assistant.Trigger) {
	models, coderID := []string{trigger.Model}, trigger.CoderID
	if trigger.Condition != nil {
		models = append(models, trigger.Condition.Model)
	}
	if inst, err := s.assistants.Get(trigger.Owner); err == nil {
		coderID = inst.CoderID
	}
	for _, model := range models {
		if !trigger.Global() || model != assistant.ModelCLI {
			s.rememberModel(coderID, model)
		}
	}
}

// assistantTriggerEdit changes one, from the row's menu on the page or from
// `trigger-edit`. The user changes any, an assistant its own and the global
// ones, the rule the removal follows. The event is not read off the request
// here: the form's select is locked and posts nothing, and a caller that does
// name one is refused by the reactor unless it is the event the trigger already
// has.
func (s *Server) assistantTriggerEdit(c *gin.Context) {
	id := strings.TrimSpace(c.PostForm("id"))
	by, err := s.triggerChanger(c)
	if err != nil {
		s.assistantJobError(c, err)
		return
	}
	trigger, ok := s.assistants.Events().Get(id)
	if !ok {
		s.assistantJobError(c, noTrigger(c))
		return
	}
	spec, err := s.assistantTriggerSpec(c, trigger)
	if err != nil {
		s.triggerRefused(c, err)
		return
	}
	next, changed, err := s.assistants.Events().Edit(id, by, spec)
	if err != nil {
		s.triggerRefused(c, err)
		return
	}
	s.rememberAssistantZone(c, c.PostForm("timezone"))
	s.rememberTriggerModel(next)
	if s.formStayed(c, assistantTriggerChanged(changed)) {
		return
	}
	if wantsJSON(c.Request) {
		c.JSON(http.StatusOK, gin.H{
			"id": next.ID, "summary": s.assistantTriggerSummary(next), "changed": changed,
			"timezone": next.Timezone, "nextAt": machineTime(triggerNext(next)),
			"ignored": assistantTriggerIgnored(c, next),
		})
		return
	}
	s.redirectWithFlash(c, triggerPage(next), assistantTriggerChanged(changed), "")
}

// assistantTriggerChanged is the sentence a change is answered with, one
// wording for the flash and the toast; the line itself comes from the reactor.
func assistantTriggerChanged(changed string) string {
	if changed == "" {
		return "Nothing changed."
	}
	return "Changed: " + changed + "."
}

// assistantTriggerIgnored names a field the request carried that the trigger
// it made or changed has no use for, empty when it carried none. A schedule
// has no batch window, so one named on it is dropped rather than stored, and
// the answer says which field that was instead of leaving a caller to read the
// bound back. The page never produces one, its field is gone the moment a
// schedule is picked; a command names its flags without seeing the form.
func assistantTriggerIgnored(c *gin.Context, trigger assistant.Trigger) string {
	if trigger.Source == assistant.EventCron && strings.TrimSpace(c.PostForm("batch")) != "" {
		return "batch"
	}
	return ""
}

// assistantTriggerSummary is what a trigger is called in an answer: the same
// heading its row reads by, so a flash and a row never name it differently.
func (s *Server) assistantTriggerSummary(trigger assistant.Trigger) string {
	return s.assistantTriggerView(trigger, false).Heading
}

// triggerChanger is who changes a trigger, empty for the user.
func (s *Server) triggerChanger(c *gin.Context) (string, error) {
	if !s.localCall(c) {
		return "", nil
	}
	return s.actingCaller(c)
}

// noTrigger is what an id nobody has is answered with.
func noTrigger(c *gin.Context) error {
	if asksGlobal(c) {
		return errors.New(noGlobalTrigger)
	}
	return errors.New("No trigger has that id.")
}

// assistantTriggerPause pauses or resumes one trigger, from the page or from
// `trigger-pause` and `trigger-resume`. The user pauses any, an assistant its
// own and the global ones.
func (s *Server) assistantTriggerPause(c *gin.Context) {
	by, err := s.triggerChanger(c)
	if err != nil {
		s.assistantJobError(c, err)
		return
	}
	id := strings.TrimSpace(c.PostForm("id"))
	if _, ok := s.assistants.Events().Get(id); !ok {
		s.assistantJobError(c, noTrigger(c))
		return
	}
	trigger, changed, err := s.assistants.Events().SetPaused(id, by, strings.TrimSpace(c.PostForm("form")) == "pause")
	if err != nil {
		s.assistantJobError(c, err)
		return
	}
	if wantsJSON(c.Request) {
		c.JSON(http.StatusOK, gin.H{
			"id": trigger.ID, "changed": changed,
			"timezone": trigger.Timezone, "nextAt": machineTime(triggerNext(trigger)),
		})
		return
	}
	message := "The trigger is resumed."
	if trigger.Paused() {
		message = "The trigger is paused."
	}
	s.redirectWithFlash(c, triggerPage(trigger), message, "")
}

// assistantTriggerDelete removes one trigger, from the page or from
// `trigger-delete`. The user removes any, an assistant its own and the global
// ones.
func (s *Server) assistantTriggerDelete(c *gin.Context) {
	id := strings.TrimSpace(c.PostForm("id"))
	by, err := s.triggerChanger(c)
	if err != nil {
		s.assistantJobError(c, err)
		return
	}
	trigger, ok := s.assistants.Events().Get(id)
	if !ok {
		s.assistantJobError(c, noTrigger(c))
		return
	}
	if err := s.assistants.Events().Remove(id, by); err != nil {
		s.assistantJobError(c, err)
		return
	}
	back, message := triggerPage(trigger), "The trigger is removed."
	if trigger.Global() {
		// Nobody is left to hear how these end, see deleteAssistant.
		s.approvals.DeclineOwner(trigger.ID)
		s.docker.Disown(trigger.ID)
		s.notifier.MarkTargetRead(notify.TriggerTarget(trigger.ID))
		s.searchDrafts.Delete(triggerKind.workspaceKey(trigger.ID))
		s.trust.Forget(triggerKind.workspaceKey(trigger.ID))
		back, message = GlobalTriggersPath, "The global trigger is deleted."
	}
	if wantsJSON(c.Request) {
		c.JSON(http.StatusOK, gin.H{"id": id, "removed": true})
		return
	}
	s.redirectWithFlash(c, back, message, "")
}

// assistantTimezoneStore stores the zone new schedules start on. It is an
// action of its own and not a flag on a trigger, because the two say different
// things: a zone on one trigger is that trigger's, while this says where the
// user sits, and only they may say that. The form's select and the CLI's
// `timezone-set` are the two ways to it, and `--tz` is never one.
func (s *Server) assistantTimezoneStore(c *gin.Context) {
	name := strings.TrimSpace(c.PostForm("timezone"))
	if _, err := assistant.LoadZone(name); err != nil {
		s.assistantJobError(c, err)
		return
	}
	if s.settings != nil {
		s.settings.Set(assistantTimezoneKey, name)
	}
	if wantsJSON(c.Request) {
		c.JSON(http.StatusOK, gin.H{"timezone": name})
		return
	}
	s.redirectWithFlash(c, "/assistants", "New schedules are read in "+name+".", "")
}

// assistantTriggersData is the model of the fragment on page: one assistant's
// triggers and what its form offers, or everybody's when no owner is named.
func (s *Server) assistantTriggersData(page render.Page, owner string, all bool) render.AssistantTriggersData {
	triggers, _, older := narrowTriggers(s.triggersOf(owner), "", time.Time{}, all)
	data := render.AssistantTriggersData{
		Page:   page,
		Owner:  owner,
		URL:    assistantTriggersPath,
		Owners: owner == "",
		Older:  older,
	}
	runs := s.coderRuns()
	for _, trigger := range triggers {
		view := s.assistantTriggerView(trigger, owner == "")
		view.Stopped = view.TargetURL != "" && runs[trigger.Targets[0].Terminal] == coderStopped
		if view.Open {
			data.Open++
		}
		data.Triggers = append(data.Triggers, view)
	}
	return data
}
