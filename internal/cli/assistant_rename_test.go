package cli

import (
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/localapi"
)

func TestAssistantRenamePostsThePageFormAndPrintsBothNames(t *testing.T) {
	const caller = "a1a1a1a1"
	for _, id := range []string{caller, "b2b2b2b2"} {
		t.Run(id, func(t *testing.T) {
			dir := cockpit(t, func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				want := url.Values{"form": {"rename"}, "title": {"  Release   notes  "}}
				if r.Method != http.MethodPost || r.URL.Path != "/assistants/"+id || r.Header.Get(localapi.AssistantHeader) != caller || !reflect.DeepEqual(r.PostForm, want) {
					t.Errorf("rename sent %s %s as %q with %v", r.Method, r.URL.Path, r.Header.Get(localapi.AssistantHeader), r.PostForm)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"renamed":true,"oldTitle":"Old\nname","title":"Release notes"}`))
			})
			var out strings.Builder
			cmd := newAssistantCommand()
			cmd.SetOut(&out)
			cmd.SetArgs([]string{"--state-dir", dir, "--as", caller, "assistant-rename", id, "  Release   notes  "})
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if want := "renamed assistant " + id + ` from "Old\nname" to "Release notes"` + "\n"; out.String() != want {
				t.Fatalf("got %q, want %q", out.String(), want)
			}
		})
	}
}

func TestAssistantRenameRefusesInvalidTargetsAndReportsServerErrors(t *testing.T) {
	for _, test := range []struct{ id, name, want string }{
		{"../settings", "Helper", "Invalid assistant id \"../settings\". Run `assistant-list` to see valid ids."},
		{"no-such-assistant", "Helper", "Assistant not found."},
		{"a1a1a1a1", "", "Enter an assistant name."},
		{"a1a1a1a1", "  \t ", "Enter an assistant name."},
	} {
		dir := t.TempDir()
		if test.id != "../settings" {
			dir = refusing(t, test.want)
		}
		cmd := newRenameAssistantCommand(&inspectOptions{stateDir: dir})
		cmd.SetArgs([]string{test.id, test.name})
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		var out strings.Builder
		cmd.SetOut(&out)
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), test.want) || out.Len() != 0 {
			t.Fatalf("rename %q to %q, output %q, error %v", test.id, test.name, out.String(), err)
		}
	}
}
