package opencode

import (
	"errors"

	"github.com/marein/dev-cockpit/internal/coder"
)

// opencode's levels are the variants of one model, checked by
// coder.ModelEfforts over `opencode models --verbose`: by CheckEffort for a
// pick being saved, and by the runner before a turn. opencode itself runs a
// variant its model does not have as none at all, without a word (1.19.0,
// `run --variant bogus` answers like a run without one). Its terminal takes
// no level, only `opencode run` has --variant.

// errEffortNeedsModel is an effort without a model to belong to.
var errEffortNeedsModel = errors.New("OpenCode takes an effort only with a model, its levels are the model's variants.")

// errVariantsUnknown is a list that could not be read, so no level is known.
var errVariantsUnknown = errors.New("opencode models did not answer")

// variantEfforts is the check over one lookup of the variants.
func variantEfforts(variants func(string) ([]string, bool, error)) coder.ModelEfforts {
	return coder.ModelEfforts{List: "opencode models", NeedsModel: errEffortNeedsModel, Levels: variants}
}

// CheckEffort implements coder.EffortKeeper per model.
func (p *Coder) CheckEffort(model, level string) error {
	return variantEfforts(p.modelVariants).Check(model, level)
}
