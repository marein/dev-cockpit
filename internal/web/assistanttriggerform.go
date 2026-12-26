package web

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/forge"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// assistantTriggerForm is the one form of both ways in, rendered on the stand
// it opens: empty for a new trigger, this job's terminal on job done for one
// begun on a steered coder's row, and everything a trigger holds for one that
// is changed. Nothing fills a form in the browser, so there is one reading of
// a stand and it is the server's.
func (s *Server) assistantTriggerForm(c *gin.Context, edit bool) {
	s.renderTriggerForm(c, edit, nil)
}

// triggerRefused answers a trigger the reactor turned down. The page renders
// its form again with what was sent. The dialog and a command hear it as JSON,
// which leaves what was typed where it stands and names the field it is about.
func (s *Server) triggerRefused(c *gin.Context, err error) {
	if !wantsJSON(c.Request) && !inFormModal(c) {
		s.renderTriggerForm(c, strings.TrimSpace(c.PostForm("form")) == "edit", err)
		return
	}
	answer := gin.H{"error": err.Error()}
	if field := refusedField(err); field != "" {
		answer["field"] = field
	}
	c.JSON(http.StatusBadRequest, answer)
}

// renderTriggerForm renders that form, over what the request posted where the
// post was refused.
func (s *Server) renderTriggerForm(c *gin.Context, edit bool, refused error) {
	ask := c.Query
	if refused != nil {
		ask = c.PostForm
	}
	data := render.AssistantTriggerFormData{
		Modal:     inFormModal(c),
		Owner:     strings.TrimSpace(ask("assistant")),
		Global:    asksGlobal(c),
		URL:       assistantTriggersPath,
		Event:     assistant.EventCron,
		MaxName:   assistant.MaxTriggerNameRunes,
		MaxBranch: forge.MaxBranch,
		Mode:      triggerMode(false),
		Batch:     int(assistant.DefaultTriggerBatch / time.Second),
		// A new trigger expires never, which is what the select says over an
		// empty number; a unit is picked the moment somebody wants one.
		UntilUnit: triggerNoExpiry,
		// The zone a schedule made here would be read in: the stored default,
		// else this server's own. A change of it saves the new one as the
		// default, which is what makes this field the one way to move it in
		// the browser.
		Timezone: s.assistantZone(),
	}
	// A picked terminal the lists no longer offer is still one this trigger
	// waits for, so it rides along instead of being dropped by a save.
	picked := map[string]string{}
	if edit {
		trigger, ok := s.assistants.Events().Get(strings.TrimSpace(ask("id")))
		if !ok || !trigger.Open() || (refused == nil && trigger.Global() != data.Global) {
			title, message := "Trigger not found", "That trigger is gone or has already been spent."
			if data.Global {
				title, message = "Global trigger not found", "That global trigger is gone or has already been spent."
			}
			s.renderError(c, http.StatusNotFound, title, message)
			return
		}
		data.Edit, data.Owner, data.Global = trigger.ID, trigger.Owner, trigger.Global()
		data.Event = assistant.EventOption{Source: trigger.Source, Kind: trigger.Kind}.Name()
		data.Name = trigger.Name
		data.Task, data.Spec, data.Once = trigger.Task, trigger.Spec, trigger.Once
		data.Project, data.Branch = trigger.Project, trigger.Branch
		data.CoderID, data.Model.Current, data.Effort.Current = trigger.CoderID, trigger.Model, trigger.Effort
		data.Timezone = trigger.Timezone
		data.Mode = triggerMode(trigger.All)
		data.Condition.Kind = trigger.Condition.Kind()
		if trigger.Condition != nil {
			data.Condition.Script, data.Condition.Question = trigger.Condition.Script, trigger.Condition.Question
			data.Condition.Model.Current, data.Condition.Effort.Current = trigger.Condition.Model, trigger.Condition.Effort
		}
		data.Batch = trigger.BatchSeconds
		data.Until = machineTime(trigger.ExpiresAt)
		data.UntilCount, data.UntilUnit = triggerSpan(trigger.ExpiresAt, time.Now())
		for _, t := range trigger.Targets {
			picked[t.Terminal] = t.Name
		}
	}
	if data.Global {
		data.Owner, data.URL = assistant.GlobalOwner, GlobalTriggersPath
	}
	data.Condition = conditionForm(data.Condition)
	if refused != nil {
		postedTrigger(c, &data, picked)
		if field := refusedField(refused); field != "" {
			data.Condition.Errors = map[string]string{field: refused.Error()}
		} else {
			data.Error = refused.Error()
		}
	}
	// A trigger begun on a steered coder's row: the thought is "when this one
	// is done, then", so the form opens on that job and the task is all that
	// is left to type.
	if job := strings.TrimSpace(ask("job")); job != "" && !edit {
		data.Event = assistant.EventOption{Source: assistant.EventJob, Kind: string(assistant.JobDone)}.Name()
		data.Once, picked[job] = true, ""
	}
	if data.Global && !edit && refused == nil {
		fillTriggerExample(&data, ask("example"))
	}
	// The model select offers what the owner's coder offers, with the empty
	// entry naming the assistant default as it resolves now, the owner's
	// Triggers pick at the ring, else its chat, stored as nothing: a trigger
	// left on it runs on that default as it stands at fire time. The effort
	// select beside it reads the same way over the coder's levels.
	repo := coder.ModelRepositoryFor(nil)
	var resolved assistant.ModelPick
	var levels []string
	var takes bool
	if inst, err := s.assistants.Get(data.Owner); err == nil {
		repo = s.coderModelRepository(inst.CoderID)
		levels, takes = s.coderEfforts(inst.CoderID)
		defaults := s.modelDefaults(inst.CoderID)
		resolved.Model = assistant.DefaultModelFor(assistant.RunReaction, inst.Summary, defaults)
		resolved.Effort = assistant.DefaultEffortFor(assistant.RunReaction, inst.Summary, defaults)
	}
	if data.Global {
		repo = s.globalPicks(c, &data)
	} else {
		data.Model = modelPick("model", data.Model.Current, assistantDefaultLabel(resolved.Model), repo)
		data.Effort = effortPick("effort", data.Effort.Current, assistantDefaultLabel(resolved.Effort), data.Model.Current, levels, takes)
		conditionPicks(&data.Condition, false, repo, levels, takes)
	}
	data.ModelNote = repo.Note()
	data.Events = triggerEvents(data.Global)
	for _, job := range s.triggerJobs(data.Owner) {
		data.Jobs = append(data.Jobs, render.AssistantTriggerTarget{Terminal: job.Terminal, Name: job.Name, Project: job.Project, Picked: inTargets(picked, job.Terminal)})
	}
	for _, m := range s.coders {
		for _, running := range m.Snapshot().Running {
			data.Coders = append(data.Coders, render.AssistantTriggerTarget{
				Terminal: running.Identifier,
				Name:     running.Name,
				Project:  s.projects.ProjectNameFor(running.CWD),
				Picked:   inTargets(picked, running.Identifier),
			})
		}
	}
	for name := range s.forgeByProject(s.projects.List()) {
		data.Projects = append(data.Projects, name)
	}
	if data.Project != "" && !slices.Contains(data.Projects, data.Project) {
		data.Projects = append(data.Projects, data.Project)
	}
	slices.Sort(data.Projects)
	data.Jobs = withStale(data.Jobs, picked, assistant.EventJob, data.Event)
	data.Coders = withStale(data.Coders, picked, assistant.EventCoder, data.Event)
	data.Return = "/assistants/" + data.Owner
	if data.Global {
		data.Return = GlobalTriggersPath
		if edit {
			data.Return = GlobalTriggerURL(data.Edit, "")
		}
	}
	if data.Modal {
		c.HTML(http.StatusOK, "assistant_trigger_form.gohtml", data)
		return
	}
	area := "assistants"
	if data.Global {
		area = "triggers"
	}
	data.Page = s.page(c, data.Heading(), area)
	status := http.StatusOK
	if refused != nil {
		status = http.StatusBadRequest
	}
	c.HTML(status, "assistant_trigger_new.gohtml", data)
}

