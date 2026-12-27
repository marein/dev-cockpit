package assistant

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/terminal"
)

// TriggerSpec is what a caller asks for when it makes a trigger or changes
// one. A field left at zero is one the caller did not name: on a create it
// takes the default, on an edit it leaves what stands. Three of them have no
// zero that could say that, so they carry a companion that does; Until is the
// expiry as a span from now, zero for a caller that named none and Never for
// no expiry at all, which is what takes one off a trigger that carries it.
type TriggerSpec struct {
	Owner string
	Event string
	// Name is the optional heading. Empty is a name too, it clears one, so it
	// carries its own companion instead of reading an empty string as "not
	// named": the page posts the field on every save.
	Name    string
	NameSet bool
	// Targets are the terminals it waits for, each with the name the caller
	// knows it by; none is any of them. All makes them a barrier.
	Targets    []TriggerTarget
	TargetsSet bool
	All        bool
	AllSet     bool
	Spec       string
	// Project is the project a forge event is about, empty for a caller that
	// named none. Branch narrows it to one branch, and an empty one is a
	// value, whichever is checked out, so it carries a companion.
	Project   string
	Branch    string
	BranchSet bool
	// Timezone is the IANA name a schedule is read in. Empty is a caller that
	// named none, which on a create is filled in by the surface before it gets
	// here (what was asked for, else the stored default, else the server's
	// zone) and on an edit leaves the zone that stands.
	Timezone string
	Task     string
	// Model is the reaction's own model, with the companion that says whether
	// the request carried the field: an empty one clears it back to the
	// owner's chat model, a request without it leaves what stands. Effort is
	// the level beside it, read the same way.
	Model     string
	ModelSet  bool
	Effort    string
	EffortSet bool
	// CoderID is the coder of a global trigger. By is who makes one, the
	// assistant or the global trigger it takes a coder and a model from that
	// the spec does not name, empty for the user, who names both.
	CoderID  string
	CoderSet bool
	By       string
	Once     bool
	OnceSet  bool
	Until    time.Duration
	Never    bool
	Batch    time.Duration
	BatchSet bool
	// Condition is asked before the task starts. An empty one is a value, no
	// condition, so it carries a companion. The model and the effort of an AI
	// carry one each, so an edit moves either and leaves the question.
	Condition          Condition
	ConditionSet       bool
	ConditionModelSet  bool
	ConditionEffortSet bool
	// Files are absolute paths on this machine. A global trigger gets a copy of
	// each in its folder for files, see stageFiles.
	Files []string
}

// conditionOver is the condition a trigger has once the spec is applied over
// the one that stands. Another coder does not know the model and the level
// picked for the one before, so without a new pick the AI runs on the task's.
func (spec TriggerSpec) conditionOver(stands *Condition, otherCoder bool) (*Condition, error) {
	var next Condition
	if stands != nil {
		next = *stands
	}
	if otherCoder {
		next.Model, next.Effort = "", ""
	}
	if spec.ConditionSet {
		next.Script, next.Question = spec.Condition.Script, spec.Condition.Question
	}
	if spec.ConditionModelSet {
		next.Model = spec.Condition.Model
	}
	if spec.ConditionEffortSet {
		next.Effort = spec.Condition.Effort
	}
	if strings.TrimSpace(next.Question) == "" {
		if spec.ConditionModelSet && next.Model != "" || spec.ConditionEffortSet && next.Effort != "" {
			return nil, errors.New("Only an AI condition takes a model and an effort. This trigger has no AI condition.")
		}
	}
	return cleanCondition(next)
}

// newTrigger turns a spec into the entry that is stored, or refuses it. The
// entry starts at the defaults and the spec is applied onto it, so a field
// nobody named is the default and one nobody named on an edit is what stands:
// one function writes a trigger, whichever way in the caller took.
func newTrigger(spec TriggerSpec, now time.Time) (Trigger, error) {
	if !ValidID(spec.Owner) && spec.Owner != GlobalOwner {
		return Trigger{}, errors.New("A trigger needs the assistant it belongs to.")
	}
	kind, err := ParseEventOption(spec.Event)
	if err != nil {
		return Trigger{}, err
	}
	id, err := terminal.NewKey()
	if err != nil {
		return Trigger{}, errors.New("The trigger could not be created.")
	}
	trigger := Trigger{
		ID:           id,
		Owner:        spec.Owner,
		Source:       kind.Source,
		Kind:         kind.Kind,
		BatchSeconds: int(DefaultTriggerBatch / time.Second),
		State:        TriggerStanding,
		CreatedAt:    now,
		UpdatedAt:    now,
		SeenAt:       now,
		Since:        now,
	}
	// A create names every field there is: what it left empty is the default
	// the entry was seeded with, which is the same answer an unnamed field
	// gets on an edit.
	spec.TargetsSet, spec.AllSet, spec.OnceSet = true, true, true
	if err := applyTrigger(&trigger, spec, now); err != nil {
		return Trigger{}, err
	}
	return trigger, nil
}

