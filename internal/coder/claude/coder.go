package claude

import (
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/clirun"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/coder/claude/statusline"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/ollama"
	"github.com/marein/dev-cockpit/internal/settings"
	"github.com/marein/dev-cockpit/internal/terminal"
)

// endOfOptions terminates claude's own flag parsing, so the operand behind it is
// taken as text even when it starts with a dash. claude's prompt is a positional
// argument, and a positional that looks like an option is parsed as one: the
// paste "-dxdebug.idekey=PHPSTORM" arrives as the short flag -d with a filter,
// the prompt is gone, and a print run ends with "Input must be provided", which
// the turn reports as a coder that stopped before it finished. Values behind a
// flag like --session-id, --resume, --name or --agent are safe, claude takes the
// next argument whatever it looks like.
const endOfOptions = "--"

type Coder struct {
	tools  []string
	agents coder.AgentRepository
	// sessions is held as its own type, not as the interface: a session's
	// transcript is also what says whether its turn is over, see activity.go.
	sessions        *sessionRepository
	skills          coder.SkillRepository
	assistantSkills coder.AssistantSkills
	instructions    coder.GlobalInstructions
	runtime         coder.SessionRuntime
	controls        terminal.ControlMapper
	models          coder.ModelRepository
	launcher        *ollama.Client
	launched        *ollamaSessions
	// runner is probed on first use, see assistant.go. A CLI without the flags
	// a turn needs loses the conversations only, never its terminal.
	assistantProbe *coder.CapabilityProbe
	runner         *runner
}

// New builds the claude coder. notifyInbox is the directory the injected
// Stop/Notification hooks drop their event files into; empty disables the
// hook injection. store is where the model repository keeps the names it
// was told to remember and where the status line mode is read; nil keeps the
// names in memory and the status line on its default.
func New(stateDir, notifyInbox string, store *settings.Store, launcher *ollama.Client) *Coder {
	home, err := filesystem.HomeDir()
	if err != nil {
		home = "/root"
	}
	stateRoot := filepath.Join(home, ".claude", "projects")
	launched := newOllamaSessions(stateDir)
	c := &Coder{
		tools:           []string{"claude"},
		agents:          coder.NewStandardAgentRepository(filepath.Join(home, ".claude", "agents"), ".md", coder.FieldKeys{Tools: "tools", Model: true}),
		sessions:        &sessionRepository{stateRoot: stateRoot, ollama: launched},
		skills:          coder.NewStandardSkillRepository(filepath.Join(home, ".claude", "skills"), coder.FieldKeys{Tools: "allowed-tools", Model: true}),
		assistantSkills: newAssistantSkills(home),
		instructions:    coder.NewFileGlobalInstructions(filepath.Join(home, ".claude", "CLAUDE.md")),
		controls:        controlMapper{base: terminal.DefaultControlMapper()},
		launcher:        launcher,
		launched:        launched,
	}
	run := runtime{
		notifyInbox:  notifyInbox,
		statusLine:   statusline.ConfigPath(stateDir),
		userSettings: filepath.Join(home, ".claude", "settings.json"),
		store:        store,
		launcher:     launcher,
		sessions:     launched,
	}
	if binary := clirun.Executable(); binary != "" {
		run.statusLineCommand = statusline.Command(binary, stateDir)
	}
	c.runtime = run
	c.models = modelRepository{ModelRepository: coder.NewModelRepository(store, "claude", claudeModelsNote, c.cliModels), launcher: launcher}
	c.assistantProbe = coder.NewCapabilityProbe(c.probeAssistant, 10*time.Second)
	return c
}

// claudeModels are the names a claude session and a turn are offered: the
// aliases, each always the newest model of its family, which is what keeps
// this list current without a list command, claude has none. A full name
// works too and is typed, and the repository then remembers it.
var claudeModels = []string{"fable", "opus", "sonnet", "haiku"}

// claudeEfforts are the levels `claude --effort` takes, from its own help
// (Claude Code 2.1.302). claude applies a level as far as the model goes: a
// model without effort runs without one and a level above a model's top runs
// at that top, by claude's own model knowledge, so no model refuses a level.
var claudeEfforts = []string{"low", "medium", "high", "xhigh", "max"}

// Efforts implements coder.EffortKeeper.
func (p *Coder) Efforts() []string { return slices.Clone(claudeEfforts) }

