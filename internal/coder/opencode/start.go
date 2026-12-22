package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/marein/dev-cockpit/internal/coder"
)

// The TUI has no flag for an agent or a model, and its --prompt submits once,
// before its own lists have loaded: a chosen model then leaves the task unsent
// in the input, and a chosen agent is replaced by the first one (2.6.4). So
// the session is created ahead through opencode's API, with the task waiting
// in its inbox, and startPlugin starts it inside the TUI's private server,
// which nothing outside can reach.

// startEnv names the session startPlugin starts. It stands on the command of
// that one start, never in the session environment.
const startEnv = "DEV_COCKPIT_START_SESSION"

const startPluginFile = "dev-cockpit-start.js"

// startPlugin takes the variable away before it acts: opencode loads a plugin
// again when its configuration changes and once per open directory, and a
// second interrupt would end the running turn. An interrupt with resume is
// opencode's own way to go on with what waits in the inbox.
const startPlugin = `export default {
  id: "dev-cockpit-start",
  async setup(ctx) {
    const sessionID = process.env["` + startEnv + `"]
    if (!sessionID) return
    delete process.env["` + startEnv + `"]
    await ctx.session.interrupt({ sessionID, resume: true })
  },
}
`

func ensureStartPlugin() error {
	return ensureGeneratedFile(filepath.Join(configDir(), "plugins", startPluginFile), startPlugin)
}

// newSession is what a session is created with, everything but the directory
// optional.
type newSession struct {
	Workdir string
	Title   string
	// CockpitID keeps a conversation session addressable under the id the
	// cockpit chose, see assistant.go and session.go.
	CockpitID string
	AgentID   string
	Model     *modelRef
	// Task waits in the session's inbox until something starts it.
	Task string
}

// createFunc creates one opencode session and returns its id.
type createFunc func(newSession) (string, error)

// modelRef is a model as opencode's API takes it.
type modelRef struct {
	ProviderID string `json:"providerID"`
	ID         string `json:"id"`
	Variant    string `json:"variant,omitempty"`
}

// parseModel reads opencode's own form of a model, provider/model#variant. An
// empty name is no pick.
func parseModel(name string) (*modelRef, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	name, variant, _ := strings.Cut(name, "#")
	provider, id, _ := strings.Cut(name, "/")
	if provider == "" || id == "" {
		return nil, errors.New("OpenCode takes a model as provider/model.")
	}
	return &modelRef{ProviderID: provider, ID: id, Variant: variant}, nil
}

// PrepareStart implements coder.StartPreparer. When the session cannot be
// created, a start with a model or an agent is refused, it would come up on
// other ones. Any other start goes on plain: the session works, only its record
// appears late or without the coder's name.
func (r runtime) PrepareStart(start coder.SessionStart) (coder.SessionStart, error) {
	if r.create == nil {
		return start, nil
	}
	model, err := parseModel(start.Model)
	if err != nil {
		return start, err
	}
	if effort := strings.TrimSpace(start.Effort); effort != "" {
		if model == nil {
			return start, errEffortNeedsModel
		}
		model.Variant = effort
	}
	draft := newSession{
		Workdir: start.Workdir, Title: start.Name, AgentID: start.AgentID,
		Model: model, Task: strings.TrimSpace(start.Task),
	}
	if draft.Task != "" && r.ensureStarter != nil {
		err = r.ensureStarter()
	}
	var id string
	if err == nil {
		id, err = r.create(draft)
	}
	if err == nil {
		start.NativeID = id
		return start, nil
	}
	if draft.Model != nil || draft.AgentID != "" {
		return start, fmt.Errorf("OpenCode could not create the session: %w", err)
	}
	log.Printf("opencode: session could not be created ahead of the start, starting plain: %v", err)
	return start, nil
}

