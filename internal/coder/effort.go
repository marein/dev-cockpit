package coder

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/settings"
)

// EffortKeeper is the optional capability of a coder whose CLI takes an
// effort level: Efforts answers the levels it offers, from the least to the
// most, what every effort select lists, and CheckEffort answers whether one
// model takes one level, with the sentence that says why not. A coder whose
// levels belong to each model answers per model, and one whose CLI decides
// per model itself answers for its whole list. A coder without the
// capability takes no level.
type EffortKeeper interface {
	Efforts() []string
	CheckEffort(model, level string) error
}

// EffortsFor answers a coder's levels and whether it takes a level at all,
// none and false for a coder without the capability, whose pages show no
// effort select.
func EffortsFor(c Coder) ([]string, bool) {
	if keeper, ok := c.(EffortKeeper); ok {
		return keeper.Efforts(), true
	}
	return nil, false
}

// CheckEffortFor is the coder's own check of a model and a level, nil for no
// level at all.
func CheckEffortFor(c Coder, model, level string) error {
	if level == "" {
		return nil
	}
	if keeper, ok := c.(EffortKeeper); ok {
		return keeper.CheckEffort(model, level)
	}
	return errors.New("This coder takes no effort level.")
}

// ErrLevelsUnknown is the mark of a refusal whose model's levels nobody
// knows right now, the list could not be read or does not hold the model. It
// never says that the model lacks the level.
var ErrLevelsUnknown = errors.New("the levels are unknown")

type levelsUnknown string

func (e levelsUnknown) Error() string      { return string(e) }
func (levelsUnknown) Is(target error) bool { return target == ErrLevelsUnknown }

// ModelEfforts is the check of a coder whose levels belong to each model and
// come out of a list its CLI prints, here and nowhere else: for a pick being
// saved, a session being started and a turn. A CLI that runs a level its
// model does not list at some other level without a word is why the check
// is the cockpit's.
type ModelEfforts struct {
	// List is what a refusal names as the source of the levels, a command or
	// the CLI.
	List string
	// NeedsModel is the refusal of a level without a model to belong to.
	NeedsModel error
	// Levels answers the levels one model takes, whether the list holds the
	// model at all and an error where the list could not be read.
	Levels func(model string) ([]string, bool, error)
}

// Check answers whether model takes level, with the sentence that says what
// it takes otherwise. A model the list does not hold and a list that could
// not be read refuse the level as unknown (ErrLevelsUnknown), never as one
// the model lacks.
func (m ModelEfforts) Check(model, level string) error {
	if level == "" {
		return nil
	}
	if model == "" {
		return m.NeedsModel
	}
	unread := levelsUnknown(fmt.Sprintf("%s did not answer, so the levels of %s are unknown.", m.List, model))
	if m.Levels == nil {
		return unread
	}
	levels, listed, err := m.Levels(model)
	switch {
	case err != nil:
		return unread
	case slices.Contains(levels, level):
		return nil
	case !listed:
		return levelsUnknown(fmt.Sprintf("%s does not list %s, so its levels are unknown.", m.List, model))
	case len(levels) == 0:
		return fmt.Errorf("%s takes no effort level.", model)
	}
	return fmt.Errorf("%s takes the effort levels %s.", model, strings.Join(levels, ", "))
}

// CheckTurn is Check for a turn about to start, worded as the turn's
// refusal: a level the model lacks and one without a model are placed on the
// run like the CLI's own refusal, unknown levels fail the turn with their
// sentence.
func (m ModelEfforts) CheckTurn(model, level string) error {
	err := m.Check(model, level)
	switch {
	case err == nil, errors.Is(err, ErrLevelsUnknown):
		return err
	case errors.Is(err, m.NeedsModel):
		return assistant.ErrEffortNeedsModel
	}
	return assistant.UnknownEffort(level, model)
}

// effortRank orders levels the way the CLIs order theirs, from the least to
// the most; a provider's own word stands behind them, alphabetically.
var effortRank = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// SortEfforts puts levels in effortRank's order, what every effort select
// lists them in.
func SortEfforts(levels []string) {
	rank := func(level string) int {
		if i := slices.Index(effortRank, level); i >= 0 {
			return i
		}
		return len(effortRank)
	}
	slices.SortFunc(levels, func(a, b string) int {
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra - rb
		}
		return strings.Compare(a, b)
	})
}

// EffortStarting is the optional answer of a coder's runtime to whether its
// terminal starts at one of the coder's levels (EffortKeeper). A runtime
// answers true only where its CLI is known to run a terminal at the level it
// was started at. Every other terminal starts at the CLI's own level: its
// start offers no effort, a start that names one is refused, and a start
// effort stored for it stands nowhere, see ModelDefaultsFor.
type EffortStarting interface {
	StartsAtEffort() bool
}

func startsAtEffort(c Coder) bool {
	starting, ok := c.SessionRuntime().(EffortStarting)
	return ok && starting.StartsAtEffort()
}

// StartEffortsFor is EffortsFor for a terminal's start, none and false for a
// coder whose terminal starts at the CLI's own level.
func StartEffortsFor(c Coder) ([]string, bool) {
	if !startsAtEffort(c) {
		return nil, false
	}
	return EffortsFor(c)
}

// CheckStartEffortFor is CheckEffortFor for a terminal's start, which refuses
// every level where the terminal takes none.
func CheckStartEffortFor(c Coder, model, level string) error {
	if _, takes := EffortsFor(c); level == "" || !takes || startsAtEffort(c) {
		return CheckEffortFor(c, model, level)
	}
	return errors.New("This coder takes an effort level on assistant turns only. Its terminal starts at the CLI's level.")
}

// ModelDefaultsFor reads a coder's stored defaults, without a start effort
// for a coder whose terminal takes none. The start effort also stands behind
// an assistant's chat, so a level stored for such a start would move turns
// from a place its settings page no longer shows.
func ModelDefaultsFor(c Coder, store *settings.Store) assistant.ModelDefaults {
	defaults := assistant.ModelDefaultsFor(store, c.ID())
	if !startsAtEffort(c) {
		defaults.StartEffort = ""
	}
	return defaults
}
