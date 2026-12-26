package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/plaintext"
)

// The AI of a condition is a turn like the reaction: the same instructions,
// rights and workspace, a session of its own, a wake slot, two hours and a
// place in the register. It reads the question and the events a script reads,
// and what it answers is read as a script's stdout is.

// maxConditionPromptBytes bounds the events in the prompt. The prompt is one
// argument of a process, which Linux takes up to 128 KB, and the question
// stands beside them.
const maxConditionPromptBytes = 64 << 10

// conditionPick is the model and the effort the AI of the condition is started
// with, read like the trigger's own: a model picked for the condition takes an
// effort picked for it alone, an effort without one runs on the task's model.
func (s Trigger) conditionPick() ModelPick {
	own := ModelPick{Model: s.Condition.Model, Effort: s.Condition.Effort}
	if own.Model == "" {
		task := s.pick()
		return ModelPick{Model: task.Model, Effort: firstOf(own.Effort, task.Effort)}
	}
	if s.Global() && own.Model == ModelCLI {
		own.Model = ""
	}
	return own
}

// checkConditionEffort checks the effort picked for the condition beside the
// model it runs on, the way checkOwnEffort checks the task's.
func (s *Service) checkConditionEffort(trigger Trigger) error {
	if trigger.Condition.Kind() != ConditionAI || trigger.Condition.Effort == "" {
		return nil
	}
	as, err := s.reactingAs(trigger)
	if err != nil {
		return err
	}
	co, ok := s.coder(as.CoderID)
	if !ok {
		return nil
	}
	defaults := co.ModelDefaults()
	if trigger.Global() {
		defaults = ModelDefaults{}
	}
	if err := co.checkEffort(ModelFor(RunCondition, as, trigger.conditionPick().Model, defaults), trigger.Condition.Effort); err != nil {
		return ConditionError{ConditionPartEffort, err.Error()}
	}
	return nil
}

// answers reports whether this turn answers what the trigger asks right now.
func (a *activeRun) answers(trigger Trigger) bool {
	return trigger.Turn != nil && a.rec.MessageID == trigger.Turn.MessageID && !a.rec.Cancelled && trigger.Condition.same(a.rec.Condition)
}

// askAI puts a condition's question to an AI. left is the turn a process that
// is gone started for it: it is followed to its end instead of paid twice, and
// asked again where it broke off with nobody watching.
func (s *Service) askAI(ctx context.Context, trigger Trigger, left *activeRun) conditionAnswer {
	held := left != nil && s.slots.tryTake()
	defer func() {
		if held {
			s.slots.release()
		}
	}()
	if left != nil {
		if answer := s.awaitAI(ctx, left); answer.err == nil || !left.orphaned {
			return answer
		}
	}
	if !held {
		if held = s.slots.takeUntil(ctx); !held {
			return conditionAnswer{err: ctx.Err()}
		}
	}
	run, err := s.startCondition(trigger)
	if err != nil {
		return conditionAnswer{err: aiFailure(err)}
	}
	return s.awaitAI(ctx, run)
}

func (s *Service) startCondition(trigger Trigger) (*activeRun, error) {
	as, err := s.reactingAs(trigger)
	if err != nil {
		return nil, err
	}
	prompt, err := conditionPrompt(trigger)
	if err != nil {
		return nil, err
	}
	want, origin := trigger.conditionPick(), turnOrigin(trigger)
	return s.startOwnSession(as, prompt, reactionSessionName, want, RunRecord{
		Kind:          RunCondition,
		Global:        trigger.Global(),
		MessageID:     trigger.Turn.MessageID,
		Origin:        &origin,
		Condition:     trigger.Condition,
		TriggerModel:  want.Model != "",
		TriggerEffort: want.Effort != "",
	})
}

// awaitAI waits for the turn, which ends with ctx.
func (s *Service) awaitAI(ctx context.Context, a *activeRun) conditionAnswer {
	stop := context.AfterFunc(ctx, func() { s.kill(a) })
	defer stop()
	<-a.done
	if a.err != nil {
		return conditionAnswer{err: aiFailure(a.err)}
	}
	return conditionAnswer{found: conditionFound(a.outcome.Text)}
}

// aiFailure is why a turn failed, worded to stand inside the sentence about
// the condition, where a script's failure stands too.
func aiFailure(err error) error {
	says := strings.TrimSuffix(sanitizeError(err), ".")
	first, size := utf8.DecodeRuneInString(says)
	return errors.New(string(unicode.ToLower(first)) + says[size:])
}

func conditionPrompt(trigger Trigger) (string, error) {
	events, err := promptEvents(conditionInput(trigger, trigger.Turn.Events))
	if err != nil {
		return "", err
	}
	return render("condition_prompt.md.tmpl", struct {
		Global           bool
		Events, Question string
	}{trigger.Global(), events, trigger.Condition.Question}), nil
}

var jsonText = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

// promptEvents is the input of a condition as a prompt carries it: one line of
// JSON with nothing hidden in it, so no text of an event reads as the prompt.
// Where the whole is too much for a prompt, its longest texts are cut.
func promptEvents(input []byte) (string, error) {
	text := strings.TrimSpace(string(input))
	for most := maxFactRunes; most > 50; {
		if shown := plaintext.Visible(text); len(shown) <= maxConditionPromptBytes {
			return shown, nil
		}
		most /= 2
		text = jsonText.ReplaceAllStringFunc(text, func(quoted string) string {
			var whole string
			if len(quoted) <= most || json.Unmarshal([]byte(quoted), &whole) != nil {
				return quoted
			}
			cut, err := json.Marshal(truncateRunes(whole, most))
			if err != nil {
				return quoted
			}
			return string(cut)
		})
	}
	return "", errors.New("The events are too long for one prompt.")
}