// triggerEventGroups is the order of the form's event select, the CLI keeps
// the one of assistant.EventOptions.
var triggerEventGroups = []struct {
	label   string
	sources []string
}{
	{"", []string{assistant.EventCron}},
	{"Jobs and coders", []string{assistant.EventJob, assistant.EventCoder}},
	{"Compose", []string{assistant.EventCompose}},
	{"Forge", []string{assistant.EventForge}},
}

func triggerEvents(global bool) []render.AssistantEventGroup {
	groups := make([]render.AssistantEventGroup, 0, len(triggerEventGroups))
	for _, g := range triggerEventGroups {
		group := render.AssistantEventGroup{Label: g.label}
		for _, k := range assistant.EventOptions {
			if slices.Contains(g.sources, k.Source) {
				group.Events = append(group.Events, render.AssistantEventOption{Name: k.Name(), Source: k.Source, Label: k.Label, Help: k.HelpFor(global)})
			}
		}
		groups = append(groups, group)
	}
	return groups
}

// postedTrigger puts a form's stand on what a refused post carried.
func postedTrigger(c *gin.Context, data *render.AssistantTriggerFormData, picked map[string]string) {
	if event := strings.TrimSpace(c.PostForm("event")); event != "" {
		data.Event = event
	}
	data.Name, data.Task, data.Spec = c.PostForm("name"), c.PostForm("task"), c.PostForm("spec")
	data.Project, data.Branch = c.PostForm("project"), c.PostForm("branch")
	data.Model.Current, data.Effort.Current = c.PostForm("model"), c.PostForm("effort")
	data.CoderID = strings.TrimSpace(c.PostForm("coder"))
	data.Condition.Kind = strings.TrimSpace(c.PostForm("condition"))
	if script, ok := c.GetPostForm(conditionScriptField); ok {
		data.Condition.Script = script
	}
	data.Condition.Question = c.PostForm(conditionQuestionField)
	data.Condition.Model.Current, data.Condition.Effort.Current = c.PostForm(conditionModelField), c.PostForm(conditionEffortField)
	if zone := c.PostForm("timezone"); zone != "" {
		data.Timezone = zone
	}
	data.Mode = triggerMode(c.PostForm("mode") == "all")
	data.Once = slices.Contains(c.PostFormArray("once"), "on")
	if batch, err := strconv.Atoi(c.PostForm("batch")); err == nil {
		data.Batch = batch
	}
	data.Until, data.UntilUnit = "", c.PostForm("untilUnit")
	data.UntilCount, _ = strconv.Atoi(c.PostForm("until"))
	for terminal := range picked {
		if !slices.Contains(c.PostFormArray("terminal"), terminal) {
			delete(picked, terminal)
		}
	}
	for _, terminal := range c.PostFormArray("terminal") {
		if _, ok := picked[terminal]; !ok && terminal != "" {
			picked[terminal] = ""
		}
	}
}

