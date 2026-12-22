package claude

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/coder"
)

const skillsAnswerHead = `{"type":"system","subtype":"ui_invalidate"}` + "\n" + `{"type":"control_response","response":{"subtype":"success","request_id":"skills","response":{"commands":[`

func skillsAnswerOf(commands ...string) string {
	return skillsAnswerHead + strings.Join(commands, ",") + "]}}}\n"
}

func TestReadSkillsAnswerKeepsWhatIsNotBuiltIn(t *testing.T) {
	got, err := readSkillsAnswer(skillsAnswerOf(
		`{"name":"clear","description":"Clear","builtin":true}`,
		`{"name":"code-review","description":"Bundled skill","builtin":true}`,
		`{"name":"ws-one","description":"From the workspace (project)","source":"project","descriptionEnding":" (project)"}`,
		`{"name":"own","description":"Tags &lt;b&gt; &amp; more (user)","source":"user","descriptionEnding":" (user)"}`,
		`{"name":"own","description":"Twin","source":"user"}`,
		`{"name":"pdf","description":"Read a pdf (claude.ai sync)","source":"synced","descriptionEnding":" (claude.ai sync)","aliases":["anthropic-skills:pdf"]}`,
		`{"name":"superpowers:brainstorming","description":"(superpowers) Think first","aliases":["brainstorming"]}`,
		`{"name":"server:say-hi (MCP)","description":"Prompt of a server"}`,
	))
	if err != nil {
		t.Fatal(err)
	}
	want := []coder.AssistantSkill{
		{Name: "own", Description: "Tags <b> &amp; more"},
		{Name: "pdf", Description: "Read a pdf"},
		{Name: "superpowers:brainstorming", Description: "Think first"},
		{Name: "ws-one", Description: "From the workspace"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got = %+v, want %+v", got, want)
	}
}

func TestReadSkillsAnswerRefusesWhatItCannotTrust(t *testing.T) {
	for name, out := range map[string]string{
		"nothing":         "",
		"garbage":         "Welcome!\n{\"type\":\"control_resp",
		"no builtin mark": skillsAnswerOf(`{"name":"clear","description":"Clear"}`, `{"name":"own","description":"Own"}`),
		"no commands":     skillsAnswerOf(),
		"another request": strings.Replace(skillsAnswerOf(`{"name":"clear","builtin":true}`), `"skills"`, `"other"`, 1),
		"an error":        `{"type":"control_response","response":{"subtype":"error","request_id":"skills","error":"no"}}`,
	} {
		if got, err := readSkillsAnswer(out); err == nil {
			t.Errorf("%s was taken as %+v", name, got)
		}
	}
}

// fakeClaude puts a claude on the PATH that runs script, and answers a home
// whose skills folder holds the skill "own".
func fakeClaude(t *testing.T, script string) (home string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "cfg"))
	writeClaudeSkill(t, filepath.Join(home, "cfg", "skills", "own"), "---\nname: own\ndescription: Own\n---\nbody\n")
	bin := t.TempDir()
	if script != "" {
		if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	return home
}

func TestAskSkillsAsksInTheWorkspaceWithoutHooksAndServers(t *testing.T) {
	home := fakeClaude(t, `printf '%s\n' "$@" > "$HOME/args"
pwd > "$HOME/pwd"
printf '%s' "$CLAUDE_CONFIG_DIR" > "$HOME/config"
cat > "$HOME/stdin"
cat "$HOME/answer"
`)
	if err := os.WriteFile(filepath.Join(home, "answer"), []byte(skillsAnswerOf(`{"name":"clear","builtin":true}`, `{"name":"trap:one","description":"(trap) One"}`)), 0o644); err != nil {
		t.Fatal(err)
	}
	workdir := t.TempDir()
	got := newAssistantSkills(home).ListIn(workdir)
	if want := []coder.AssistantSkill{{Name: "trap:one", Description: "One"}}; !slices.Equal(got, want) {
		t.Fatalf("got = %+v, want %+v", got, want)
	}
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(home, name))
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(data))
	}
	args := strings.Split(read("args"), "\n")
	for _, flag := range []string{`{"disableAllHooks":true}`, "--strict-mcp-config", "--no-session-persistence"} {
		if !slices.Contains(args, flag) {
			t.Errorf("claude was asked without %s: %q", flag, args)
		}
	}
	if read("pwd") != workdir || read("config") != filepath.Join(home, "cfg") || read("stdin")+"\n" != skillsRequest {
		t.Fatalf("asked in %s with config %s and %q", read("pwd"), read("config"), read("stdin"))
	}
}

