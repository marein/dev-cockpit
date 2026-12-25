package cli

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/notify"
	"github.com/marein/dev-cockpit/internal/statefile"
)

func TestTheGlobalFlagsTravel(t *testing.T) {
	var form url.Values
	var asked string
	dir := cockpit(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Method == http.MethodPost {
			form = r.PostForm
		}
		asked = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "x", "summary": "s", "coder": "codex", "model": "cli", "effort": "low", "triggers": []any{
			map[string]any{"id": "x", "name": "n", "label": "Job done", "open": true, "coder": "codex", "model": "cli", "state": "standing"},
		}})
	})
	run := func(args ...string) (string, error) {
		var out strings.Builder
		cmd := newAssistantCommand()
		cmd.SetArgs(append([]string{"--state-dir", dir, "--as", "a"}, args...))
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		err := cmd.Execute()
		return out.String(), err
	}

	if out, err := run("trigger-new", "job-done", "--task", "x", "--global", "--coder", "codex", "--model", "cli"); err != nil || out != "added x: s on codex, the CLI's default model at low effort\n" {
		t.Fatalf("trigger-new printed %q, %v", out, err)
	}
	if asked != "/triggers" || form.Get("coder") != "codex" || form.Get("model") != "cli" {
		t.Errorf("trigger-new posted %v to %s", form, asked)
	}
	if out, err := run("trigger-new", "job-done", "--task", "x"); err != nil || out != "added x: s\n" {
		t.Fatalf("trigger-new printed %q, %v", out, err)
	}
	if asked != "/assistants/triggers" || form.Has("coder") {
		t.Errorf("trigger-new without the flags posted %v to %s", form, asked)
	}
	if _, err := run("trigger-edit", "x", "--coder", "default"); err != nil {
		t.Fatal(err)
	}
	if !form.Has("coder") || form.Get("coder") != "" {
		t.Errorf("trigger-edit --coder default posted %v", form)
	}
	out, err := run("trigger-list", "--global")
	if err != nil || asked != "/triggers" || !strings.HasPrefix(out, "Global triggers at ") || !strings.Contains(out, "coder     codex\n  model     cli, the CLI's own default\n") {
		t.Errorf("trigger-list --global asked %s and printed %v\n%s", asked, err, out)
	}
	if _, err := run("trigger-list"); err != nil || asked != "/assistants/triggers" {
		t.Errorf("trigger-list asked %s, %v", asked, err)
	}
	if _, err := run("trigger-list", "--global", "--assistant", "all"); err == nil {
		t.Error("--global and --assistant went together")
	}
	if _, err := run("trigger-edit", "x", "--global"); err == nil {
		t.Error("trigger-edit takes --global")
	}
}

func TestTheNewsOfAGlobalTriggerNamesIt(t *testing.T) {
	dir := t.TempDir()
	conversations, _, err := assistant.New(dir, assistantCoders{}, assistant.Cockpit{StateDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	store := assistant.NewStore(dir)
	id := "4c1d2a9e-0b7f-4e65-8a11-0123456789ab"
	statefile.Save(store.TriggerDir("triggers.json"), 0o600, []assistant.Trigger{{ID: id, Name: "Nightly", State: assistant.TriggerStanding}})
	resolve := notifyResolver(nil, nil, conversations, nil, nil, nil, nil)
	keep := func(state assistant.State) {
		statefile.Save(store.TriggerDir(id)+"/history.json", 0o600, []assistant.Message{
			{ID: "m1", Content: "old"},
			{ID: "m2", Content: "All **green**.", State: state, Origin: &assistant.Note{Source: assistant.NoteEvent, Headline: "Nightly"}, CreatedAt: time.Now()},
		})
	}
	if err := os.MkdirAll(store.TriggerDir(id), 0o700); err != nil {
		t.Fatal(err)
	}
	keep(assistant.StateComplete)
	info := resolve(notify.TriggerTarget(id))
	if info.Title != "Global trigger fired." || info.Detail != "Nightly: All green." || info.Failed || info.URL != "/triggers/"+id+"#message-m2" {
		t.Errorf("the news reads %+v", info)
	}
	keep(assistant.StateFailed)
	if info = resolve(notify.TriggerTarget(id)); info.Title != "Global trigger broke off." || !info.Failed {
		t.Errorf("a broken reaction reads %+v", info)
	}
	if conversations.TriggerGone(id) || !conversations.TriggerGone("5c1d2a9e-0b7f-4e65-8a11-0123456789ab") {
		t.Error("the prune would drop the news of the wrong trigger")
	}
}
