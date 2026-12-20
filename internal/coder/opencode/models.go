package opencode

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

// opencodeModelsNote is the line under every select over opencode's list.
const opencodeModelsNote = "List from opencode models, cached ten minutes."

// modelEntry is one model of `opencode models --verbose`: the provider/model
// name a turn is started under, the bound the metadata printed under that
// name puts on what a turn may send, and the effort levels it takes.
type modelEntry struct {
	Name string
	// Window is the prompt bound out of the model's metadata, see window,
	// zero where the block named none or could not be read, which reads as
	// unknown.
	Window int
	// Variants are the levels the model takes, see variants, none where the
	// block named none.
	Variants []string
}

// modelMetadata is what is read out of the block under a name: the two limits
// the window is resolved from and the variants, the costs and capabilities
// beside them are opencode's business.
type modelMetadata struct {
	Limit struct {
		Context int `json:"context"`
		Input   int `json:"input"`
	} `json:"limit"`
	Variants map[string]json.RawMessage `json:"variants"`
}

// ModelRepository implements coder.ModelKeeper, the one list the New coder
// dialog and the assistant's selects both read.
func (p *Coder) ModelRepository() coder.ModelRepository { return p.models }

// cliModels are the CLI's own names: what `opencode models` printed the last
// time it ran, one provider/model per line, out of the cache that refreshes
// itself, in opencode's own order, each with the variants it names.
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
// same cached list the selects read (window, over its metadata), so the two
// cannot come out of different lists. Zero for a name the list does not hold,
// for a list that never came back and for a model whose metadata named no
// bound, all of which read as unknown. The name is the provider/model form
// the list prints, compared as it stands.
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
// opencode answered with before it refreshed its own (1.19.0 answers its
// first run under a fresh cache directory out of the catalog it ships, and
// the next one out of the catalog it fetched meanwhile, other free models).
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
// coder.SortEfforts's order. opencode's levels are the variants each model
// names in `opencode models --verbose`, so a level stands here as soon as one
// model takes it, and the model a turn names is what decides, see
// modelVariants.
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

// modelListTTL is how long what `opencode models` printed is trusted before
// the next read starts a refresh. The command boots opencode's JavaScript
// runtime and takes over a second.
const modelListTTL = 10 * time.Minute

// modelListMaxOutput caps what one run may print. A verbose list is about one
// and a half kilobytes per model (37928 bytes for 26 models, measured on
// 1.18.32), so this holds a few thousand models, and an output that reaches
// it is not a list.
const modelListMaxOutput = 4 << 20

// listModels runs `opencode models --verbose` and reads its lines. The
// verbose form costs the same run as the plain one, measured on 1.18.32, and
// is the only place the installed CLI says how much context a model holds.
func listModels(ctx context.Context) ([]modelEntry, error) {
	out, err := coder.RunListCommand(ctx, modelListMaxOutput, "opencode", "models", "--verbose")
	if err != nil {
		return nil, err
	}
	return parseModelList(out), nil
}

// parseModelList reads `opencode models --verbose`: one provider/model per
// line, each followed by its metadata as one pretty printed JSON object, from
// the line that opens the brace in its first column to the line that is
// nothing but the closing one, the braces nested inside standing indented. A
// block printed on one line is that line. A block is read for the name
// directly above it and for nothing else, so a block under a line that is no
// name is read past instead of landing on the model before it. Everything
// else is dropped: a blank line, a warning opencode prints on the way, a name
// no turn could carry. A block that cannot be read leaves its model without a
// bound rather than the list without the model, so a select still offers what
// the ring cannot measure. The plain list, names without blocks, reads the
// same way with every bound unknown. The order is opencode's own, which puts
// a provider's models together.
func parseModelList(text string) []modelEntry {
	var out []modelEntry
	var block []string
	inBlock := false
	// owner is whether the newest entry is still waiting for its block.
	owner := false
	for _, line := range strings.Split(text, "\n") {
		switch {
		case inBlock:
			block = append(block, line)
			if line != "}" {
				continue
			}
			inBlock = false
			if owner {
				out[len(out)-1].read(strings.Join(block, "\n"))
				owner = false
			}
		case strings.HasPrefix(line, "{"):
			block = append(block[:0], line)
			if strings.HasSuffix(strings.TrimSpace(line), "}") {
				if owner {
					out[len(out)-1].read(line)
					owner = false
				}
				continue
			}
			inBlock = true
		default:
			owner = false
			name, err := assistant.CleanModel(line)
			if err != nil || name == "" || !strings.Contains(name, "/") {
				continue
			}
			out = append(out, modelEntry{Name: name})
			owner = true
		}
	}
	return out
}

// read fills an entry out of the metadata block under its name. A block that
// cannot be read leaves the entry as it was, without a bound and without
// variants.
func (e *modelEntry) read(block string) {
	var meta modelMetadata
	if err := json.Unmarshal([]byte(block), &meta); err != nil {
		return
	}
	e.Window = meta.window()
	e.Variants = meta.variants()
}

// variants are the keys of a block's `variants` object, each a level the
// model takes behind `opencode run --variant`, every one read under the
// levels rule and a key it refuses dropped, in
// coder.SortEfforts's order (1.19.0 names none, minimal, low, medium, high,
// xhigh and max, a model some of them and some none at all).
func (m modelMetadata) variants() []string {
	var levels []string
	for key := range m.Variants {
		if level, err := assistant.CleanEffort(key); err == nil && level != "" {
			levels = append(levels, level)
		}
	}
	coder.SortEfforts(levels)
	return levels
}

// window is the bound one metadata block puts on a prompt: `limit.input`
// where the block names one, else `limit.context`, else zero, which reads as
// unknown. That is the bound opencode's own compaction check reads (1.18.32,
// its isOverflow measures a turn's tokens against `limit.input` less a
// reserve where the model names one, and against `limit.context` less the
// output allowance otherwise; the reserve and the allowance are its margins
// and stay out of the bound, the way claude's autocompact margin stays out
// of its window). `limit.input` is what a provider caps the prompt at below
// the whole window, and for the github-copilot provider it is number for
// number copilot's own `max_prompt_tokens`, the bound the copilot rows of
// the table in `internal/assistant` carry. The TUI's own percent reads
// against `limit.context`, which for a model with an input bound stands
// well past the point where the session compacts. A zero input reads as
// none, the way opencode reads it.
func (m modelMetadata) window() int {
	if m.Limit.Input > 0 {
		return m.Limit.Input
	}
	if m.Limit.Context > 0 {
		return m.Limit.Context
	}
	return 0
}