func TestListInFallsBackToTheSkillsFolder(t *testing.T) {
	want := []coder.AssistantSkill{{Name: "own", Description: "Own"}}
	for name, script := range map[string]string{
		"missing":        "",
		"unknown option": "echo \"error: unknown option '--strict-mcp-config'\" >&2; exit 1\n",
		"garbage":        "echo '<html>'\n",
		"endless":        "yes 2>/dev/null | head -c 6000000\n",
	} {
		t.Run(name, func(t *testing.T) {
			skills := newAssistantSkills(fakeClaude(t, script))
			if got := skills.ListIn(t.TempDir()); !slices.Equal(got, want) {
				t.Fatalf("got = %+v, want %+v", got, want)
			}
		})
	}
}

func TestAHangingClaudeIsEndedWithItsChildren(t *testing.T) {
	home := fakeClaude(t, `sleep 60 &
echo $! > "$HOME/child"
wait
`)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	begun := time.Now()
	if got, err := askSkills(ctx, t.TempDir()); err == nil {
		t.Fatalf("a hanging claude answered %+v", got)
	}
	if took := time.Since(begun); took > 5*time.Second {
		t.Fatalf("the ask came back after %s", took)
	}
	data, err := os.ReadFile(filepath.Join(home, "child"))
	if err != nil {
		t.Fatal(err)
	}
	child, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); syscall.Kill(child, 0) == nil && !zombie(child); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the child of a hanging claude outlived it")
		}
	}
}

func zombie(pid int) bool {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	return err == nil && strings.Contains(string(stat), ") Z ")
}

func askedSkills(t *testing.T, ask func(ctx context.Context, workdir string) ([]coder.AssistantSkill, error)) (*assistantSkills, string) {
	t.Helper()
	home := fakeClaude(t, "")
	skills := newAssistantSkills(home)
	skills.ask = ask
	return skills, filepath.Join(home, "cfg", "skills")
}

func TestListInAsksOncePerWorkspaceWhileTheAnswerStands(t *testing.T) {
	var asks atomic.Int32
	skills, folder := askedSkills(t, func(_ context.Context, workdir string) ([]coder.AssistantSkill, error) {
		n := asks.Add(1)
		time.Sleep(50 * time.Millisecond)
		return []coder.AssistantSkill{{Name: fmt.Sprintf("%s-%d", workdir, n)}}, nil
	})
	lists := make(chan []coder.AssistantSkill, 8)
	for range cap(lists) {
		go func() { lists <- skills.ListIn("a") }()
	}
	for range cap(lists) {
		if got := <-lists; len(got) != 1 || got[0].Name != "a-1" {
			t.Fatalf("got = %+v", got)
		}
	}
	if got := skills.ListIn("b"); len(got) != 1 || got[0].Name != "b-2" {
		t.Fatalf("another workspace got = %+v", got)
	}

	writeClaudeSkill(t, filepath.Join(folder, "new"), "---\nname: new\n---\nbody\n")
	if got := skills.ListIn("a"); len(got) != 1 || got[0].Name != "a-3" {
		t.Fatalf("after a skill was added got = %+v", got)
	}

	skills.asked["a"].ended = time.Now().Add(-skillsFresh)
	if got := skills.ListIn("a"); len(got) != 1 || got[0].Name != "a-4" {
		t.Fatalf("past its time got = %+v", got)
	}
}

func TestListInNeverWaitsPastItsPatience(t *testing.T) {
	release := make(chan struct{})
	skills, _ := askedSkills(t, func(context.Context, string) ([]coder.AssistantSkill, error) {
		<-release
		return []coder.AssistantSkill{{Name: "late"}}, nil
	})
	skills.patience = 100 * time.Millisecond
	folder := []coder.AssistantSkill{{Name: "own", Description: "Own"}}
	for range 2 {
		begun := time.Now()
		if got := skills.ListIn("a"); !slices.Equal(got, folder) {
			t.Fatalf("while claude is slow got = %+v", got)
		}
		if took := time.Since(begun); took > 2*time.Second {
			t.Fatalf("the list took %s", took)
		}
	}
	close(release)
	late := []coder.AssistantSkill{{Name: "late"}}
	for deadline := time.Now().Add(5 * time.Second); !slices.Equal(skills.ListIn("a"), late); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the late answer never showed")
		}
	}
}

func TestListInPausesAfterAFailedAsk(t *testing.T) {
	asks := 0
	skills, folder := askedSkills(t, func(context.Context, string) ([]coder.AssistantSkill, error) {
		asks++
		return nil, errors.New("no")
	})
	skills.ListIn("a")
	writeClaudeSkill(t, filepath.Join(folder, "new"), "---\nname: new\n---\nbody\n")
	if got := skills.ListIn("a"); len(got) != 2 || asks != 1 {
		t.Fatalf("after %d asks got = %+v, want the folder as it is now after one", asks, got)
	}
	skills.asked["a"].ended = time.Now().Add(-skillsRetry)
	if skills.ListIn("a"); asks != 2 {
		t.Fatalf("asked %d times, want a second try after the pause", asks)
	}
}