// triggerJobs are the open jobs a trigger of that owner may name: its
// assistant's, or everybody's for a global one.
func (s *Server) triggerJobs(owner string) []assistant.Job {
	if owner != assistant.GlobalOwner {
		return s.watcher.OpenJobs(owner)
	}
	return slices.DeleteFunc(s.watcher.List(), func(job assistant.Job) bool { return !job.State.Open() })
}

// globalPicks puts the coder, the model and the effort of a global trigger on
// its form, each as it is stored. A new one, and one that moves to the coder
// the query names, starts on what the triggers of a new assistant on that coder
// would run on. A stored coder that is not installed right now stands as an
// entry of its own, so a save never drops it silently.
func (s *Server) globalPicks(c *gin.Context, data *render.AssistantTriggerFormData) coder.ModelRepository {
	if id, ok := c.GetQuery("coder"); ok && id != data.CoderID {
		data.CoderID, data.Model.Current, data.Effort.Current = strings.TrimSpace(id), "", ""
		data.Condition.Model.Current, data.Condition.Effort.Current = "", ""
	}
	coders := s.assistants.Coders()
	if data.CoderID == "" {
		data.CoderID = s.assistantDefaultCoderID(coders)
	}
	if data.Model.Current == "" {
		_, pick := s.assistants.GlobalPick(data.CoderID)
		data.Model.Current = pick.Model
	}
	known := data.CoderID == ""
	for _, co := range coders {
		known = known || co.ID == data.CoderID
		data.Coder = append(data.Coder, render.AssistantModelOption{Value: co.ID, Label: render.CoderLabel(co.ID), Selected: co.ID == data.CoderID})
	}
	if !known {
		data.Coder = append(data.Coder, render.AssistantModelOption{Value: data.CoderID, Label: data.CoderID, Selected: true})
	}
	repo := s.coderModelRepository(data.CoderID)
	levels, takes := s.coderEfforts(data.CoderID)
	data.Model = requiredModelPick("model", data.Model.Current, repo)
	data.Effort = effortPick("effort", data.Effort.Current, modelDefaultLabel(""), data.Model.Current, levels, takes)
	conditionPicks(&data.Condition, true, repo, levels, takes)
	return repo
}