// createSession creates one session through opencode's own server API, the
// only surface that takes a title, metadata, an agent and a model at
// creation. The session row the server leaves behind is ordinary opencode
// state. A server that hangs is replaced once, see serveLoad.
func createSession(draft newSession) (string, error) {
	id, err := createSessionOnce(draft)
	if errors.Is(err, context.DeadlineExceeded) {
		log.Printf("opencode: the server hung while it created a session, trying another one: %v", err)
		return createSessionOnce(draft)
	}
	return id, err
}

func createSessionOnce(draft newSession) (string, error) {
	id, err := createOnServer(draft)
	if err != nil && id != "" {
		if gone := removeSession(id); gone != nil {
			log.Printf("opencode: the session %s without its task could not be deleted: %v", id, gone)
		}
		return "", err
	}
	return id, err
}

// createOnServer answers the id beside the error where the session stands
// without its task.
func createOnServer(draft newSession) (string, error) {
	serveLoad.Lock()
	defer serveLoad.Unlock()
	s, err := startServe(draft.Workdir)
	if err != nil {
		return "", err
	}
	defer s.stop()
	if draft.Model == nil && draft.Task != "" || draft.Model != nil && draft.Model.Variant == "" {
		model, err := shownModel(s, draft.AgentID, draft.Model)
		if errors.Is(err, context.DeadlineExceeded) {
			return "", err
		}
		if err != nil {
			log.Printf("opencode: the model and the variant the TUI shows could not be read, the server's defaults stand: %v", err)
		} else {
			draft.Model = model
		}
	}
	id, err := postSession(s, draft)
	if err != nil || draft.Task == "" {
		return id, err
	}
	return id, postTask(s, id, draft.Task)
}

func postSession(s *throwawayServe, draft newSession) (string, error) {
	payload := map[string]any{}
	if title := strings.TrimSpace(draft.Title); title != "" {
		payload["title"] = title
	}
	if draft.CockpitID != "" {
		payload["metadata"] = map[string]any{metadataKey: draft.CockpitID}
	}
	if draft.AgentID != "" {
		payload["agent"] = draft.AgentID
	}
	if draft.Model != nil {
		payload["model"] = draft.Model
	}
	ctx, cancel := context.WithTimeout(context.Background(), serveCall)
	defer cancel()
	status, answer, err := s.call(ctx, http.MethodPost, "/api/session", payload)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", apiRefusal(status, answer)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := readData(answer, &created); err != nil {
		return "", err
	}
	if _, err := validSessionID(created.ID); err != nil || !strings.HasPrefix(created.ID, "ses") {
		return "", errors.New("the opencode server named no session")
	}
	return created.ID, nil
}

// taskPatience bounds postTask, a var so a test does not wait it out.
var taskPatience = serveSettle + serveCall

// postTask leaves the task in the session's inbox without starting a turn,
// which would end with this server. It is the call that has the server load
// the directory first.
func postTask(s *throwawayServe, sessionID, task string) error {
	ctx, cancel := context.WithTimeout(context.Background(), taskPatience)
	defer cancel()
	status, answer, err := s.call(ctx, http.MethodPost, "/api/session/"+sessionID+"/prompt",
		map[string]any{"text": task, "resume": false})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return apiRefusal(status, answer)
	}
	return nil
}

