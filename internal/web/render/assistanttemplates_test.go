package render

import (
	"strings"
	"testing"
)

// A row shows the start of a template's text: the first lines that hold
// something, cut with an ellipsis where more follows.
func TestATemplateRowShowsTheStartOfItsText(t *testing.T) {
	for text, want := range map[string]string{
		"one line":                         "one line",
		"\n\nfirst\n\n  second\nthird\n":   "first\n  second\nthird",
		"a\n\nb\nc\nd":                     "a\nb\nc…",
		strings.Repeat("ü", 200):           strings.Repeat("ü", templateStartRunes) + "…",
		"```go\nfmt.Println()\n```\nafter": "```go\nfmt.Println()\n```…",
	} {
		if got := (AssistantTemplate{Text: text}).Start(); got != want {
			t.Fatalf("Start(%q) = %q, want %q", text, got, want)
		}
	}
}

// The sheet's add form says how a placeholder is written, as text.
func TestTheTemplatesSheetNamesThePlaceholders(t *testing.T) {
	tmpl := HTMLTemplate(func(p string) string { return p }, "test", "test", nil, nil)
	var out strings.Builder
	if err := tmpl.ExecuteTemplate(&out, "assistant_templates_content.gohtml", AssistantTemplatesData{MaxTitle: 60, MaxTextKB: 32, MaxCount: 200}); err != nil {
		t.Fatalf("render the templates sheet: %v", err)
	}
	if want := `Max 32 KB. Placeholders like <code>{{name}}</code> or <code>{{name:default}}</code> are filled in by you on insert.`; !strings.Contains(out.String(), want) {
		t.Errorf("the add form's hint misses %s", want)
	}
}

// The picker stands in the composer beside the @ list with the button inside
// the message box, both reaching the list by an id that starts with the
// surface's, so two assistant tabs keep theirs apart. Its rows, notes, empty
// state and the form for a template's placeholders ship as markup, nothing of
// them is built in the browser.
func TestTheTemplatePickerStandsInTheComposer(t *testing.T) {
	tab := renderAssistantWork(t, AssistantData{ID: "a1", PostURL: "/assistants/a1", TabURL: "/assistants/a1/tab"})
	for _, want := range []string{
		`<dc-template-picker input="[data-assistant-input]" bound=".dc-assistant-main" list-url="/assistants/templates" sheet="#assistant-templates">`,
		`data-template-panel hidden>`,
		`role="listbox" id="assistant-a1-template-list"`,
		`aria-controls="assistant-a1-template-list" aria-keyshortcuts="Control+Alt+P Meta+Alt+P" data-template-open>`,
		`<template data-template-row>`, `<template data-template-note>`, `<template data-template-empty>`,
		`aria-labelledby="assistant-a1-template-fill-title" id="assistant-a1-template-fill" data-template-fill hidden>`,
		`data-template-back>`, `data-template-fields>`, `data-template-insert>`, `<template data-template-field>`,
	} {
		if !strings.Contains(tab, want) {
			t.Errorf("the tab's composer misses %s", want)
		}
	}
	box := tab[strings.Index(tab, `dc-composer-box`):]
	if open := strings.Index(box, "data-template-open"); open < 0 || open > strings.Index(box, "</div>") {
		t.Error("the button does not stand inside the message box")
	}
	if page := renderAssistantWork(t, AssistantData{ID: "a1", PostURL: "/assistants/a1"}); !strings.Contains(page, `id="assistant-template-list"`) {
		t.Error("the page's picker misses its list")
	}
	if blocked := renderAssistantWork(t, AssistantData{ID: "a1", PostURL: "/assistants/a1", Blocked: "Full."}); strings.Contains(blocked, "dc-template-picker") || strings.Contains(blocked, "data-template-open") {
		t.Error("a read only composer offers templates")
	}
}
