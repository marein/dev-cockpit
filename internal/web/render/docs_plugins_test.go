package render

import (
	"strings"
	"testing"
)

// Must 7 of the plugin delivery: the docs state what a plugin can rely on
// with events: at least once and in order, the ids, the resume, the gap and
// that the outbox is not part of a backup.
func TestThePluginDocsStateTheEventContract(t *testing.T) {
	var events string
	for _, item := range docsPluginsTopic().Items {
		if item.Title == "Events" {
			events = string(item.Desc)
		}
	}
	for _, words := range []string{"at least once and in order", "<code>id</code>", "<code>seq</code>", "<code>Last-Event-ID</code>", "<code>?after=</code>", "<code>id</code> line without data", "<code>gap</code>", "starts at the newest event", "three times", "not part of a backup", "started over"} {
		if !strings.Contains(events, words) {
			t.Errorf("the docs of the events do not say %q", words)
		}
	}
}

// The docs name what a job event carries for a plugin: the assistant, the
// report's message, the start's kind and that no trigger reacts to it.
func TestThePluginDocsNameWhatAJobEventCarries(t *testing.T) {
	var jobs string
	for _, item := range docsPluginsTopic().Items {
		if item.Title == "Job events" {
			jobs = string(item.Desc)
		}
	}
	for _, words := range []string{"<code>assistant</code>", "<code>message</code>", "<code>steered</code>", "<code>data-message-id</code>", "<code>--projects-dir</code>", "Triggers never react"} {
		if !strings.Contains(jobs, words) {
			t.Errorf("the docs of job events do not say %q", words)
		}
	}
}

// The docs name the report slot and every attribute it hands a plugin.
func TestThePluginDocsNameTheReportSlot(t *testing.T) {
	var slot string
	for _, item := range docsPluginsTopic().Items {
		if item.Title == "Under a job report" {
			slot = string(item.Desc)
		}
	}
	for _, words := range []string{"<code>assistant-report</code>", "<code>data-report-assistant</code>", "<code>data-report-message</code>", "<code>data-report-terminal</code>", "<code>data-report-project</code>", "<code>data-report-verdict</code>", "shared link never"} {
		if !strings.Contains(slot, words) {
			t.Errorf("the docs of the report slot do not say %q", words)
		}
	}
}
