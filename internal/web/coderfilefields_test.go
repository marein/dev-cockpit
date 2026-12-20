package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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
	"github.com/marein/dev-cockpit/internal/pluginhost"
	"github.com/marein/dev-cockpit/internal/tmux"
)

// coderFilesServer serves the agent and skill editors of all five coders
// over a home of their own.
func coderFilesServer(t *testing.T) (*gin.Engine, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CODEX_HOME", "")
	stateDir := t.TempDir()
	assistants, _, err := assistant.New(stateDir, oneCoder{}, assistant.Cockpit{StateDir: stateDir})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: config.Config{StateDir: stateDir}, assistants: assistants}
	r := gin.New()
	r.Use(ginsessions.Sessions("session", cookie.NewStore([]byte("test-key"))))
	serves, err := pluginhost.ConfigureServe(nil, "", "", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	withShell(t, r, s, serves)
	for _, c := range []coder.Coder{
		coderclaude.New(stateDir, "", nil, nil), codercopilot.New(nil), coderopencode.New("", nil),
		codercodex.New(nil), coderantigravity.New(stateDir, nil),
	} {
		co := coder.NewManager(config.Config{}, tmux.New(), c, s.projects)
		s.coders = append(s.coders, co)
		base := s.coderBase(co)
		r.GET(base+"/agents/new", s.handleAgentNew(co))
		r.POST(base+"/agents", s.handleAgentCreate(co))
		r.GET(base+"/agents/:id/edit", s.handleAgentEdit(co))
		r.POST(base+"/agents/:id", s.handleAgentUpdate(co))
		r.GET(base+"/skills/new", s.handleSkillNew(co))
		r.POST(base+"/skills/:id", s.handleSkillUpdate(co))
	}
	return r, home
}

func serve(r *gin.Engine, method, path string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

// Each editor shows the keys its coder's CLI reads and no other: a list of
// tools (opencode's with on and off), allowed tools for a skill, a model.
func TestTheEditorsShowTheKeysEachCLIReads(t *testing.T) {
	r, _ := coderFilesServer(t)
	for _, tc := range []struct {
		page            string
		tools, switches bool
		model, allowed  bool
	}{
		{"claude/agents/new", true, false, true, false},
		{"claude/skills/new", true, false, true, true},
		{"copilot/agents/new", true, false, true, false},
		{"copilot/skills/new", true, false, false, true},
		{"opencode/agents/new", true, true, true, false},
		{"opencode/skills/new", false, false, false, false},
		{"codex/agents/new", false, false, true, false},
		{"codex/skills/new", false, false, false, false},
		{"antigravity/agents/new", true, false, true, false},
		{"antigravity/skills/new", false, false, false, false},
	} {
		rec := serve(r, http.MethodGet, "/settings/coders/"+tc.page, nil)
		body := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d", tc.page, rec.Code)
		}
		for what, want := range map[string]bool{
			`name="tool"`:                     tc.tools,
			`name="tool_on"`:                  tc.switches,
			`name="model"`:                    tc.model,
			"Allowed tools":                   tc.allowed,
			"agy uses it only for subagents.": tc.page == "antigravity/agents/new",
			"An empty list leaves the agent almost no tools.": tc.page == "antigravity/agents/new",
		} {
			if strings.Contains(body, what) != want {
				t.Errorf("%s: %s shown = %v, want %v", tc.page, what, !want, want)
			}
		}
	}
}

// The editor loads the file's tools and model, and a save through it writes
// the edited key alone, for every coder in the format its CLI reads.
func TestAnEditThroughTheFormChangesOnlyTheEditedKey(t *testing.T) {
	r, home := coderFilesServer(t)
	for _, tc := range []struct {
		coder, path, file string
		form              url.Values
		shows             []string
		want              string
	}{
		{"claude", ".claude/agents/scout.md",
			"---\nname: scout\ndescription: D.\ntools: Read, Grep\nmodel: sonnet\ncolor: red\n---\nB.\n",
			url.Values{"tool": {"Read", "Grep"}, "model": {"haiku"}},
			[]string{`value="Read"`, `value="Grep"`, `value="sonnet"`},
			"---\nname: scout\ndescription: D.\ntools: Read, Grep\nmodel: haiku\ncolor: red\n---\nB.\n"},
		{"copilot", ".copilot/agents/scout.agent.md",
			"---\nname: scout\ndescription: D.\ntools: [read]\ninfer: false\n---\nB.\n",
			url.Values{"tool": {"read", "shell"}},
			[]string{`value="read"`},
			"---\nname: scout\ndescription: D.\ntools:\n    - read\n    - shell\ninfer: false\n---\nB.\n"},
		{"opencode", ".config/opencode/agent/scout.md",
			"---\ndescription: D.\nmode: subagent\ntools:\n  write: false\n---\nB.\n",
			url.Values{"tool": {"write", "bash"}, "tool_on": {"off", "on"}, "model": {"anthropic/claude-haiku-5-5"}},
			[]string{`value="write"`, `<option value="off" selected>`},
			"---\ndescription: D.\nmode: subagent\ntools:\n    write: false\n    bash: true\nmodel: anthropic/claude-haiku-5-5\n---\nB.\n"},
		{"codex", ".codex/agents/scout.toml",
			"name = \"scout\"\ndescription = \"D.\"\n# effort\nmodel_reasoning_effort = \"high\"\ndeveloper_instructions = \"B.\"\n",
			url.Values{"model": {"gpt-6-luna"}},
			nil,
			"name = \"scout\"\ndescription = \"D.\"\n# effort\nmodel_reasoning_effort = \"high\"\ndeveloper_instructions = \"B.\"\nmodel = 'gpt-6-luna'\n"},
		{"antigravity", ".gemini/config/agents/scout.md",
			"---\nname: scout\ndescription: D.\ntools:\n  - read_file\nmodel: pro\n---\nB.\n",
			url.Values{"tool": {"read_file", "write_file"}, "model": {"flash"}},
			[]string{`value="read_file"`, `value="pro"`},
			"---\nname: scout\ndescription: D.\ntools:\n    - read_file\n    - write_file\nmodel: flash\n---\nB.\n"},
	} {
		path := filepath.Join(home, tc.path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(tc.file), 0o644); err != nil {
			t.Fatal(err)
		}
		base := "/settings/coders/" + tc.coder + "/agents/scout"
		edit := serve(r, http.MethodGet, base+"/edit", nil).Body.String()
		for _, shown := range tc.shows {
			if !strings.Contains(edit, shown) {
				t.Errorf("%s: the editor does not show %s", tc.coder, shown)
			}
		}
		form := tc.form
		form.Set("agent_id", "scout")
		form.Set("agent_description", "D.")
		form.Set("agent_instructions", "B.")
		if rec := serve(r, http.MethodPost, base, form); rec.Code != http.StatusSeeOther && rec.Code != http.StatusFound {
			t.Fatalf("%s: save answered %d: %s", tc.coder, rec.Code, rec.Body.String())
		}
		if got, _ := os.ReadFile(path); string(got) != tc.want {
			t.Errorf("%s: file =\n%s\nwant\n%s", tc.coder, got, tc.want)
		}
	}
}

