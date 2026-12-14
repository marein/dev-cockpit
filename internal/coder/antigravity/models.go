package antigravity

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

const modelsNote = "List from agy models, cached ten minutes."

// modelListTTL is how long what `agy models` printed is trusted. The command
// asks agy's backend for what the account may use, which changes with a plan
// and never between two selects.
const modelListTTL = 10 * time.Minute

const modelListMaxOutput = 1 << 20

// modelRow is one row of `agy models`: the slug, a tab and the display name
// (verified on 1.5.30, "gemini-4-hydrogen-high\tGemini 4 Hydrogen (High)").
// agy's headless docs print the column with spaces, which is taken too.
// Anything else agy prints is no row.
var modelRow = regexp.MustCompile(`^(\S+)(?:\t| {2,})\s*\S`)

// ModelRepository implements coder.ModelKeeper.
func (p *Coder) ModelRepository() coder.ModelRepository { return p.models }

func (p *Coder) cliModels() []coder.Model {
	names := p.modelCache.Entries(time.Now())
	models := make([]coder.Model, len(names))
	for i, name := range names {
		models[i] = coder.Model{Name: name}
	}
	return models
}

// listModels runs `agy models`, the models of the account agy is logged in
// with. Without a login agy exits 1 with nothing on standard output
// (verified on 1.5.30), a failed refresh that leaves the list empty.
func listModels(ctx context.Context) ([]string, error) {
	out, err := coder.RunListCommand(ctx, modelListMaxOutput, "agy", "models")
	if err != nil {
		return nil, err
	}
	return parseModels(out), nil
}

// parseModels reads the slugs in agy's order. --model takes the slug or the
// display name, the slug is the one without spaces.
func parseModels(out string) []string {
	var names []string
	for _, line := range strings.Split(out, "\n") {
		match := modelRow.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if match == nil {
			continue
		}
		name, err := assistant.CleanModel(match[1])
		if err != nil || name == "" || slices.Contains(names, name) {
			continue
		}
		names = append(names, name)
	}
	return names
}
