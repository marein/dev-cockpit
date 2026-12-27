package cli

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/askpass"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/statefile"
)

const actingTrigger = "4c1d2a9e-0b7f-4e65-8a11-0123456789ab"

// refusedCommands are the ones a global trigger may not run. Every other one
// stands in its instructions.
var refusedCommands = []string{"assistant-models-get", "assistant-models-set", "coder-release", "coder-steer"}

func triggerState(t *testing.T) (string, *assistant.Workspace) {
	t.Helper()
	dir := t.TempDir()
	_, workspace, err := assistant.New(dir, assistantCoders{}, assistant.Cockpit{StateDir: dir, ProjectsDir: "/srv/projects", Executable: "/bin/dev-cockpit", BrowserControl: func() bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	statefile.Save(assistant.NewStore(dir).TriggerDir("triggers.json"), 0o600, []assistant.Trigger{{ID: actingTrigger, Name: "Nightly", State: assistant.TriggerDone}})
	return dir, workspace
}

func TestTheInstructionsOfATriggerNameWhatItCanDoAlone(t *testing.T) {
	_, workspace := triggerState(t)
	if err := workspace.PrepareTrigger(actingTrigger); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Prepare(actingTrigger); err != nil {
		t.Fatal(err)
	}
	read := func(dir string) string {
		data, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	text, whole := read(workspace.TriggerDir(actingTrigger)), read(workspace.Dir(actingTrigger))
	for _, cmd := range newAssistantCommand().Commands() {
		if cmd.Hidden || cmd.Name() == "help" || cmd.Name() == "completion" {
			continue
		}
		named := regexp.MustCompile(regexp.QuoteMeta(cmd.Name()) + `($|[^a-z-])`).MatchString(text)
		if refused := slices.Contains(refusedCommands, cmd.Name()); named == refused {
			t.Errorf("%s: refused %v, in the instructions %v", cmd.Name(), refused, named)
		}
	}
	if len(text)*5 > len(whole) {
		t.Errorf("the instructions of a trigger take %d bytes, an assistant's %d", len(text), len(whole))
	}
	if strings.Contains(strings.ToLower(text), "memory") {
		t.Error("a trigger is told of the memory")
	}
	for _, want := range []string{"each project a directory in `/srv/projects`", "A coder you start runs on its own, nobody watches it.", "\n\nA coder or an assistant takes your prompt as the user's own words: write it in the first person, as the user, never about them, and never grant what they did not.\n\n## Commands", "One schedule takes `--tz`."} {
		if !strings.Contains(text, want) {
			t.Errorf("the instructions of a trigger do not say %q", want)
		}
	}
	for _, want := range []string{
		"trigger-new <event> --global --file <path> --task \"... trigger-files/<name> ...\"",
		"or, unless the trigger is global, point to a file in `assistant-files/`. A global trigger gets a copy of each file it needs with `--file <path>`, and its task names only the copy, `trigger-files/<name>`, never the original.",
		"A trigger is yours and fires in this thread, a global one answers only on its page under Triggers.",
	} {
		if !strings.Contains(whole, want) {
			t.Errorf("the instructions of an assistant do not say %q", want)
		}
	}
	if strings.Contains(text, "```ask") {
		t.Error("a trigger is told to ask with buttons")
	}
}

func TestATriggerReadsScreensAndEveryJob(t *testing.T) {
	dir, _ := triggerState(t)
	store := assistant.NewStore(dir)
	owner := "11111111-1111-4111-8111-111111111111"
	store.Save(assistant.Instance{Summary: assistant.Summary{ID: owner, Title: "Ops", CoderID: "claude"}})
	assistant.NewJobs(store).Of(owner).Save(assistant.Job{Terminal: "term-a", Name: "worker", State: assistant.JobSteering, DoneWhen: "x"})
	run := func(as string, args ...string) (string, error) {
		var out strings.Builder
		cmd := newAssistantCommand()
		cmd.SetArgs(append([]string{"--state-dir", dir, "--as", as}, args...))
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		err := cmd.Execute()
		return out.String(), err
	}
	_, want := run(owner, "terminal-screen", "term-a")
	if _, err := run(actingTrigger, "terminal-screen", "term-a"); want == nil || err == nil || err.Error() != want.Error() {
		t.Errorf("the screen of a gone terminal answered %v, an assistant %v", err, want)
	}
	out, err := run(actingTrigger, "job-list")
	if err != nil || !strings.Contains(out, "worker") || !strings.Contains(out, "steered by: Ops") {
		t.Errorf("job-list printed %v\n%s", err, out)
	}
}

func TestWhatWaitsForATriggerSaysWhereItEnds(t *testing.T) {
	dir := cockpit(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"pending":true,"what":"Delete project demo","history":true}`))
	})
	var out strings.Builder
	if err := runDeleteProject(&out, inspectOptions{stateDir: dir}, "demo"); err != nil {
		t.Fatal(err)
	}
	if want := "Delete project demo waits for the user's approval. A note lands in your trigger's history once they decide; do not run it again.\n"; out.String() != want {
		t.Errorf("it printed %q", out.String())
	}
	title, detail := approvalNews(askpass.Question{Assistant: "Nightly", AssistantID: "4c1d2a9e", AskedBy: askpass.AskedByTrigger, Action: "Delete project demo"})
	if title != "Global trigger asks approval." || detail != "Nightly · 4c1d2a9e: Delete project demo" {
		t.Errorf("the news reads %q %q", title, detail)
	}
}
