package web

import (
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/ollama"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// The models an assistant's turns run on are picked at the ring button in the
// composer row: one for the chat, one for the checks of its steered jobs and
// one for the reactions of its triggers, each out of the list the coder's
// repository offers or typed past it. What a turn really gets is
// assistant.ModelFor's answer: for the chat the pick, else the coder's start
// default, else empty, the CLI's own default, which is what every turn ran
// on before a model could be picked;
// for a check the pick, else what the chat resolves to when the check starts,
// the ring's chat pick included, and nothing else; for a reaction the
// trigger's own model, else the ring's Triggers pick, else the chat the same
// way. The New coder
// dialog picks a session's model out of the same list, see handleCoderNew,
// and the two settings pages pick the defaults, see assistantmodelsettings.go.
// Under every model select stands an effort select over the levels the coder
// takes (coder.EffortsFor), at a terminal's start only where the terminal
// takes them (coder.StartEffortsFor), read together with its model by
// assistant.EffortFor: empty, it follows the model, so a purpose on a model
// of its own runs at the CLI's level unless it picks one itself.

// The empty entry of a select is worded per level, always with the resolved
// name. The coder's own Start pick reads Default (CLI), the one level that
// knows the CLI. On the Models tab the Chat pick reads Coder default (<start
// default>), or Coder default (CLI) without one, and the Checks and Triggers
// picks read Same as chat, what a new assistant is made with where those
// creation defaults are left empty. On the ring the Chat pick reads that
// same Coder default (<start default>) or Coder default (CLI), because the
// chain below a chat pick is the coder's start default and the CLI and
// nothing else, and the Checks and the Triggers pick read Same as chat,
// exactly the rule: an empty pick there runs on the chat as it stands when
// the turn starts, stored as nothing. The trigger form's empty entry
// reads Assistant default (<name>), the owner's Triggers pick where one
// stands, else its resolved chat, and Assistant default (CLI) where that
// ends at nothing: a trigger without a model of its own runs on what its
// owner resolves to for triggers when it fires, stored as nothing. One
// wording wherever a pick follows the chat model, so the ring and the tab
// cannot name the same thing two ways. The New coder dialog reads Default
// (<start default>), else Default (CLI). An effort select's empty entry reads
// like the model select's above it, over the resolved level, while that
// model select is empty, and Default (CLI) beside a model of its own. No help
// line stands under a pick,
// the one line a list gets is the repository's note, and the Models tab
// carries one line of its own saying that it applies to new assistants.
const modelSameChatLabel = "Same as chat"

// assistantDefaultLabel is the trigger form's empty entry over what the
// owner resolves to for its triggers, the name where one resolves and the
// CLI where none does.
func assistantDefaultLabel(name string) string {
	if name == "" {
		return "Assistant default (CLI)"
	}
	return "Assistant default (" + name + ")"
}

// modelDefaultLabel is the empty entry over a default, the name where one
// resolves and the CLI where none does.
func modelDefaultLabel(name string) string {
	if name == "" {
		return "Default (CLI)"
	}
	return "Default (" + name + ")"
}

// coderDefaultLabel is the Chat entry on the Models tab and on the ring over
// the coder's start default, the level below a chat pick.
func coderDefaultLabel(start string) string {
	if start == "" {
		return "Coder default (CLI)"
	}
	return "Coder default (" + start + ")"
}

// assistantModels stores the three models the ring's menu posts, form=model
// with `model`, `check_model` and `trigger_model`, and the effort beside
// each, `effort`, `check_effort` and `trigger_effort`. A field the request
// does not carry leaves what stands, the way a trigger's spec reads its
// fields; the page posts only what changed. A name typed under Other… is
// remembered by the coder's repository, so it stands in every later list. An
// unchanged name is not remembered, a guest of a link may have typed it. The
// answer is JSON for the page, which toasts the sentence, and a flash for a
// form posted without JS. Every other open page of the assistant learns of the
// change over its stream, SetModels publishes the models frame, so a pick set
// here, on another tab or by the CLI shows everywhere without a reload.
func (s *Server) assistantModels(c *gin.Context, id string) {
	was, _ := s.assistants.Get(id)
	entry, err := s.assistants.SetModels(id, postedModels(c))
	if err != nil {
		s.assistantActionError(c, id, err)
		return
	}
	for _, pick := range [][2]string{{was.Model, entry.Model}, {was.CheckModel, entry.CheckModel}, {was.TriggerModel, entry.TriggerModel}} {
		if pick[0] != pick[1] {
			s.rememberModel(entry.CoderID, pick[1])
		}
	}
	if wantsJSON(c.Request) {
		answer := s.assistantModelsSaved(entry)
		answer["model"], answer["checkModel"], answer["triggerModel"] = entry.Model, entry.CheckModel, entry.TriggerModel
		answer["effort"], answer["checkEffort"], answer["triggerEffort"] = entry.Effort, entry.CheckEffort, entry.TriggerEffort
		c.JSON(http.StatusOK, answer)
		return
	}
	s.redirectWithFlash(c, "/assistants/"+id, assistantModelsMessage(entry.Summary, s.modelDefaults(entry.CoderID)), "")
}

// postedModels reads the picks a save of the ring's menu names.
func postedModels(c *gin.Context) assistant.ModelChoice {
	var choice assistant.ModelChoice
	for _, field := range []struct {
		name  string
		value *string
		set   *bool
	}{
		{"model", &choice.Chat, &choice.ChatSet},
		{"check_model", &choice.Check, &choice.CheckSet},
		{"trigger_model", &choice.Trigger, &choice.TriggerSet},
		{"effort", &choice.ChatEffort, &choice.ChatEffortSet},
		{"check_effort", &choice.CheckEffort, &choice.CheckEffortSet},
		{"trigger_effort", &choice.TriggerEffort, &choice.TriggerEffortSet},
	} {
		*field.value, *field.set = c.GetPostForm(field.name)
	}
	return choice
}

// assistantModelsSaved is what the ring's menu reads of its save. models is the
// same reading the stream's models frame carries, picks and stamp, so the page
// applies its own save and a frame from elsewhere through one shape and can
// tell which of the two is older.
func (s *Server) assistantModelsSaved(entry assistant.Instance) gin.H {
	return gin.H{
		"saved":   true,
		"models":  s.modelsFrame(entry.CoderID, entry.ModelPicks()),
		"message": assistantModelsMessage(entry.Summary, s.modelDefaults(entry.CoderID)),
	}
}

// assistantModelsMessage is the one sentence a save is answered with, on the
// page and in the flash alike: what the chat, the checks and the triggers
// run on, ModelFor's own reading, so the coder's start default is named and
// a pick that left it to the default reads as what really runs. A purpose
// without a pick of its own folds into the chat's clause, because it then
// runs on what the chat resolves to, the chat pick included, which is what
// Same as chat means; one pinned to a model or an effort of its own is named
// on its own, even where that is the chat's very model. An effort stands
// behind its model where one resolves, and the CLI's own level says nothing.
func assistantModelsMessage(entry assistant.Summary, defaults assistant.ModelDefaults) string {
	on := func(kind assistant.RunKind) string {
		clause := orCLIDefault(assistant.ModelFor(kind, entry, "", defaults))
		if effort := assistant.EffortFor(kind, entry, assistant.ModelPick{}, defaults); effort != "" {
			clause += " at " + effort + " effort"
		}
		return clause
	}
	chat := on(assistant.RunChat)
	same := []string{"Chat"}
	var own []string
	if entry.CheckModel == "" && entry.CheckEffort == "" {
		same = append(same, "checks")
	} else {
		own = append(own, "checks on "+on(assistant.RunCheck))
	}
	if entry.TriggerModel == "" && entry.TriggerEffort == "" {
		same = append(same, "triggers")
	} else {
		own = append(own, "triggers on "+on(assistant.RunReaction))
	}
	subject := same[0]
	if len(same) > 1 {
		subject = strings.Join(same[:len(same)-1], ", ") + " and " + same[len(same)-1]
	}
	return strings.Join(append([]string{subject + " on " + chat}, own...), ", ") + "."
}

// handleAssistantModelsResolved answers the calling assistant's own three
// resolutions for its `assistant-models-get` command: the model and the
// effort its chat turns, its checks and its triggers run on where nothing
// narrower is picked, each with where the answer came from and whether it is
// the chat's own reading,
// so a check without a pick reads as "same as chat, ring" and never as if it
// had been picked at the ring. It needs the caller, it reads that one's own
// and nobody else's, and it changes nothing.
func (s *Server) handleAssistantModelsResolved(c *gin.Context) {
	id, err := s.assistantCaller(c)
	if err != nil {
		s.assistantJobError(c, err)
		return
	}
	inst, err := s.assistants.Get(id)
	if err != nil {
		s.assistantJobError(c, err)
		return
	}
	defaults := s.modelDefaults(inst.CoderID)
	choice := func(kind assistant.RunKind) gin.H {
		reading := assistant.ModelOrigin(kind, inst.Summary, "", defaults)
		effort := assistant.EffortOrigin(kind, inst.Summary, assistant.ModelPick{}, defaults)
		return gin.H{
			"model": reading.Model, "source": string(reading.From), "sameAsChat": reading.SameAsChat,
			"effort": gin.H{"effort": effort.Effort, "source": string(effort.From), "sameAsChat": effort.SameAsChat},
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"id": inst.ID, "coderId": inst.CoderID,
		"chat": choice(assistant.RunChat), "check": choice(assistant.RunCheck), "trigger": choice(assistant.RunReaction),
	})
}

// orCLIDefault names a resolution that ended at empty.
func orCLIDefault(name string) string {
	if name == "" {
		return "the CLI's default"
	}
	return name
}

// assistantModelsData is what the ring's menu renders for one assistant: the
// three selects over the coder's list and the three effort selects over its
// levels, the stored values selected. The Chat selects' empty entries name
// the coder's start defaults, what the chain below a chat pick resolves to,
// and the Checks and the Triggers selects' read Same as chat: per ModelFor
// and EffortFor an empty pick there runs on what the chat resolves to when
// the turn starts, the chat pick on the select above it included, and on
// nothing else.
func (s *Server) assistantModelsData(current assistant.Instance) *render.AssistantModels {
	repo := s.coderModelRepository(current.CoderID)
	levels, takes := s.coderEfforts(current.CoderID)
	defaults := s.modelDefaults(current.CoderID)
	frame := s.modelsFrame(current.CoderID, current.ModelPicks())
	return &render.AssistantModels{
		Chat:          modelPick("model", current.Model, coderDefaultLabel(assistant.DefaultModelFor(assistant.RunChat, current.Summary, defaults)), repo),
		Check:         modelPick("check_model", current.CheckModel, modelSameChatLabel, repo),
		Trigger:       modelPick("trigger_model", current.TriggerModel, modelSameChatLabel, repo),
		ChatEffort:    effortPick("effort", current.Effort, coderDefaultLabel(assistant.DefaultEffortFor(assistant.RunChat, current.Summary, defaults)), current.Model, levels, takes),
		CheckEffort:   effortPick("check_effort", current.CheckEffort, modelSameChatLabel, current.CheckModel, levels, takes),
		TriggerEffort: effortPick("trigger_effort", current.TriggerEffort, modelSameChatLabel, current.TriggerModel, levels, takes),
		Note:          repo.Note(),
		Launcher:      frame.Launcher,
		Warning:       frame.Warning,
	}
}

func (s *Server) modelsFrame(coderID string, picks assistant.ModelPicks) assistant.ModelPicks {
	if m := s.coderByID(coderID); m != nil {
		picks.Launcher = coder.LauncherFor(m.Coder()).Launcher(picks.Chat)
		picks.Warning = s.modelWarning(m.Coder())
	}
	return picks
}

func (s *Server) modelWarning(c coder.Coder) string {
	if _, ok := c.(coder.Launcher); !ok {
		return ""
	}
	return s.ollama.Warning()
}

// coderModelRepository is the one reading of a coder's list on this server:
// the ring, the trigger form, the New coder dialog, the settings pages and
// the `model-list` read all take it, and it asks the coder itself
// (coder.ModelKeeper), so a coder without the conversation capability still
// lists its models for a session. A coder that is not serving answers the
// empty repository.
func (s *Server) coderModelRepository(coderID string) coder.ModelRepository {
	if m := s.coderByID(coderID); m != nil {
		return coder.ModelRepositoryFor(m.Coder())
	}
	return coder.ModelRepositoryFor(nil)
}

// modelDefaults reads a coder's stored defaults, fresh, so a save on the
// settings page shows on the next render.
func (s *Server) modelDefaults(coderID string) assistant.ModelDefaults {
	if m := s.coderByID(coderID); m != nil {
		return coder.ModelDefaultsFor(m.Coder(), s.settings)
	}
	return assistant.ModelDefaultsFor(s.settings, coderID)
}

// rememberModel puts a name somebody picked into the coder's repository, so a
// name typed under Other… once stands in every later list. A name from the
// list changes nothing, and an empty pick names nothing to remember.
func (s *Server) rememberModel(coderID, name string) {
	if strings.TrimSpace(name) == "" {
		return
	}
	if err := s.coderModelRepository(coderID).Add(name); err != nil {
		log.Printf("coder %s: the model %q could not be remembered: %v", coderID, name, err)
	}
}

// coderEfforts are the levels a coder takes on this server and whether it
// takes a level at all, none and false for a coder that is not serving.
func (s *Server) coderEfforts(coderID string) ([]string, bool) {
	if m := s.coderByID(coderID); m != nil {
		return coder.EffortsFor(m.Coder())
	}
	return nil, false
}

// effortPick builds one effort select the way modelPick builds a model's:
// the empty entry first, the coder's levels with the stored one selected, and
// a stored level the coder does not offer right now as an entry of its own,
// so the next save never drops it silently. A level is a closed list, so
// there is no way past it. The empty entry follows the model select above
// it, model being that select's value: an empty effort goes with its model,
// so beside an empty model it stands for follow, the level that model's level
// gives, and beside a model of its own for the CLI's own level, see
// assistant.EffortOrigin. dc-effort-pick moves the word when the model moves.
// A coder that takes no level gets no select at all.
func effortPick(field, current, follow, model string, levels []string, takes bool) render.AssistantModelPick {
	if !takes {
		return render.AssistantModelPick{}
	}
	pick := render.AssistantModelPick{Field: field, Current: current, FollowLabel: follow, OwnLabel: modelDefaultLabel("")}
	empty := follow
	if model != "" {
		empty = pick.OwnLabel
	}
	pick.Options = append(pick.Options, render.AssistantModelOption{Label: empty, Selected: current == ""})
	for _, level := range levels {
		pick.Options = append(pick.Options, render.AssistantModelOption{Value: level, Label: level, Selected: level == current})
	}
	if current != "" && !slices.Contains(levels, current) {
		pick.Options = append(pick.Options, render.AssistantModelOption{Value: current, Label: current, Selected: true})
	}
	return pick
}

// pickDisplayName is how a turn names what it ran on above its answer: the
// model, without the Ollama prefix and the cloud tag, and the effort beside
// it where one was picked.
func pickDisplayName(model, effort string) string {
	name := strings.TrimSpace(model)
	if bare, ok := strings.CutPrefix(name, ollama.Prefix); ok && bare != "" {
		name = bare
	}
	name = strings.TrimSuffix(name, ":cloud")
	switch {
	case effort == "":
		return name
	case name == "":
		return effort + " effort"
	}
	return name + " · " + effort + " effort"
}

// modelPick builds one select: the empty entry first under the word the
// caller gives it, the repository's names with the stored value selected, and
// the stored value as an entry of its own where the repository does not hold
// it, so a name stored before the repository knew it is never silently
// dropped by the next save.
func modelPick(field, current, emptyLabel string, repo coder.ModelRepository) render.AssistantModelPick {
	pick := render.AssistantModelPick{Field: field, Current: current, MaxRunes: assistant.MaxModelRunes}
	pick.Options = append(pick.Options, render.AssistantModelOption{Label: emptyLabel, Selected: current == ""})
	for _, m := range repo.List() {
		pick.Options = append(pick.Options, render.AssistantModelOption{Value: m.Name, Label: m.Name, Selected: m.Name == current})
	}
	if current != "" && !repo.Exists(current) {
		pick.Options = append(pick.Options, render.AssistantModelOption{Value: current, Label: current, Selected: true})
	}
	return pick
}

// requiredModelPick is modelPick where a model always stands: the CLI's own
// default is an entry that is stored by its name, ModelCLI.
func requiredModelPick(field, current string, repo coder.ModelRepository) render.AssistantModelPick {
	picked := current
	if picked == assistant.ModelCLI {
		picked = ""
	}
	pick := modelPick(field, picked, modelDefaultLabel(""), repo)
	pick.Options[0].Value = assistant.ModelCLI
	pick.Current, pick.Required = current, true
	return pick
}

// handleAssistantModels serves the lists as JSON for the assistant's
// `model-list` command: per installed coder, or the one named by `coder`, the
// names with their source and the levels a model names of its own, the
// levels the coder takes and whether a terminal's start takes them, the
// defaults set for it and the note. Reads only.
func (s *Server) handleAssistantModels(c *gin.Context) {
	want := strings.TrimSpace(c.Query("coder"))
	out := make([]gin.H, 0, len(s.coders))
	for i := range s.coders {
		id := s.coders[i].ID()
		if want != "" && id != want {
			continue
		}
		repo := coder.ModelRepositoryFor(s.coders[i].Coder())
		models := make([]gin.H, 0)
		for _, m := range repo.List() {
			entry := gin.H{"name": m.Name, "source": m.Source}
			if len(m.Efforts) > 0 {
				entry["efforts"] = m.Efforts
			}
			models = append(models, entry)
		}
		defaults := s.modelDefaults(id)
		levels, _ := coder.EffortsFor(s.coders[i].Coder())
		_, starts := coder.StartEffortsFor(s.coders[i].Coder())
		out = append(out, gin.H{
			"id":             id,
			"label":          render.CoderLabel(id),
			"note":           repo.Note(),
			"models":         models,
			"efforts":        levels,
			"startsAtEffort": starts,
			"defaults": gin.H{
				"chat": defaults.Chat, "check": defaults.Check, "trigger": defaults.Trigger, "start": defaults.Start,
				"chatEffort": defaults.ChatEffort, "checkEffort": defaults.CheckEffort, "triggerEffort": defaults.TriggerEffort, "startEffort": defaults.StartEffort,
			},
		})
	}
	if want != "" && len(out) == 0 {
		message := fmt.Sprintf("No coder %q is serving here.", want)
		if reason := s.unusable[want]; reason != "" {
			message = reason
		}
		c.JSON(http.StatusNotFound, gin.H{"error": message})
		return
	}
	c.JSON(http.StatusOK, gin.H{"coders": out})
}
