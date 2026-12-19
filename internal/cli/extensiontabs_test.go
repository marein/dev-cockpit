package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestAnExtensionTabCommandPrintsTheBrowsersAnswer(t *testing.T) {
	var gotPath, gotBody, gotAs string
	dir := cockpit(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotPath, gotBody, gotAs = r.URL.Path, string(body), r.Header.Get("X-Dev-Cockpit-Assistant")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"text": "Opened tab 12 at https://example.test/, in the browser Laptop."})
	})
	var out strings.Builder
	if err := runExtensionTab(&out, inspectOptions{stateDir: dir, assistantID: "a1"}, "/assistants/extension-tabs/open", url.Values{"url": {"https://example.test/"}}); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/assistants/extension-tabs/open" || gotBody != "url=https%3A%2F%2Fexample.test%2F" || gotAs != "a1" || out.String() != "Opened tab 12 at https://example.test/, in the browser Laptop.\n" {
		t.Fatalf("posted %s %s as %q, printed %q", gotPath, gotBody, gotAs, out.String())
	}
}

func TestAnExtensionTabCommandFailsWithTheSentence(t *testing.T) {
	dir := refusing(t, "The browser Laptop did not answer within 45 seconds.")
	var out strings.Builder
	err := runExtensionTab(&out, inspectOptions{stateDir: dir}, "/assistants/extension-tabs/read", url.Values{"tab": {"12"}})
	if err == nil || err.Error() != "The browser Laptop did not answer within 45 seconds." || out.String() != "" {
		t.Fatalf("answered %v, printed %q", err, out.String())
	}
}

func TestTheExtensionTabCommandsPostTheirElementTextAndKeys(t *testing.T) {
	var posted []string
	dir := cockpit(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		posted = append(posted, r.URL.Path+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"text": "done"})
	})
	opts := inspectOptions{stateDir: dir, assistantID: "a1"}
	for _, c := range []struct {
		cmd  *cobra.Command
		args []string
		want string
	}{
		{newExtensionTabReadCommand(&opts), nil, "/assistants/extension-tabs/read "},
		{newExtensionTabReadCommand(&opts), []string{"--tab", "7"}, "/assistants/extension-tabs/read tab=7"},
		{newExtensionTabClickCommand(&opts), []string{"3", "--tab", "7"}, "/assistants/extension-tabs/click entry=3&tab=7"},
		{newExtensionTabClickCommand(&opts), []string{"--selector", "form button"}, "/assistants/extension-tabs/click selector=form+button"},
		{newExtensionTabTypeCommand(&opts), []string{"--tab", "7", "2", "--", "-5 a&b"}, "/assistants/extension-tabs/type entry=2&tab=7&text=-5+a%26b"},
		{newExtensionTabTypeCommand(&opts), []string{"--selector", "#name", "--clear"}, "/assistants/extension-tabs/type clear=1&selector=%23name"},
		{newExtensionTabTypeCommand(&opts), []string{"--selector", "#name", "Ada"}, "/assistants/extension-tabs/type selector=%23name&text=Ada"},
		{newExtensionTabPressCommand(&opts), []string{"--tab", "7", "Shift+Tab", "Enter"}, "/assistants/extension-tabs/press key=Shift%2BTab&key=Enter&tab=7"},
		{newExtensionTabScreenshotCommand(&opts), []string{"--tab", "7"}, "/assistants/extension-tabs/screenshot tab=7"},
		{newExtensionTabListCommand(&opts), nil, "/assistants/extension-tabs/list "},
		{newExtensionTabCloseCommand(&opts), []string{"--tab", "7"}, "/assistants/extension-tabs/close tab=7"},
		{newExtensionTabWaitCommand(&opts), []string{"Signed in"}, "/assistants/extension-tabs/wait text=Signed+in"},
		{newExtensionTabWaitCommand(&opts), []string{"--selector", "#spinner", "--gone", "--timeout", "30", "--tab", "7"}, "/assistants/extension-tabs/wait gone=1&selector=%23spinner&tab=7&timeout=30"},
		{newExtensionTabConsoleCommand(&opts), nil, "/assistants/extension-tabs/console "},
		{newExtensionTabScrollCommand(&opts), nil, "/assistants/extension-tabs/scroll "},
		{newExtensionTabScrollCommand(&opts), []string{"--up"}, "/assistants/extension-tabs/scroll up=1"},
		{newExtensionTabScrollCommand(&opts), []string{"12", "--tab", "7"}, "/assistants/extension-tabs/scroll entry=12&tab=7"},
	} {
		posted = nil
		c.cmd.SetArgs(c.args)
		c.cmd.SetOut(io.Discard)
		if err := c.cmd.Execute(); err != nil || len(posted) != 1 || posted[0] != c.want {
			t.Fatalf("%v posted %q, %v", c.args, posted, err)
		}
	}
	for _, c := range []struct {
		cmd  *cobra.Command
		args []string
	}{
		{newExtensionTabClickCommand(&opts), nil},
		{newExtensionTabClickCommand(&opts), []string{"7", "3"}},
		{newExtensionTabClickCommand(&opts), []string{"3", "--selector", "a"}},
		{newExtensionTabTypeCommand(&opts), []string{"2"}},
		{newExtensionTabTypeCommand(&opts), []string{"--selector", "a"}},
		{newExtensionTabReadCommand(&opts), []string{"7"}},
		{newExtensionTabWaitCommand(&opts), nil},
		{newExtensionTabWaitCommand(&opts), []string{"Done", "--selector", "#done"}},
		{newExtensionTabScrollCommand(&opts), []string{"3", "--up"}},
		{newExtensionTabScrollCommand(&opts), []string{"3", "--selector", "a"}},
	} {
		posted = nil
		c.cmd.SetArgs(c.args)
		c.cmd.SetOut(io.Discard)
		c.cmd.SetErr(io.Discard)
		if err := c.cmd.Execute(); err == nil || len(posted) != 0 {
			t.Fatalf("%v went through: %q", c.args, posted)
		}
	}
}
