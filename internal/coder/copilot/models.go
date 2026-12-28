package copilot

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

// copilotEfforts are the levels `copilot --reasoning-effort` takes, from its
// own help (GitHub Copilot CLI 1.0.98, the same on 1.0.126). Which model takes
// which level only copilot knows: a turn refuses a level the model does not
// take, see effortRefusal, while the terminal runs such a model at its own
// level without a word (1.0.104), so the terminal takes no level.
var copilotEfforts = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// autoModel is copilot's own pick of the model, and autoEffort the one level
// it takes: a turn on it refuses every other level (1.0.104, `Model "auto"
// does not support reasoning effort configuration`).
const (
	autoModel  = "auto"
	autoEffort = "none"
)

// Efforts implements coder.EffortKeeper.
func (p *Coder) Efforts() []string { return slices.Clone(copilotEfforts) }

// CheckEffort implements coder.EffortKeeper over the whole list, and for
// auto over autoEffort, the one model whose levels are known here.
func (p *Coder) CheckEffort(model, level string) error {
	level, err := assistant.CleanEffortIn(level, copilotEfforts)
	if err != nil || level == "" || model != autoModel || level == autoEffort {
		return err
	}
	return errors.New("Copilot's auto takes only the effort level none.")
}

// copilotModelsNote is the line under every select over copilot's list. A guest
// of a shared link reads it too, so it never says you.
const copilotModelsNote = "The list holds auto, Copilot's recent models and names added in the cockpit."

// ModelRepository implements coder.ModelKeeper, the one list the New coder
// dialog and the assistant's selects both read.
func (p *Coder) ModelRepository() coder.ModelRepository { return p.models }

// cliModels are the CLI's own names: auto, which lets copilot pick, then the
// models the user ran recently, which is what copilot's own config remembers.
// There is no list command, so every other name is typed.
func (p *Coder) cliModels() []coder.Model {
	models := []coder.Model{{Name: autoModel, Efforts: []string{autoEffort}}}
	if data, err := os.ReadFile(p.config); err == nil {
		for _, name := range recentModels(data) {
			models = append(models, coder.Model{Name: name})
		}
	}
	return models
}

// recentModels reads recentModelIds out of copilot's config.json. The file
// opens with comment lines before the JSON, which no JSON reader takes, so
// those are dropped first; a file that cannot be read after that is an empty
// list, the way a missing one is. auto is the select's own first entry and is
// not repeated, and a name no session could carry is left out.
func recentModels(data []byte) []string {
	var kept []string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "//") {
			continue
		}
		kept = append(kept, line)
	}
	var config struct {
		Recent []string `json:"recentModelIds"`
	}
	if err := json.Unmarshal([]byte(strings.Join(kept, "\n")), &config); err != nil {
		return nil
	}
	var out []string
	for _, raw := range config.Recent {
		name, err := assistant.CleanModel(raw)
		if err != nil || name == "" || name == autoModel || slices.Contains(out, name) {
			continue
		}
		out = append(out, name)
	}
	return out
}
