package opencode

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

// opencodeModelsNote is the line under every select over opencode's list.
const opencodeModelsNote = "List from OpenCode, cached ten minutes."

// modelEntry is one model of the list: the provider/model name a turn is
// started under, the bound on what a turn may send, and the effort levels it
// takes.
type modelEntry struct {
	Name string
	// Window is the prompt bound, see window, zero where the model named
	// none, which reads as unknown.
	Window int
	// Variants are the levels the model takes, see levels.
	Variants []string
}

// modelInfo is what is read of one model of `GET /api/model`.
type modelInfo struct {
	ID         string `json:"id"`
	ProviderID string `json:"providerID"`
	Limit      struct {
		Context int `json:"context"`
		Input   int `json:"input"`
	} `json:"limit"`
	Variants []modelVariant `json:"variants"`
}

type modelVariant struct {
	ID string `json:"id"`
}

// ModelRepository implements coder.ModelKeeper, the one list the New coder
// dialog and the assistant's selects both read.
func (p *Coder) ModelRepository() coder.ModelRepository { return p.models }

// cliModels are opencode's own names out of the cache that refreshes itself,
// each with the levels it takes.
func (p *Coder) cliModels() []coder.Model {
	if p.modelCache == nil {
		return nil
	}
	entries := p.modelCache.Entries(time.Now())
	models := make([]coder.Model, len(entries))
	for i, entry := range entries {
		models[i] = coder.Model{Name: entry.Name, Efforts: entry.Variants}
	}
	return models
}

// modelWindow is the bound a model's prompt is measured against, out of the
// same cached list the selects read, so the two cannot come out of different
// lists. Zero for a name the list does not hold, for a list that never came
// back and for a model that names no bound, all of which read as unknown. The
// name is the provider/model form of the list, compared as it stands.
func (p *Coder) modelWindow(name string) int {
	if p.modelCache == nil {
		return 0
	}
	for _, entry := range p.modelCache.Entries(time.Now()) {
		if entry.Name == name {
			return entry.Window
		}
	}
	return 0
}

// modelVariants answers the levels the named model takes and whether the list
// holds the model at all, looked up once more in a fresh list where the cache
// lacks it (coder.ModelList.Find): the cached list can be the catalog
// opencode answered with before it refreshed its own.
//
// It answers an error where the list could not be read at all, or where the
// coder has none, so a level is never refused as one the model lacks while
// nobody knows what it takes.
func (p *Coder) modelVariants(name string) ([]string, bool, error) {
	if p.modelCache == nil {
		return nil, false, errVariantsUnknown
	}
	entry, ok, err := p.modelCache.Find(func(e modelEntry) bool { return e.Name == name })
	return entry.Variants, ok, err
}

// Efforts implements coder.EffortKeeper: every level a cached model takes, in
// coder.SortEfforts's order. A level stands here as soon as one model takes it,
// the model a turn names decides, see modelVariants.
func (p *Coder) Efforts() []string {
	if p.modelCache == nil {
		return nil
	}
	var levels []string
	for _, entry := range p.modelCache.Entries(time.Now()) {
		for _, level := range entry.Variants {
			if !slices.Contains(levels, level) {
				levels = append(levels, level)
			}
		}
	}
	coder.SortEfforts(levels)
	return levels
}

// modelListTTL is how long the list is trusted before the next read starts a
// refresh, which boots a server and takes about a second.
const modelListTTL = 10 * time.Minute

// listModels asks a private server for the models. `opencode models` prints
// the same ones by name alone, without their windows and variants.
func listModels(ctx context.Context) ([]modelEntry, error) {
	serveLoad.Lock()
	defer serveLoad.Unlock()
	s, err := startServe("")
	if err != nil {
		return nil, err
	}
	defer s.stop()
	return readModels(ctx, s)
}

func readModels(ctx context.Context, s *throwawayServe) ([]modelEntry, error) {
	if err := s.settle(ctx); err != nil {
		return nil, err
	}
	var infos []modelInfo
	if err := s.get(ctx, "/api/model", &infos); err != nil {
		return nil, err
	}
	return modelEntries(infos), nil
}

// modelEntries are the models a turn could carry, sorted by name like
// `opencode models` prints them, which keeps a provider's models together.
func modelEntries(infos []modelInfo) []modelEntry {
	var out []modelEntry
	for _, info := range infos {
		name, err := assistant.CleanModel(modelName(info.ProviderID, info.ID))
		if err != nil || !strings.Contains(name, "/") {
			continue
		}
		out = append(out, modelEntry{Name: name, Window: info.window(), Variants: info.levels()})
	}
	slices.SortFunc(out, func(a, b modelEntry) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// defaultVariant is what opencode writes on a session that picked no variant,
// so it is no level even where a model lists it.
const defaultVariant = "default"

// levels are the variants of a model that read as a level, in
// coder.SortEfforts's order.
func (m modelInfo) levels() []string {
	var levels []string
	for _, variant := range m.Variants {
		if level, err := assistant.CleanEffort(variant.ID); err == nil && level != "" && level != defaultVariant {
			levels = append(levels, level)
		}
	}
	coder.SortEfforts(levels)
	return levels
}

// window is the bound a model puts on a prompt: `limit.input` where it names
// one, else `limit.context`, else zero, which reads as unknown. `limit.input`
// is what a provider caps the prompt at below the whole window, and what the
// session compacts against.
func (m modelInfo) window() int {
	if m.Limit.Input > 0 {
		return m.Limit.Input
	}
	return max(m.Limit.Context, 0)
}
