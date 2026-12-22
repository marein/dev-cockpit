package coder

import (
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/terminal"
)

// Coder is a dependency bag for coder-specific collaborators.
type Coder interface {
	ID() string
	RequiredTools() []string
	AgentRepository() AgentRepository
	SessionRepository() SessionRepository
	SkillRepository() SkillRepository
	GlobalInstructions() GlobalInstructions
	SessionRuntime() SessionRuntime
	ControlMapper() terminal.ControlMapper
	// ActivityProfile is the coder's own, deliberate choice of the shared
	// working-mark heuristics, see the type. It is a required method on
	// purpose: which heuristic may touch which coder is a per-coder
	// decision, and a new coder has to make it in the open rather than
	// inherit whatever happened to be wired.
	ActivityProfile() ActivityProfile
	// AssistantSkills lists the skills a coder exposes for assistant slash
	// autocomplete. It is required so every new coder declares its own roots
	// and frontmatter rules instead of being silently left out.
	AssistantSkills() AssistantSkills
}

// AssistantCapable is the optional conversation capability. A coder implements
// it when its CLI can answer a prompt non-interactively and stream the answer;
// the method returns nil when the installed version cannot. Terminal behavior
// does not depend on it, a coder without it keeps every other surface.
//
// The dependency points this way on purpose: internal/assistant never imports
// internal/coder, so the two packages cannot form a cycle.
type AssistantCapable interface {
	AssistantRunner() assistant.Runner
}

// AssistantRunnerFor returns the coder's conversation runner, or nil.
func AssistantRunnerFor(c Coder) assistant.Runner {
	capable, ok := c.(AssistantCapable)
	if !ok {
		return nil
	}
	return capable.AssistantRunner()
}

// UsabilityChecking is the optional check of a coder whose installed CLI may be
// one the cockpit cannot use. Unusable answers why, as a sentence for the user,
// empty for a CLI that works.
type UsabilityChecking interface {
	Unusable() string
}

// UnusableReason is the coder's own reason, empty for one without the check.
func UnusableReason(c Coder) string {
	if checking, ok := c.(UsabilityChecking); ok {
		return checking.Unusable()
	}
	return ""
}
