package antigravity

import (
	"path/filepath"
	"time"

	"github.com/marein/dev-cockpit/internal/clirun"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/settings"
	"github.com/marein/dev-cockpit/internal/terminal"
)

// agy (Antigravity CLI, verified against 1.5.30) keeps everything under one
// folder, ~/.gemini. What a person configures lives under config/: the global
// AGENTS.md, the custom agents and the skills. What the CLI keeps for itself
// lives under antigravity-cli/: settings.json with the trusted folders, one
// SQLite database per conversation below conversations/, an index of them in
// conversation_summaries.db and a folder per conversation below brain/. Every
// conversation write stays with the CLI.

const (
	geminiDir = ".gemini"
	appDir    = "antigravity-cli"
	configDir = "config"
)

type Coder struct {
	tools           []string
	agents          coder.AgentRepository
	sessions        *sessionRepository
	skills          coder.SkillRepository
	assistantSkills coder.AssistantSkills
	instructions    coder.GlobalInstructions
	runtime         coder.SessionRuntime
	controls        terminal.ControlMapper
	// modelCache is what `agy models` printed, cached, and models the
	// repository over it, see models.go.
	modelCache *coder.ModelList[string]
	models     coder.ModelRepository
	// runner is the conversation capability, nil without a state directory
	// to keep the conversations of assistants in.
	runner         *runner
	assistantProbe *coder.CapabilityProbe
}

// New builds the agy coder. stateDir is the cockpit's state directory, where
// the status line of its sessions reports to, see StatusLineCommand. store is
// where the model repository keeps the names it was told to remember; nil
// keeps them in memory.
func New(stateDir string, store *settings.Store) *Coder {
	root := geminiRoot()
	config := filepath.Join(root, configDir)
	app := filepath.Join(root, appDir)
	sessions := newSessionRepository(app, newAssistantSessions(stateDir))
	c := &Coder{
		tools:           []string{"agy"},
		agents:          agentRepository{dir: filepath.Join(config, "agents")},
		sessions:        sessions,
		skills:          coder.NewStandardSkillRepository(filepath.Join(config, "skills"), coder.FieldKeys{}),
		assistantSkills: assistantSkills{root: root},
		instructions:    coder.NewFileGlobalInstructions(filepath.Join(config, "AGENTS.md")),
		runtime:         runtime{binary: clirun.Executable(), stateDir: stateDir, life: newLife, sessions: sessions},
		controls:        controlMapper{base: terminal.DefaultControlMapper()},
		modelCache:      coder.NewModelList(modelListTTL, listModels),
	}
	c.models = coder.NewModelRepository(store, "antigravity", modelsNote, c.cliModels)
	if sessions.assistant != nil {
		c.runner = &runner{sessions: sessions, signedOut: agySignedOut, skills: c.assistantSkills}
		c.assistantProbe = coder.NewCapabilityProbe(probeAssistant, 10*time.Second)
	}
	return c
}

func (p *Coder) ID() string                                   { return "antigravity" }
func (p *Coder) RequiredTools() []string                      { return p.tools }
func (p *Coder) AgentRepository() coder.AgentRepository       { return p.agents }
func (p *Coder) SessionRepository() coder.SessionRepository   { return p.sessions }
func (p *Coder) SkillRepository() coder.SkillRepository       { return p.skills }
func (p *Coder) AssistantSkills() coder.AssistantSkills       { return p.assistantSkills }
func (p *Coder) GlobalInstructions() coder.GlobalInstructions { return p.instructions }
func (p *Coder) SessionRuntime() coder.SessionRuntime         { return p.runtime }
func (p *Coder) ControlMapper() terminal.ControlMapper        { return p.controls }

func (p *Coder) WorkdirFiles() []string {
	return []string{"AGENTS.md", "GEMINI.md", "CLAUDE.md"}
}

// ActivityProfile: agy's status line reports every turn of a session from
// its start, its end after Escape and Ctrl+C included, see StatusLine, so
// neither its transcript nor its screen has a vote. The transcript dates a
// step by when it began, not when it ended, and an idle agy sends its
// terminal modes again every two seconds (verified on 1.5.30), so its screen
// never rests. The cap is the backstop for a run the status line missed.
func (p *Coder) ActivityProfile() coder.ActivityProfile {
	return coder.ActivityProfile{OpenTurnCap: 30 * time.Minute}
}

func geminiRoot() string {
	home, err := filesystem.HomeDir()
	if err != nil {
		home = "/root"
	}
	return filepath.Join(home, geminiDir)
}
