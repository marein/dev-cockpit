package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ginsessions "github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
	coderantigravity "github.com/marein/dev-cockpit/internal/coder/antigravity"
	coderclaude "github.com/marein/dev-cockpit/internal/coder/claude"
	codercodex "github.com/marein/dev-cockpit/internal/coder/codex"
	codercopilot "github.com/marein/dev-cockpit/internal/coder/copilot"
	coderopencode "github.com/marein/dev-cockpit/internal/coder/opencode"
	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/ollama"
	"github.com/marein/dev-cockpit/internal/settings"
	"github.com/marein/dev-cockpit/internal/terminal"
	"github.com/marein/dev-cockpit/internal/tmux"
	"github.com/marein/dev-cockpit/internal/web/render"
)

type fiveAssistantCoders struct{}

func (fiveAssistantCoders) Available() []assistant.CoderInfo {
	return []assistant.CoderInfo{
		{ID: "claude", Label: "Claude"},
		{ID: "codex", Label: "Codex"},
		{ID: "copilot", Label: "Copilot"},
		{ID: "opencode", Label: "OpenCode"},
		{ID: "antigravity", Label: "Antigravity"},
		{ID: "missing", Label: "Missing"},
		{ID: "nilskills", Label: "NilSkills"},
	}
}

type nilSkillsCoder struct{}

func (nilSkillsCoder) ID() string                             { return "nilskills" }
func (nilSkillsCoder) RequiredTools() []string                { return nil }
func (nilSkillsCoder) AgentRepository() coder.AgentRepository { return nil }
func (nilSkillsCoder) SessionRepository() coder.SessionRepository {
	return nil
}
func (nilSkillsCoder) SkillRepository() coder.SkillRepository       { return nil }
func (nilSkillsCoder) GlobalInstructions() coder.GlobalInstructions { return nil }
func (nilSkillsCoder) SessionRuntime() coder.SessionRuntime         { return nil }
func (nilSkillsCoder) ControlMapper() terminal.ControlMapper        { return nil }
func (nilSkillsCoder) ActivityProfile() coder.ActivityProfile       { return coder.ActivityProfile{} }
func (nilSkillsCoder) AssistantSkills() coder.AssistantSkills       { return nil }

