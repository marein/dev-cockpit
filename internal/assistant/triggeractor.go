package assistant

import (
	"errors"
	"fmt"
)

// What a global trigger may not do, one sentence each that names the way that
// works. The web layer refuses with these.
const (
	TriggerSteersNoCoder  = "A global trigger cannot steer a coder. Start an assistant for that: assistant-new --message \"<the task>\"."
	TriggerSteersNoStart  = "A global trigger cannot steer the coder it starts. Leave out --done-when and --then, or start an assistant for that: assistant-new --message \"<the task>\"."
	TriggerReleasesNoJob  = "A global trigger cannot release a coder. Ask the assistant that steers it: assistant-send-prompt <id> <text>."
	TriggerHasOwnModel    = "A global trigger has a model and an effort of its own. Set them: trigger-edit <your id> --model <name> --effort <level>."
	TriggerMakesGlobal    = "A global trigger can make only global triggers. Add --global: trigger-new <event> --global --task \"<what to do>\"."
	TriggerListsGlobal    = "A global trigger can list only global triggers: trigger-list --global."
	triggerChangesGlobals = "That trigger belongs to an assistant. A global trigger %s only global ones. Ask that assistant: assistant-send-prompt <id> <text>."
)

// foreign refuses a change of a trigger that is not by's. by is an assistant
// or a global trigger, empty for the user, who changes any.
func (r *Reactor) foreign(trigger Trigger, by, verb string) error {
	if by == "" || trigger.hears(by) {
		return nil
	}
	if _, ok := r.Global(by); ok {
		return fmt.Errorf(triggerChangesGlobals, verb)
	}
	return errors.New("That trigger belongs to another assistant. Only the user or that assistant " + verb + " it.")
}
