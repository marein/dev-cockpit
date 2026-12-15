package render

import (
	"regexp"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/pluginhost"
	"github.com/marein/dev-cockpit/plugin"
)

// reportPlugin adds one element under every job report.
type reportPlugin struct{}

func (reportPlugin) ConfigureServe(s plugin.Serve) error {
	s.AddSlotHTML(plugin.SlotAssistantReport, "<demo-report></demo-report>")
	return nil
}

// A plugin's markup stands last in the report's bubble, inside the wrapper
// that names the report, escaped, and under no message that is no report.
func TestAPluginsReportMarkupStandsUnderTheReportItNames(t *testing.T) {
	serves, err := pluginhost.ConfigureServe([]plugin.Named[plugin.ServePlugin]{{ID: "demo", Plugin: reportPlugin{}}}, t.TempDir(), t.TempDir(), nil, nil, nil)
	if err != nil {
		t.Fatalf("configure serve: %v", err)
	}
	tmpl := HTMLTemplate(func(p string) string { return p }, "test", "test", pluginhost.NewSet(serves, nil), nil)
	bubble := func(view ChatMessageView) string {
		var b strings.Builder
		if err := tmpl.ExecuteTemplate(&b, "chat_message.gohtml", ChatMessageData{Message: view}); err != nil {
			t.Fatalf("render: %v", err)
		}
		return b.String()
	}
	note := &AssistantNoteView{Source: "check", Kind: "done", Headline: "DONE: job", Verdict: "done", Done: true}
	report := bubble(ChatMessageView{ID: "r1", Note: note, Report: &ChatReportView{Assistant: "a1", Message: "r1", Terminal: "t1", Project: `p"<b>x</b>`, Verdict: "done"}})
	want := `<div data-report-assistant="a1" data-report-message="r1" data-report-terminal="t1" data-report-project="p&#34;&lt;b&gt;x&lt;/b&gt;" data-report-verdict="done"><demo-report></demo-report><dc-plugin-region data-region="slot-assistant-report"`
	if !strings.Contains(report, want) {
		t.Fatalf("the report lacks the slot with its plugin's markup: %s", report)
	}
	if !regexp.MustCompile(`</dc-plugin-region></div>\s*</div>\s*$`).MatchString(report) {
		t.Fatalf("the slot is not the last thing in the bubble: %s", report)
	}
	for name, view := range map[string]ChatMessageView{
		"an answer":         {ID: "a1", HTML: "Done."},
		"a note, no report": {ID: "n1", Note: note},
	} {
		if out := bubble(view); strings.Contains(out, "demo-report") || strings.Contains(out, "data-report-") {
			t.Fatalf("%s carries the report slot: %s", name, out)
		}
	}
}