// CheckEffort implements coder.EffortKeeper over the whole list: claude
// itself fits a level to the model, so no model refuses one.
func (p *Coder) CheckEffort(_, level string) error {
	_, err := assistant.CleanEffortIn(level, claudeEfforts)
	return err
}

// claudeModelsNote is the line under every select over that list.
const claudeModelsNote = "Aliases, always the newest of each family."

const ollamaModelsNote = "ollama/ names run through Ollama, cloud models only."

// ModelRepository implements coder.ModelKeeper, the one list the New coder
// dialog and the assistant's selects both read.
func (p *Coder) ModelRepository() coder.ModelRepository { return p.models }

func (p *Coder) cliModels() []coder.Model {
	models := make([]coder.Model, 0, len(claudeModels))
	for _, name := range claudeModels {
		models = append(models, coder.Model{Name: name})
	}
	for _, m := range p.launcher.Models() {
		name, err := assistant.CleanModel(m.Name)
		if err != nil || name == "" {
			continue
		}
		models = append(models, coder.Model{Name: ollama.Prefix + name, Source: ollama.Executable})
	}
	return models
}

type modelRepository struct {
	coder.ModelRepository
	launcher *ollama.Client
}

func (r modelRepository) Note() string {
	if ollama.Available() {
		return claudeModelsNote + " " + ollamaModelsNote
	}
	return claudeModelsNote
}

func (r modelRepository) Add(raw string) error {
	name, err := assistant.CleanModel(raw)
	if err != nil {
		return err
	}
	if bare, ok := ollamaPick(name); ok {
		if bare, err = assistant.CleanModel(bare); err != nil {
			return err
		}
		return r.launcher.Add(bare)
	}
	return r.ModelRepository.Add(name)
}

func (r modelRepository) Delete(raw string) error {
	name, err := assistant.CleanModel(raw)
	if err != nil {
		return err
	}
	if _, ok := ollamaPick(name); ok {
		return fmt.Errorf("%s is managed on the Ollama settings page.", name)
	}
	return r.ModelRepository.Delete(name)
}

func (p *Coder) Launcher(model string) string {
	if _, ok := ollamaPick(model); ok {
		return ollama.Executable
	}
	return ""
}

func (p *Coder) CheckModel(name string) error {
	if p.Launcher(name) != "" {
		return p.launcher.Check()
	}
	return nil
}

func (p *Coder) SessionModel(sessionID string) string {
	if name := p.launched.modelOf(sessionID); name != "" {
		return ollama.Prefix + name
	}
	return ""
}

// BeforeSessionDelete implements coder.SessionDeleteWatcher. Coder deletes,
// assistant deletes and the end of a check or a trigger all remove a
// transcript through the one repository, so the hook sits there.
func (p *Coder) BeforeSessionDelete(hook func(sessionID string)) { p.sessions.onDelete = hook }

func (p *Coder) ID() string                                   { return "claude" }
func (p *Coder) RequiredTools() []string                      { return p.tools }
func (p *Coder) AgentRepository() coder.AgentRepository       { return p.agents }
func (p *Coder) SessionRepository() coder.SessionRepository   { return p.sessions }
func (p *Coder) SkillRepository() coder.SkillRepository       { return p.skills }
func (p *Coder) AssistantSkills() coder.AssistantSkills       { return p.assistantSkills }
func (p *Coder) GlobalInstructions() coder.GlobalInstructions { return p.instructions }
func (p *Coder) SessionRuntime() coder.SessionRuntime         { return p.runtime }
func (p *Coder) ControlMapper() terminal.ControlMapper        { return p.controls }

func (p *Coder) WorkdirFiles() []string {
	return []string{"CLAUDE.md", "CLAUDE.local.md", "AGENTS.md"}
}

// ActivityProfile: the hooks report every turn from the session's start, see
// TurnSignal, so the screen never stands in. The transcript is watched for
// the two moments no hook reports, see readActivity. Interrupt keys count
// because an abort before the first answer writes nothing at all, while the
// same keys inside a tool call are left to the record, which an abort there
// provably writes. The cap is the backstop for an abort that happened past
// the cockpit's hands.
func (p *Coder) ActivityProfile() coder.ActivityProfile {
	return coder.ActivityProfile{
		WatchRecord:   true,
		InterruptKeys: true,
		OpenTurnCap:   30 * time.Minute,
	}
}