// triggerFormURL is the address of the form under path that makes a trigger,
// or of the one that changes it.
func triggerFormURL(path, id string) string {
	if id == "" {
		return path + "?form=new"
	}
	return path + "?form=edit&id=" + url.QueryEscape(id)
}

// triggerNoExpiry is the entry the form's unit select carries for a trigger
// that expires never. It stands among the units because it answers the same
// question, how long, and it is the word `--until` takes for none, so one
// reading serves the form and the command.
const triggerNoExpiry = "never"

// triggerSpan is the expiry as the form's two fields stand on it: how long the
// trigger has left, and the unit that keeps that number whole. What is stored
// is a moment while the field asks for a span from now, so an edit that moves
// something else re-posts what is left and the expiry keeps meaning what the
// field says. The largest unit the number divides into wins, so 90 minutes
// reads as 90 minutes and never as 1.5 hours, and a trigger that expires
// never, or whose moment has passed, answers zero with the select on No
// expiry, which is the empty number the element greys out.
func triggerSpan(until, now time.Time) (int, string) {
	left := until.Sub(now)
	if until.IsZero() || left <= 0 {
		return 0, triggerNoExpiry
	}
	minutes := int((left + 30*time.Second) / time.Minute)
	if minutes < 1 {
		minutes = 1
	}
	if minutes%(24*60) == 0 {
		return minutes / (24 * 60), "d"
	}
	if minutes%60 == 0 {
		return minutes / 60, "h"
	}
	return minutes, "m"
}

func inTargets(picked map[string]string, terminal string) bool {
	_, ok := picked[terminal]
	return ok
}

// withStale appends the picked terminals the offered list does not hold, so a
// coder that stopped or a job that closed stays picked and a save keeps it.
// Only the select the event actually posts gets them.
func withStale(offered []render.AssistantTriggerTarget, picked map[string]string, source, event string) []render.AssistantTriggerTarget {
	if kind, err := assistant.ParseEventOption(event); err != nil || kind.Source != source {
		return offered
	}
	for terminal, name := range picked {
		if slices.ContainsFunc(offered, func(t render.AssistantTriggerTarget) bool { return t.Terminal == terminal }) {
			continue
		}
		if name == "" {
			name = terminal
		}
		offered = append(offered, render.AssistantTriggerTarget{Terminal: terminal, Name: name, Picked: true})
	}
	return offered
}