var toolRow = regexp.MustCompile(`name="tool" value="([^"]+)"`)

// An agy agent opens with the tools of agy's default agent where its file
// names none, a save writes the rows as they stand, and rows taken away stay
// away, all of them too.
func TestAnAgyAgentOpensWithTheDefaultTools(t *testing.T) {
	r, home := coderFilesServer(t)
	base := "/settings/coders/antigravity/agents"
	rows := func(page string) []string {
		var out []string
		for _, m := range toolRow.FindAllStringSubmatch(serve(r, http.MethodGet, page, nil).Body.String(), -1) {
			out = append(out, m[1])
		}
		return out
	}
	defaults := rows(base + "/new")
	if len(defaults) != 15 || defaults[0] != "run_command" || defaults[14] != "generate_image" {
		t.Fatalf("a new agent opens with %v", defaults)
	}
	if got := rows("/settings/coders/claude/agents/new"); len(got) != 0 {
		t.Fatalf("a new claude agent opens with %v", got)
	}
	path := filepath.Join(home, ".gemini", "config", "agents", "scout.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("---\nname: scout\ndescription: D.\n---\nB.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := rows(base + "/scout/edit"); !slices.Equal(got, defaults) {
		t.Fatalf("a file without tools opens with %v", got)
	}
	save := func(tools []string) {
		t.Helper()
		form := url.Values{"agent_id": {"scout"}, "agent_description": {"D."}, "agent_instructions": {"B."}, "tool": tools}
		if rec := serve(r, http.MethodPost, base+"/scout", form); rec.Code != http.StatusSeeOther && rec.Code != http.StatusFound {
			t.Fatalf("save answered %d: %s", rec.Code, rec.Body.String())
		}
	}
	save(defaults)
	if got, _ := os.ReadFile(path); string(got) != "---\nname: scout\ndescription: D.\ntools:\n    - "+strings.Join(defaults, "\n    - ")+"\n---\nB.\n" {
		t.Fatalf("the rows as shown were saved as\n%s", got)
	}
	save(defaults[2:])
	if got := rows(base + "/scout/edit"); !slices.Equal(got, defaults[2:]) {
		t.Fatalf("after taking two rows away the agent opens with %v", got)
	}
	save(nil)
	if got := rows(base + "/scout/edit"); len(got) != 0 {
		t.Fatalf("after taking every row away the agent opens with %v", got)
	}
}

// A refused save answers the form again, with the reason and every value as
// it was typed, and writes nothing.
func TestARefusedSaveKeepsWhatWasTyped(t *testing.T) {
	r, home := coderFilesServer(t)
	path := filepath.Join(home, ".claude", "skills", "git", "SKILL.md")
	file := "---\nname: git\ndescription: D.\n---\nB.\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := serve(r, http.MethodPost, "/settings/coders/claude/skills/git", url.Values{
		"skill_id": {"git"}, "skill_description": {"New words."}, "skill_instructions": {"New body."},
		"tool": {"Bash(git:*)", "Read", "Bash(git:*)"}, "model": {"haiku"},
	})
	body := rec.Body.String()
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(body, "The tool Bash(git:*) is listed twice.") {
		t.Fatalf("answer %d:\n%s", rec.Code, body)
	}
	for _, typed := range []string{`value="New words."`, ">New body.</textarea>", `value="Read"`, `value="haiku"`, `name="original_skill_id" value="git"`} {
		if !strings.Contains(body, typed) {
			t.Errorf("the form lost %s", typed)
		}
	}
	if got, _ := os.ReadFile(path); string(got) != file {
		t.Fatalf("the file changed:\n%s", got)
	}
}
