package antigravity

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/coder"
)

// argvOf runs a command line the way tmux does, through sh, against a stub
// agy that prints its working directory and its arguments, NUL separated.
func argvOf(t *testing.T, command string) []string {
	t.Helper()
	bin := t.TempDir()
	stub := "#!/bin/sh\nprintf '%s\\0' \"$PWD\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "agy"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", command)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "SSH_CONNECTION=1 2 3 4", "SSH_TTY=/dev/pts/9")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s: %v", command, err)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}

// testRuntime is a runtime with the cockpit's binary at a path that needs
// quoting and a fixed life, so a command can be compared whole.
var testRuntime = runtime{binary: "/opt/dev cockpit/dev-cockpit", stateDir: "/var/state dir", life: func() string { return "0a1b" }}

// settingsOf reads the session settings out of the argument that carries
// them.
func settingsOf(t *testing.T, arg string) map[string]any {
	t.Helper()
	raw, ok := strings.CutPrefix(arg, "--settings=")
	if !ok {
		t.Fatalf("no session settings in %q", arg)
	}
	var settings map[string]any
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		t.Fatalf("the session settings are no JSON: %v: %s", err, raw)
	}
	return settings
}

// A start carries the session settings, the approval flag, the agent, the
// model and the task each as one argument in the equals form, so a value
// that starts with a dash or holds quotes, a newline or shell code is text.
func TestAStartCarriesEveryValueAsOneArgument(t *testing.T) {
	dir := t.TempDir()
	task := "-x \"quoted\" it's\nline two $(touch pwned) `id`"
	start := coder.SessionStart{
		SessionID: "key", Name: "ignored", Workdir: dir, AgentID: "code-reviewer",
		AutomaticApproval: true, Task: task, Model: "gemini-4-neon-high",
	}
	got := argvOf(t, testRuntime.StartCommand(start))
	want := []string{
		coder.NormalizeCWD(dir),
		"--settings=" + testRuntime.sessionSettings(dir, "key"),
		"--dangerously-skip-permissions",
		"--agent=code-reviewer",
		"--model=gemini-4-neon-high",
		"--prompt-interactive=" + strings.TrimSpace(task),
	}
	if coder.NormalizeCWD(got[0]) != want[0] || strings.Join(got[1:], "\x00") != strings.Join(want[1:], "\x00") {
		t.Fatalf("argv = %q\nwant %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "pwned")); err == nil {
		t.Fatal("the task ran as shell code")
	}
}

// Without a task, a model, an agent and automatic approval agy starts plain,
// with the session settings alone; it takes no name flag at all.
func TestAPlainStartCarriesOnlyTheSessionSettings(t *testing.T) {
	dir := t.TempDir()
	got := argvOf(t, testRuntime.StartCommand(coder.SessionStart{SessionID: "key", Name: "my name", Workdir: dir}))
	if len(got) != 2 || got[1] != "--settings="+testRuntime.sessionSettings(dir, "key") {
		t.Fatalf("argv = %q", got)
	}
}

// A resume names agy's conversation and carries the model it last ran on, or
// omits --model when none is recorded yet. Its status line reports under the
// session's id, and an assistant session resumes agy's native conversation.
func TestAResumeNamesTheConversationAndKeepsItsLastModel(t *testing.T) {
	dir := t.TempDir()
	got := argvOf(t, testRuntime.ResumeCommand(firstID, dir, true))
	want := []string{"--settings=" + testRuntime.sessionSettings(dir, firstID), "--dangerously-skip-permissions", "--conversation=" + firstID}
	if strings.Join(got[1:], "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("argv = %q", got)
	}
	got = argvOf(t, testRuntime.ResumeCommand(firstID, dir, false))
	if strings.Join(got[1:], " ") != "--settings="+testRuntime.sessionSettings(dir, firstID)+" --conversation="+firstID {
		t.Fatalf("argv without approval = %q", got)
	}
	line := shellWords(t, settingsOf(t, got[1])["statusLine"].(map[string]any)["command"].(string))
	if len(line) != 9 || line[5] != "--terminal" || line[6] != firstID {
		t.Fatalf("the resumed status line reports under %q", line)
	}

	repo, root, _ := testRepository(t)
	repo.assistant = newAssistantSessions(t.TempDir())
	rt := runtime{binary: testRuntime.binary, stateDir: testRuntime.stateDir, life: testRuntime.life, sessions: repo}

	writeTranscript(t, root, firstID,
		userDate,
		`{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-hydrogen-low","content":"first"}`,
		`{"step_index":2,"type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-carbon-low","content":"second"}`,
	)
	got = argvOf(t, rt.ResumeCommand(firstID, dir, true))
	want = []string{"--settings=" + rt.sessionSettings(dir, firstID), "--dangerously-skip-permissions", "--conversation=" + firstID, "--model=gemini-4-carbon-low"}
	if strings.Join(got[1:], "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("resumed with model: argv = %q\nwant %q", got[1:], want)
	}

	writeTranscript(t, root, secondID, userDate, `{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","model":"-bad $(touch pwned)"}`)
	got = argvOf(t, rt.ResumeCommand(secondID, dir, false))
	want = []string{"--settings=" + rt.sessionSettings(dir, secondID), "--conversation=" + secondID}
	if strings.Join(got[1:], "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("resumed with invalid model: argv = %q\nwant %q", got[1:], want)
	}

	if err := repo.assistant.begin(cockpitID, "Plan"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.assistant.minted(cockpitID, agyID); err != nil {
		t.Fatal(err)
	}
	writeTranscript(t, root, agyID, userDate, `{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-hydrogen-low","content":"ok"}`)
	got = argvOf(t, rt.ResumeCommand(cockpitID, dir, true))
	want = []string{"--settings=" + rt.sessionSettings(dir, cockpitID), "--dangerously-skip-permissions", "--conversation=" + agyID, "--model=gemini-4-hydrogen-low"}
	if strings.Join(got[1:], "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("resumed assistant session: argv = %q\nwant %q", got[1:], want)
	}
}

// The session trusts the project, as given and with its links resolved,
// since agy compares exact paths. Nothing is written into agy's own
// settings.json for it.
func TestTheSessionTrustsTheProjectOnItsOwn(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	trusted := settingsOf(t, "--settings="+testRuntime.sessionSettings(link, "key"))["trustedWorkspaces"]
	if fmt.Sprint(trusted) != fmt.Sprint([]any{link, resolved}) {
		t.Fatalf("trustedWorkspaces = %v, want %s and %s", trusted, link, resolved)
	}
	trusted = settingsOf(t, "--settings="+testRuntime.sessionSettings(resolved, "key"))["trustedWorkspaces"]
	if fmt.Sprint(trusted) != fmt.Sprint([]any{resolved}) {
		t.Fatalf("trustedWorkspaces of a plain folder = %v", trusted)
	}
	var r coder.SessionRuntime = testRuntime
	if _, ok := r.(coder.WorkdirTruster); ok {
		t.Fatal("the runtime writes the trust into agy's settings.json")
	}
}

// The status line runs this binary's reader with the state directory, the
// key the session was started under and a life of its own, each one argument
// through the shell agy hands it to. It prints nothing and stands below
// agy's own line. Every start and resume is a life of its own.
func TestTheStatusLineRunsTheCockpitsReader(t *testing.T) {
	line := settingsOf(t, "--settings="+testRuntime.sessionSettings("/tmp", "6f3d2360-0000-4000-8000-000000000001"))["statusLine"].(map[string]any)
	if line["type"] != "command" || line["stack_with_default"] != true || len(line) != 3 {
		t.Fatalf("statusLine = %v", line)
	}
	argv := shellWords(t, line["command"].(string))
	want := []string{"/opt/dev cockpit/dev-cockpit", "antigravity", "status-line", "--state-dir", "/var/state dir", "--terminal", "6f3d2360-0000-4000-8000-000000000001", "--life", "0a1b"}
	if strings.Join(argv, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("argv = %q\nwant %q", argv, want)
	}
	lives := map[string]bool{}
	r := runtime{binary: "/bin/dc", stateDir: "/s", life: newLife}
	for range 3 {
		lives[settingsOf(t, "--settings="+r.sessionSettings("/tmp", "key"))["statusLine"].(map[string]any)["command"].(string)] = true
	}
	if len(lives) != 3 {
		t.Fatalf("lives repeat: %v", lives)
	}
	if _, ok := settingsOf(t, "--settings="+(runtime{}).sessionSettings("/tmp", "key"))["statusLine"]; ok {
		t.Fatal("a runtime without the cockpit's binary sets a status line")
	}
}

// shellWords splits a command line the way the shell agy hands it to does.
func shellWords(t *testing.T, command string) []string {
	t.Helper()
	out, err := exec.Command("sh", "-c", `printf '%s\0' `+command).Output()
	if err != nil {
		t.Fatalf("%s: %v", command, err)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}

// agy is started without the SSH variables of the tmux server, and with
// its Option key shortcuts off, so a typed ß reaches it.
func TestTheSessionEnvironment(t *testing.T) {
	command := runtime{}.StartCommand(coder.SessionStart{Workdir: "/tmp"})
	if !strings.Contains(command, "exec env -u SSH_CONNECTION -u SSH_CLIENT -u SSH_TTY agy ") {
		t.Fatalf("command = %s", command)
	}
	if env := (runtime{}).Env(); len(env) != 1 || env[optionAsAltEnv] != "0" {
		t.Fatalf("env = %v", env)
	}
	cmd := exec.Command("sh", "-c", strings.Replace(launch, "agy", "env", 1))
	cmd.Env = append(os.Environ(), "SSH_CONNECTION=1 2 3 4", "SSH_CLIENT=1 2 3", "SSH_TTY=/dev/pts/9", "SSH_AUTH_SOCK=/tmp/agent")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "SSH_CONNECTION=") || strings.Contains(string(out), "SSH_TTY=") || !strings.Contains(string(out), "SSH_AUTH_SOCK=/tmp/agent") {
		t.Fatalf("environment = %s", out)
	}
}

// The session settings are valid JSON of the keys agy's settings.json
// knows, so agy never stops on its settings error screen.
func TestTheSessionSettingsAreJSON(t *testing.T) {
	settings := settingsOf(t, "--settings="+testRuntime.sessionSettings("/tmp", "key"))
	if len(settings) != 4 || settings["altScreenMode"] != "always" || settings["colorScheme"] != "terminal" {
		t.Fatalf("settings = %v", settings)
	}
	var r coder.SessionRuntime = testRuntime
	if r.UsesProvidedSessionID() {
		t.Fatal("agy mints its own ids")
	}
	if naming, ok := r.(coder.SessionNaming); !ok || naming.NamesSessions() {
		t.Fatal("agy takes no name flag")
	}
}

// Rename types agy's own command with the name.
func TestRenameTypesAgysCommand(t *testing.T) {
	input := (&Coder{}).RenameInput("new name")
	if len(input) != 1 || input[0].Prompt != "/rename new name" {
		t.Fatalf("input = %+v", input)
	}
}