// shownModel is the model the TUI shows for a new session of the agent, at
// the variant it shows beside it, which for a picked model is the only open
// question: the TUI runs a model at the variant last picked for it in the TUI
// itself, a variant a session was started at does not count. The server starts
// the task, and for a session without a model it takes the one of the newest
// session where none is configured. The TUI takes the one last picked in it
// instead, which it keeps in a file of its own, then the first of the list,
// and skips a model that is not offered (2.6.4). A picked model that is not
// offered stays as it is, nil is no pick and none offered.
func shownModel(s *throwawayServe, agentID string, picked *modelRef) (*modelRef, error) {
	ctx, cancel := context.WithTimeout(context.Background(), serveSettle+serveCall)
	defer cancel()
	if err := s.settle(ctx); err != nil {
		return nil, err
	}
	agent, err := agentModel(ctx, s, agentID)
	if err != nil {
		return nil, err
	}
	configured, err := configuredModel(ctx, s)
	if err != nil {
		return nil, err
	}
	var models []modelInfo
	if err := s.get(ctx, "/api/model", &models); err != nil {
		return nil, err
	}
	recent, variants := recentModels()
	var wanted []modelRef
	for _, ref := range []*modelRef{agent, configured} {
		if ref != nil {
			wanted = append(wanted, *ref)
		}
	}
	wanted = append(wanted, recent...)
	if picked != nil {
		wanted = []modelRef{*picked}
	} else if len(models) > 0 {
		wanted = append(wanted, modelRef{ProviderID: models[0].ProviderID, ID: models[0].ID})
	}
	for _, ref := range wanted {
		for _, model := range models {
			if model.ProviderID != ref.ProviderID || model.ID != ref.ID {
				continue
			}
			variant, saved := variants[modelName(ref.ProviderID, ref.ID)]
			for _, source := range []*modelRef{agent, configured} {
				if !saved && variant == "" && source != nil && source.ProviderID == ref.ProviderID && source.ID == ref.ID {
					variant = source.Variant
				}
			}
			ref.Variant = ""
			if variant != defaultVariant && slices.ContainsFunc(model.Variants, func(v modelVariant) bool { return v.ID == variant }) {
				ref.Variant = variant
			}
			return &ref, nil
		}
	}
	return picked, nil
}

// agentModel is the model the agent names, of opencode's default agent, the
// first one it lists, where none was picked.
func agentModel(ctx context.Context, s *throwawayServe, agentID string) (*modelRef, error) {
	var agents []struct {
		ID     string    `json:"id"`
		Mode   string    `json:"mode"`
		Hidden bool      `json:"hidden"`
		Model  *modelRef `json:"model"`
	}
	if err := s.get(ctx, "/api/agent", &agents); err != nil {
		return nil, err
	}
	for _, agent := range agents {
		if agent.ID == agentID || agentID == "" && agent.Mode != "subagent" && !agent.Hidden {
			return agent.Model, nil
		}
	}
	return nil, nil
}

// configuredModel is the model opencode's configuration names, the last file
// that names one wins. The answer is a plain list, unlike every other one of
// the API, and the server has split the model into its parts.
func configuredModel(ctx context.Context, s *throwawayServe) (*modelRef, error) {
	status, answer, err := s.call(ctx, http.MethodGet, "/api/config", nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, apiRefusal(status, answer)
	}
	var documents []struct {
		Info struct {
			Model *struct {
				ProviderID string `json:"providerID"`
				Model      string `json:"model"`
				Variant    string `json:"variant"`
			} `json:"model"`
		} `json:"info"`
	}
	if err := json.Unmarshal(answer, &documents); err != nil {
		return nil, err
	}
	for _, document := range slices.Backward(documents) {
		if model := document.Info.Model; model != nil {
			return &modelRef{ProviderID: model.ProviderID, ID: model.Model, Variant: model.Variant}, nil
		}
	}
	return nil, nil
}

// recentModels reads the models last picked in a TUI, newest first, and the
// variant last picked there for each model. Without the file there are none.
func recentModels() ([]modelRef, map[string]string) {
	raw, err := os.ReadFile(filepath.Join(stateDir(), "model.json"))
	if err != nil {
		return nil, nil
	}
	var stored struct {
		Recent []struct {
			ProviderID string `json:"providerID"`
			ModelID    string `json:"modelID"`
		} `json:"recent"`
		Variant map[string]string `json:"variant"`
	}
	if json.Unmarshal(raw, &stored) != nil {
		return nil, nil
	}
	recent := make([]modelRef, 0, len(stored.Recent))
	for _, model := range stored.Recent {
		recent = append(recent, modelRef{ProviderID: model.ProviderID, ID: model.ModelID})
	}
	return recent, stored.Variant
}