func writeTestSkill(t *testing.T, dir, name, content string) {
	t.Helper()
	full := filepath.Join(dir, name, "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func isolateSkillEnv(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir())
	for _, key := range []string{
		"CLAUDE_CONFIG_DIR",
		"CODEX_HOME",
		"COPILOT_HOME",
		"COPILOT_SKILLS_DIRS",
		"XDG_CONFIG_HOME",
		"OPENCODE_CONFIG",
		"OPENCODE_DISABLE_CLAUDE_CODE",
		"OPENCODE_DISABLE_CLAUDE_CODE_SKILLS",
		"OPENCODE_DISABLE_PROJECT_CONFIG",
	} {
		t.Setenv(key, "")
	}
	return home
}

func TestAssistantSkillsRequiresAuth(t *testing.T) {
	_, s := modelSettingsServer(t)
	s.cfg.AuthUsername = "admin"
	inst, err := s.assistants.Create("claude")
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.SetHTMLTemplate(render.HTMLTemplate(s.assets.assetPath, "test", "test", s.plugins, nil))
	r.Use(ginsessions.Sessions("session", cookie.NewStore([]byte("test-key"))))
	s.registerRoutes(r)

	browserRec := httptest.NewRecorder()
	r.ServeHTTP(browserRec, httptest.NewRequest(http.MethodGet, "/assistants/"+inst.ID+"/skills", nil))
	if browserRec.Code != http.StatusSeeOther || !strings.HasPrefix(browserRec.Header().Get("Location"), "/login") {
		t.Fatalf("browser unauthenticated GET = %d %q", browserRec.Code, browserRec.Header().Get("Location"))
	}

	jsonReq := httptest.NewRequest(http.MethodGet, "/assistants/"+inst.ID+"/skills", nil)
	jsonReq.Header.Set("Accept", "application/json")
	jsonRec := httptest.NewRecorder()
	r.ServeHTTP(jsonRec, jsonReq)
	if jsonRec.Code != http.StatusUnauthorized {
		t.Fatalf("json unauthenticated GET = %d %s", jsonRec.Code, jsonRec.Body.String())
	}
}

func TestAssistantSkillsIsOwnerOnly(t *testing.T) {
	if !neverForGuest("/assistants/a1/skills") {
		t.Fatal("expected /assistants/a1/skills to be refused for guests")
	}
	if guestMayRead(http.MethodGet, "/assistants/:id/skills") {
		t.Fatal("expected GET /assistants/:id/skills to be refused by guestMayRead")
	}
	sa := newSharedAssistant(t)
	base := sa.link(t, []string{"shop"}, sa.id)
	sa.notFound(t, "assistant skills", base+"/assistants/"+sa.id+"/skills")
}

func TestAssistantSkillsReturns404ForUnknownAssistant(t *testing.T) {
	_, s := modelSettingsServer(t)
	send, _ := ownerSession(t, s)
	rec := send(httptest.NewRequest(http.MethodGet, "/assistants/no-such-id/skills", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown assistant status = %d, want 404", rec.Code)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", rec.Header().Get("Cache-Control"))
	}
	var got struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	if got.Error != "Assistant not found." {
		t.Fatalf("error = %q, want %q", got.Error, "Assistant not found.")
	}
}

func TestAssistantSkillsAcrossAllFiveCodersAndFallbacks(t *testing.T) {
	home := isolateSkillEnv(t)
	writeTestSkill(t, filepath.Join(home, ".claude", "skills"), "claude-review", "---\nname: claude-review\ndescription: Review changes in Claude\n---\nbody\n")
	writeTestSkill(t, filepath.Join(home, ".claude", "skills"), "claude-plain", "---\nname: claude-plain\n---\nbody\n")
	writeTestSkill(t, filepath.Join(home, ".codex", "skills"), "codex-plan", "---\nname: codex-plan\ndescription: Plan with Codex\n---\nbody\n")
	writeTestSkill(t, filepath.Join(home, ".copilot", "skills"), "copilot-fix", "---\nname: copilot-fix\ndescription: Fix with Copilot\n---\nbody\n")
	writeTestSkill(t, filepath.Join(home, ".config", "opencode", "skills"), "opencode-audit", "---\nname: opencode-audit\ndescription: Audit with OpenCode\n---\nbody\n")
	writeTestSkill(t, filepath.Join(home, "team-skills"), "opencode-team", "---\ndescription: From the config\n---\nbody\n")
	if err := os.WriteFile(filepath.Join(home, ".config", "opencode", "opencode.json"), []byte(`{"skills":["~/team-skills","./own-skills","https://example.com/skills/"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestSkill(t, filepath.Join(home, ".gemini", "config", "skills"), "agy-ship", "---\nname: agy-ship\ndescription: Ship with Antigravity\n---\nbody\n")

	_, s := modelSettingsServer(t)
	stateDir := t.TempDir()
	assistants, workspace, err := assistant.New(stateDir, fiveAssistantCoders{}, assistant.Cockpit{StateDir: stateDir})
	if err != nil {
		t.Fatal(err)
	}
	s.assistants = assistants
	s.workspace = workspace
	store := settings.New(filepath.Join(stateDir, "settings.json"))
	s.settings = store
	cfg := config.Config{StateDir: stateDir}
	tm := tmux.New()
	s.coders = []*coder.Manager{
		coder.NewManager(cfg, tm, coderclaude.New(t.TempDir(), "", store, ollama.New(store, "http://127.0.0.1:1/catalog", "")), s.projects),
		coder.NewManager(cfg, tm, codercodex.New(store), s.projects),
		coder.NewManager(cfg, tm, codercopilot.New(store), s.projects),
		coder.NewManager(cfg, tm, coderopencode.New("", store), s.projects),
		coder.NewManager(cfg, tm, coderantigravity.New(t.TempDir(), store), s.projects),
	}

	send, _ := ownerSession(t, s)

	cases := []struct {
		coderID string
		want    []assistantSkillItem
		noDesc  string
	}{
		{
			coderID: "claude",
			want: []assistantSkillItem{
				{Name: "claude-plain"},
				{Name: "claude-review", Description: "Review changes in Claude"},
			},
			noDesc: "claude-plain",
		},
		{
			coderID: "codex",
			want:    []assistantSkillItem{{Name: "codex-plan", Description: "Plan with Codex"}},
		},
		{
			coderID: "copilot",
			want:    []assistantSkillItem{{Name: "copilot-fix", Description: "Fix with Copilot"}},
		},
		{
			coderID: "opencode",
			want: []assistantSkillItem{
				{Name: "claude-plain"},
				{Name: "claude-review", Description: "Review changes in Claude"},
				{Name: "opencode-audit", Description: "Audit with OpenCode"},
				{Name: "opencode-team", Description: "From the config"},
				{Name: "opencode-work", Description: "From the workspace"},
			},
		},
		{
			coderID: "antigravity",
			want:    []assistantSkillItem{{Name: "agy-ship", Description: "Ship with Antigravity"}},
		},
		{
			coderID: "missing",
			want:    []assistantSkillItem{},
		},
	}

	for _, tc := range cases {
		inst, err := s.assistants.Create(tc.coderID)
		if err != nil {
			t.Fatalf("create %s assistant: %v", tc.coderID, err)
		}
		if tc.coderID == "opencode" {
			writeTestSkill(t, filepath.Join(s.workspace.Dir(inst.ID), "own-skills"), "opencode-work", "---\ndescription: From the workspace\n---\nbody\n")
		}
		if tc.coderID == "claude" {
			if data := s.assistantData(inst, ""); data.SkillsURL != "/assistants/"+inst.ID+"/skills" {
				t.Fatalf("%s SkillsURL = %q", tc.coderID, data.SkillsURL)
			}
		}
		rec := send(httptest.NewRequest(http.MethodGet, "/assistants/"+inst.ID+"/skills", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s GET status = %d: %s", tc.coderID, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s Cache-Control = %q, want no-store", tc.coderID, rec.Header().Get("Cache-Control"))
		}
		if strings.Contains(rec.Body.String(), `"skills":null`) {
			t.Fatalf("%s returned null instead of empty array: %s", tc.coderID, rec.Body.String())
		}
		var got struct {
			Skills []assistantSkillItem `json:"skills"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("%s decode: %v (%s)", tc.coderID, err, rec.Body.String())
		}
		if len(got.Skills) != len(tc.want) {
			t.Fatalf("%s skills = %+v, want %+v", tc.coderID, got.Skills, tc.want)
		}
		for i := range tc.want {
			if got.Skills[i] != tc.want[i] {
				t.Fatalf("%s skill[%d] = %+v, want %+v", tc.coderID, i, got.Skills[i], tc.want[i])
			}
		}
		if tc.noDesc != "" && strings.Contains(rec.Body.String(), `{"name":"`+tc.noDesc+`","description":""}`) {
			t.Fatalf("%s did not omit empty description: %s", tc.coderID, rec.Body.String())
		}
	}

	s.coders = append(s.coders, coder.NewManager(cfg, tm, nilSkillsCoder{}, s.projects))
	nilInst, err := s.assistants.Create("nilskills")
	if err != nil {
		t.Fatal(err)
	}
	nilRec := send(httptest.NewRequest(http.MethodGet, "/assistants/"+nilInst.ID+"/skills", nil))
	if nilRec.Code != http.StatusOK || strings.TrimSpace(nilRec.Body.String()) != `{"skills":[]}` {
		t.Fatalf("nilskills response = %d %s, want 200 {\"skills\":[]}", nilRec.Code, nilRec.Body.String())
	}

	isolateSkillEnv(t)
	s.coders[0] = coder.NewManager(cfg, tm, coderclaude.New(t.TempDir(), "", store, ollama.New(store, "http://127.0.0.1:1/catalog", "")), s.projects)
	inst, err := s.assistants.Create("claude")
	if err != nil {
		t.Fatal(err)
	}
	rec := send(httptest.NewRequest(http.MethodGet, "/assistants/"+inst.ID+"/skills", nil))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"skills":[]}` {
		t.Fatalf("empty coder response = %d %s, want 200 {\"skills\":[]}", rec.Code, rec.Body.String())
	}
}