// editTrigger changes a trigger that is not over: what the spec names moves,
// everything else stands. Two things it never touches, the record of what
// happened (the count, when it was made, the events waiting in the window, a
// reaction that runs right now) and the event: another event is another
// trigger, and there are new and delete for that.
func editTrigger(trigger Trigger, spec TriggerSpec, now time.Time) (Trigger, error) {
	if !trigger.Open() {
		return Trigger{}, fmt.Errorf("That %s is %s and cannot be changed. Make a new one.", trigger.word(), trigger.State)
	}
	if strings.TrimSpace(spec.Event) != "" {
		kind, err := ParseEventOption(spec.Event)
		if err != nil {
			return Trigger{}, err
		}
		if kind.Source != trigger.Source || kind.Kind != trigger.Kind {
			return Trigger{}, fmt.Errorf("A trigger cannot change its event, it reacts to %s. Make one for %s and remove this.", EventLabel(trigger.Source, trigger.Kind), kind.Label)
		}
	}
	if err := applyTrigger(&trigger, spec, now); err != nil {
		return Trigger{}, err
	}
	return trigger, nil
}

// applyTrigger writes what a spec names onto a trigger and checks the result.
// It is the one validation both ways in share: a create applies a spec onto an
// entry seeded with the defaults, an edit onto the one that stands, and what
// the spec does not name is left exactly as it is.
func applyTrigger(trigger *Trigger, spec TriggerSpec, now time.Time) error {
	if spec.NameSet {
		// A heading is one line, so the whitespace of a pasted one is
		// collapsed the way every label of this app is read.
		trigger.Name = strings.Join(strings.Fields(spec.Name), " ")
	}
	if task := strings.TrimSpace(spec.Task); task != "" {
		trigger.Task = task
	}
	if len(spec.Files) > 0 && !trigger.Global() {
		return errors.New("Only a global trigger takes --file. This trigger belongs to an assistant and reads the assistant's own files.")
	}
	otherCoder := false
	if coder := strings.TrimSpace(spec.CoderID); spec.CoderSet && coder != trigger.CoderID {
		if !trigger.Global() {
			return errors.New("Only a global trigger takes a coder, this one runs on its assistant's.")
		}
		// An effort is a name of one coder, so another coder starts without
		// it unless this call names one too. Its model comes with this call,
		// see pickGlobal.
		trigger.CoderID, trigger.Effort = coder, ""
		otherCoder = true
	}
	if spec.ModelSet {
		model, err := CleanModel(spec.Model)
		if err != nil {
			return err
		}
		trigger.Model = model
	}
	if spec.EffortSet {
		level, err := CleanEffort(spec.Effort)
		if err != nil {
			return err
		}
		trigger.Effort = level
	}
	if spec.TargetsSet {
		trigger.Targets = mergedTargets(*trigger, spec.Targets)
	}
	if spec.AllSet {
		trigger.All = spec.All
	}
	if !takesTerminals(trigger.Source) {
		// Any or all is a question about terminals, and a schedule and a
		// compose run have none: a mode posted for one is no barrier.
		trigger.All = false
	}
	if spec.OnceSet {
		trigger.Once = spec.Once
	}
	if project := strings.TrimSpace(spec.Project); project != "" {
		trigger.Project = project
	}
	if spec.BranchSet {
		trigger.Branch = strings.TrimSpace(spec.Branch)
	}
	if spec.BatchSet {
		if spec.Batch < 0 {
			return errors.New("A batch window cannot be negative.")
		}
		trigger.BatchSeconds = int(spec.Batch / time.Second)
	}
	if spec.ConditionSet || spec.ConditionModelSet || spec.ConditionEffortSet || otherCoder {
		condition, err := spec.conditionOver(trigger.Condition, otherCoder)
		if err != nil {
			return err
		}
		if !condition.same(trigger.Condition) {
			// Another condition has answered nothing yet, so its first failure
			// is news again.
			trigger.Condition, trigger.ConditionRun = condition, nil
		}
	}
	switch {
	case spec.Never:
		trigger.ExpiresAt = time.Time{}
	case spec.Until < 0:
		return errors.New("An expiry looks backwards. Give a span from now, like 8h.")
	case spec.Until > 0:
		trigger.ExpiresAt = now.Add(spec.Until)
	}
	// A schedule that moved is a schedule whose next tick has to be worked out
	// again; one nobody touched keeps the tick it is waiting for. A zone moves
	// it the same way: the same five fields in another zone are other minutes.
	moved := false
	if fields := strings.Join(strings.Fields(spec.Spec), " "); fields != "" {
		moved = fields != trigger.Spec
		trigger.Spec = fields
	}
	if zone := strings.TrimSpace(spec.Timezone); zone != "" {
		if _, err := LoadZone(zone); err != nil {
			return err
		}
		moved = moved || zone != trigger.Timezone
		trigger.Timezone = zone
	}

	if len([]rune(trigger.Name)) > MaxTriggerNameRunes {
		return fmt.Errorf("That name is too long for the row it stands in: at most %d runes.", MaxTriggerNameRunes)
	}
	if strings.TrimSpace(trigger.Task) == "" {
		return fmt.Errorf("A %s needs a task: what to do when the event fires.", trigger.word())
	}
	if len([]rune(trigger.Task)) > maxTriggerTaskRunes {
		return fmt.Errorf("That task is too long to store whole: at most %d runes.", maxTriggerTaskRunes)
	}
	if trigger.All && len(trigger.Targets) == 0 {
		return errors.New("A barrier needs the terminals it waits for: name them, or drop all and it fires on any event.")
	}
	if len(trigger.Targets) < 2 {
		// One target arrives on its own event either way, so a barrier of one
		// would be the ordinary trigger under a name that reads like it waits
		// for something else.
		trigger.All = false
	}
	switch trigger.Source {
	case EventCron:
		if trigger.Spec == "" {
			return errors.New("A schedule needs its five cron fields, like \"*/30 9-17 * * 1-5\".")
		}
		if trigger.Timezone == "" {
			return errors.New("A schedule needs the zone its times are read in, an IANA name like \"Europe/Berlin\".")
		}
		// A schedule has no batch window: a tick is never seconds from the
		// next one, so a window named for one is dropped rather than stored,
		// and the surfaces say so where somebody could have named it.
		trigger.Targets, trigger.All, trigger.BatchSeconds = nil, false, 0
		if moved || trigger.NextAt.IsZero() {
			next, err := NextCron(trigger.Spec, now, trigger.Zone())
			if err != nil {
				return err
			}
			trigger.NextAt = next
		}
	case EventCompose:
		who := "you start"
		if trigger.Global() {
			who = "an assistant or a global trigger starts"
		}
		if trigger.Spec != "" {
			return errors.New("Only a schedule takes cron fields.")
		}
		if trigger.Timezone != "" {
			return errors.New("Only a schedule takes a zone: the other events happen when they happen.")
		}
		if len(trigger.Targets) > 0 {
			// The event is about a run and no terminal; a terminal named on
			// it would filter every event out and the trigger would never
			// fire, which is worse than a refusal.
			return errors.New("A compose event is about no terminal, leave --terminal out: it fires on every compose command " + who + ".")
		}
	case EventForge:
		if trigger.Spec != "" {
			return errors.New("Only a schedule takes cron fields.")
		}
		if trigger.Timezone != "" {
			return errors.New("Only a schedule takes a zone: the other events happen when they happen.")
		}
		if len(trigger.Targets) > 0 {
			return errors.New("A pipeline or review event takes --project, not --terminal.")
		}
		if trigger.Project == "" {
			return errors.New("A pipeline or review event needs --project.")
		}
	default:
		if trigger.Spec != "" {
			return errors.New("Only a schedule takes cron fields.")
		}
		if trigger.Timezone != "" {
			return errors.New("Only a schedule takes a zone: the other events happen when they happen.")
		}
	}
	if trigger.Source != EventForge && (trigger.Project != "" || trigger.Branch != "") {
		return errors.New("Only a pipeline or review event takes --project and --branch.")
	}
	trigger.UpdatedAt = now
	return nil
}

// mergedTargets is the target list a spec names, read against the one that
// stands: a target that stays keeps what it reached, an arrival stays an
// arrival and a deleted terminal stays deleted, one that is named for the
// first time starts fresh, and one that is left out takes its state with it.
func mergedTargets(trigger Trigger, wanted []TriggerTarget) []TriggerTarget {
	var out []TriggerTarget
	for _, t := range wanted {
		terminal := strings.TrimSpace(t.Terminal)
		if terminal == "" || slices.ContainsFunc(out, func(o TriggerTarget) bool { return o.Terminal == terminal }) {
			continue
		}
		next := TriggerTarget{Terminal: terminal, Name: strings.TrimSpace(t.Name)}
		for _, stood := range trigger.Targets {
			if stood.Terminal != terminal {
				continue
			}
			next.Met, next.Gone = stood.Met, stood.Gone
			if next.Name == "" {
				next.Name = stood.Name
			}
			break
		}
		out = append(out, next)
	}
	return out
}
