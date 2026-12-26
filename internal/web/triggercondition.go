package web

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/activity"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// The form fields of a condition's parts. The form posts all of them whatever
// kind stands, the kind says what counts.
const (
	conditionScriptField   = "conditionScript"
	conditionQuestionField = "conditionQuestion"
	conditionModelField    = "conditionModel"
	conditionEffortField   = "conditionEffort"
)

var conditionPartFields = map[string]string{
	assistant.ConditionPartScript:   conditionScriptField,
	assistant.ConditionPartQuestion: conditionQuestionField,
	assistant.ConditionPartModel:    conditionModelField,
	assistant.ConditionPartEffort:   conditionEffortField,
}

// conditionTaskLabel is the empty entry of the condition's picks. The task's
// model moves in the same form, so its name stands there and not here.
const conditionTaskLabel = "Same as task"

// conditionLabels are the kinds of a condition as the page names them.
var conditionLabels = map[string]string{assistant.ConditionNone: "None", assistant.ConditionScript: "Script", assistant.ConditionAI: "AI"}

// conditionKinds are the kinds the form offers, in its order.
var conditionKinds = []string{assistant.ConditionNone, assistant.ConditionScript, assistant.ConditionAI}

// refusedField names the form field a refusal is about, empty for none.
func refusedField(err error) string {
	var condition assistant.ConditionError
	errors.As(err, &condition)
	return conditionPartFields[condition.Part]
}

// postedCondition reads the condition out of the form: its kind, and in fields
// of their own what a condition of that kind is made of. Content without a
// kind says which one it is, a model or an effort alone moves the AI that
// stands, and a request with none of them names no condition.
func postedCondition(c *gin.Context, spec *assistant.TriggerSpec) error {
	kind, named := c.GetPostForm("condition")
	script, scripted := c.GetPostForm(conditionScriptField)
	question, asked := c.GetPostForm(conditionQuestionField)
	model, modelSet := c.GetPostForm(conditionModelField)
	effort, effortSet := c.GetPostForm(conditionEffortField)
	if kind = strings.TrimSpace(kind); kind == "" {
		switch {
		case scripted && asked:
			return errors.New("A trigger takes one condition, a script or an AI.")
		case scripted:
			kind = assistant.ConditionScript
		case asked:
			kind = assistant.ConditionAI
		case named:
			kind = assistant.ConditionNone
		}
	}
	switch kind {
	case "", assistant.ConditionAI:
		spec.Condition.Model, spec.ConditionModelSet = model, modelSet
		spec.Condition.Effort, spec.ConditionEffortSet = effort, effortSet
		if kind == "" {
			return nil
		}
		if strings.TrimSpace(question) == "" {
			return assistant.ConditionError{Part: assistant.ConditionPartQuestion, Says: "The question is empty."}
		}
		spec.Condition.Question = question
	case assistant.ConditionScript:
		if strings.TrimSpace(script) == "" {
			return assistant.ConditionError{Part: assistant.ConditionPartScript, Says: "The script is empty."}
		}
		spec.Condition.Script = script
	case assistant.ConditionNone:
		// The choice is the answer, whatever a field beside it still holds.
	default:
		return fmt.Errorf("There is no condition %q. Use %s, %s or %s.", cutSent(kind, 40), assistant.ConditionScript, assistant.ConditionAI, assistant.ConditionNone)
	}
	spec.ConditionSet = true
	return nil
}

// conditionPicks puts the model and the effort of an AI on the form, over the
// list and the levels the task picks from. For a global trigger the CLI's own
// default is an entry of its own, as it is for its task.
func conditionPicks(form *render.TriggerConditionForm, global bool, repo coder.ModelRepository, levels []string, takes bool) {
	current := form.Model.Current
	cli := global && current == assistant.ModelCLI
	listed := current
	if cli {
		listed = ""
	}
	form.Model = modelPick(conditionModelField, listed, conditionTaskLabel, repo)
	if global {
		form.Model.Current, form.Model.Options[0].Selected = current, current == ""
		form.Model.Options = slices.Insert(form.Model.Options, 1, render.AssistantModelOption{Value: assistant.ModelCLI, Label: modelDefaultLabel(""), Selected: cli})
	}
	form.Effort = effortPick(conditionEffortField, form.Effort.Current, conditionTaskLabel, current, levels, takes)
}

// conditionView is the condition of a trigger as its row and its page show it.
func conditionView(trigger assistant.Trigger) render.TriggerConditionView {
	c := trigger.Condition
	if c == nil {
		return render.TriggerConditionView{}
	}
	view := render.TriggerConditionView{
		Kind:     conditionLabels[c.Kind()],
		Question: c.Question,
		Model:    c.Model,
		Effort:   c.Effort,
		Says:     trigger.ConditionRun.Says(),
		Checking: activity.Mark(trigger.CheckingSince),
	}
	if trigger.Global() && c.Model == assistant.ModelCLI {
		view.Model = modelDefaultLabel("")
	}
	if run := trigger.ConditionRun; run != nil {
		view.At, view.Failed = machineTime(run.At), run.Outcome == assistant.ConditionFailed
	}
	return view
}

var conditionExamples = sync.OnceValue(func() []render.TriggerConditionExample {
	examples := make([]render.TriggerConditionExample, 0, len(assistant.EventOptions))
	for _, option := range assistant.EventOptions {
		examples = append(examples, render.TriggerConditionExample{Event: option.Name(), Input: assistant.ConditionExample(option)})
	}
	return examples
})

// conditionForm fills in what the form offers around the condition that
// stands, none and the script to start from where there is none.
func conditionForm(stood render.TriggerConditionForm) render.TriggerConditionForm {
	if stood.Kind == "" {
		stood.Kind = assistant.ConditionNone
	}
	if stood.Script == "" {
		stood.Script = assistant.ConditionScriptStart
	}
	for _, kind := range conditionKinds {
		stood.Kinds = append(stood.Kinds, render.AssistantModelOption{Value: kind, Label: conditionLabels[kind]})
	}
	stood.Timeout = int(assistant.ConditionTimeout / time.Second)
	stood.Examples = conditionExamples()
	return stood
}
