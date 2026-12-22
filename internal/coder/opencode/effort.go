package opencode

import (
	"errors"

	"github.com/marein/dev-cockpit/internal/coder"
)

// opencode's levels are the variants of one model, checked by
// coder.ModelEfforts over opencode's model list: by CheckEffort for a
// pick being saved and a terminal's start, and by the runner before a turn.
// opencode itself refuses a variant its model does not have only once the turn
// runs (2.6.4).

// errEffortNeedsModel is an effort without a model to belong to.
var errEffortNeedsModel = errors.New("OpenCode takes an effort only with a model, its levels are the model's variants.")

// errVariantsUnknown is a list that could not be read, so no level is known.
var errVariantsUnknown = errors.New("OpenCode's models could not be read")

// variantEfforts is the check over one lookup of the variants.
func variantEfforts(variants func(string) ([]string, bool, error)) coder.ModelEfforts {
	return coder.ModelEfforts{List: "OpenCode", NeedsModel: errEffortNeedsModel, Levels: variants}
}

// CheckEffort implements coder.EffortKeeper per model.
func (p *Coder) CheckEffort(model, level string) error {
	return variantEfforts(p.modelVariants).Check(model, level)
}
