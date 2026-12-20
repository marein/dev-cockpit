package codex

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

// codexModelsNote is the line under every select over codex's list.
const codexModelsNote = "List from codex debug models, cached one minute."

// modelListTTL is how long what `codex debug models` printed is trusted
// before the next read starts a refresh. The command renders codex's own
// catalog, which codex keeps current against the account itself, in about
// 30 ms (measured on 0.172.0), so a short span lets the list follow a plan's
// change soon.
const modelListTTL = time.Minute

// modelListMaxOutput caps what one run may print. The catalog carries every
// model's whole instruction template and was 837991 bytes for 12 models on
// 0.172.0, so this holds several times that, and an output that reaches it
// is not a catalog.
const modelListMaxOutput = 16 << 20

// catalogEntry is one model of codex's catalog: the slug a session starts
// on, whether codex's own picker lists it, and the effort levels it takes.
type catalogEntry struct {
	Name   string
	Listed bool
	Levels []string
}

// ModelRepository implements coder.ModelKeeper, the one list the New coder
// dialog and the assistant's selects both read.
func (p *Coder) ModelRepository() coder.ModelRepository { return p.models }

// cliModels are the CLI's own names, out of the cache that refreshes itself,
// each with the levels it takes. A model the catalog hides is left out the
// way codex's own model picker leaves it out, it lists visibility list alone
// (verified on 0.172.0: gpt-reserve and codex-auto-review stand there
// hidden).
func (p *Coder) cliModels() []coder.Model {
	var models []coder.Model
	for _, entry := range p.modelCache.Entries(time.Now()) {
		if entry.Listed {
			models = append(models, coder.Model{Name: entry.Name, Efforts: entry.Levels})
		}
	}
	return models
}

// listModels runs `codex debug models`, codex's own catalog for the account
// it is logged in with. models_cache.json behind it is codex's cache and its
// shape is codex's business, the command is the surface codex offers: it
// prints the same catalog, refreshed where codex finds it stale, and the
// cockpit never writes the file.
func listModels(ctx context.Context) ([]catalogEntry, error) {
	out, err := coder.RunListCommand(ctx, modelListMaxOutput, "codex", "debug", "models")
	if err != nil {
		return nil, err
	}
	return parseCatalog([]byte(out))
}

// parseCatalog reads the slugs a session can be started on out of the
// catalog, in codex's own order, each with whether codex's picker lists it
// and its supported_reasoning_levels. A slug no session could carry is
// dropped, and one listed twice is read once, the first time. A level is
// read under the levels rule and one it refuses dropped, the rest in
// coder.SortEfforts's order (0.172.0 names low to max, some models ultra
// behind it).
func parseCatalog(data []byte) ([]catalogEntry, error) {
	var catalog struct {
		Models []struct {
			Slug       string `json:"slug"`
			Visibility string `json:"visibility"`
			Levels     []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &catalog); err != nil {
		return nil, err
	}
	var entries []catalogEntry
	for _, m := range catalog.Models {
		name, err := assistant.CleanModel(m.Slug)
		if err != nil || name == "" || slices.ContainsFunc(entries, func(e catalogEntry) bool { return e.Name == name }) {
			continue
		}
		entry := catalogEntry{Name: name, Listed: m.Visibility == "list"}
		for _, l := range m.Levels {
			if level, err := assistant.CleanEffort(l.Effort); err == nil && level != "" && !slices.Contains(entry.Levels, level) {
				entry.Levels = append(entry.Levels, level)
			}
		}
		coder.SortEfforts(entry.Levels)
		entries = append(entries, entry)
	}
	return entries, nil
}

// errEffortNeedsModel is an effort without a model. Which model codex runs
// on without --model is its configuration's business, one of several files
// and profiles, so a level is only ever checked against a model picked here.
var errEffortNeedsModel = errors.New("Codex takes an effort only with a model, each model has its own levels.")

// modelLevels answers the levels the named model takes and whether the
// catalog holds it at all, a hidden model included, looked up once more in a
// fresh catalog where the cache lacks it (coder.ModelList.Find). It answers
// an error where the catalog could not be read, so a level is never refused
// as one the model lacks while nobody knows what it takes.
func (p *Coder) modelLevels(name string) ([]string, bool, error) {
	entry, ok, err := p.modelCache.Find(func(e catalogEntry) bool { return e.Name == name })
	return entry.Levels, ok, err
}

// efforts is the check of a level against its model's levels in the
// catalog. codex checks no level itself (0.172.0): one the API does not know
// fails the turn with its 400, ultra on a model that lists max at most runs
// at max and none on such a model is sent as it is, so a level stands only
// where the catalog lists it for that model.
func (p *Coder) efforts() coder.ModelEfforts {
	return coder.ModelEfforts{List: "codex debug models", NeedsModel: errEffortNeedsModel, Levels: p.modelLevels}
}

// Efforts implements coder.EffortKeeper: every level a listed model of the
// cached catalog takes, in coder.SortEfforts's order, so a level stands here
// as soon as one model takes it, and the model a start or a turn names is
// what decides, see CheckEffort.
func (p *Coder) Efforts() []string {
	var levels []string
	for _, entry := range p.modelCache.Entries(time.Now()) {
		for _, level := range entry.Levels {
			if entry.Listed && !slices.Contains(levels, level) {
				levels = append(levels, level)
			}
		}
	}
	coder.SortEfforts(levels)
	return levels
}

// CheckEffort implements coder.EffortKeeper per model.
func (p *Coder) CheckEffort(model, level string) error {
	return p.efforts().Check(model, level)
}
