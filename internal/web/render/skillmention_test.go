package render

import (
	"strings"
	"testing"
)

func TestSkillMentionRendersInPageAndEditorTab(t *testing.T) {
	page := renderAssistantWork(t, AssistantData{
		ID:        "a1",
		PostURL:   "/assistants/a1",
		SkillsURL: "/assistants/a1/skills",
	})
	for _, want := range []string{
		`<dc-skill-mention input="[data-assistant-input]" bound=".dc-assistant-main" skills-url="/assistants/a1/skills">`,
		`<div class="card dc-mention" data-skill-panel hidden>`,
		`<i class="ti ti-slash text-primary" aria-hidden="true"></i>`,
		`data-skill-count aria-live="polite"`,
		`data-skill-busy hidden`,
		`role="listbox" id="assistant-skill-list" aria-label="Skills" data-skill-list`,
		`<template data-skill-row-template>`,
		`<i class="ti ti-tool" aria-hidden="true"></i>`,
		`data-skill-name`,
		`data-skill-desc`,
		`<template data-skill-note-template>`,
		`data-skill-note`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the assistant page misses %s", want)
		}
	}

	tab := renderAssistantWork(t, AssistantData{
		ID:        "a1",
		PostURL:   "/assistants/a1",
		TabURL:    "/assistants/a1/tab",
		SkillsURL: "/assistants/a1/skills",
	})
	for _, want := range []string{
		`skills-url="/assistants/a1/skills"`,
		`role="listbox" id="assistant-a1-skill-list" aria-label="Skills" data-skill-list`,
	} {
		if !strings.Contains(tab, want) {
			t.Errorf("the editor assistant tab misses %s", want)
		}
	}
}

func TestSkillMentionOmittedWhenBlockedOrReadOnly(t *testing.T) {
	blocked := renderAssistantWork(t, AssistantData{
		ID:        "a1",
		PostURL:   "/assistants/a1",
		SkillsURL: "/assistants/a1/skills",
		Blocked:   "Unavailable.",
	})
	if strings.Contains(blocked, "dc-skill-mention") || strings.Contains(blocked, "data-skill-panel") {
		t.Error("blocked assistant composer rendered dc-skill-mention")
	}

	readOnly := renderPart(t, "guest_assistant.gohtml", GuestAssistantData{
		Page: Page{Access: Access{Guest: true, Base: "/share/tok", Assistants: true}},
		ID:   "a1",
		Name: "Shared",
		Ctx:  &AssistantCtxData{Path: "/assistants/a1"},
	})
	if strings.Contains(readOnly, "<dc-skill-mention") || strings.Contains(readOnly, "<dc-file-mention") {
		t.Error("a guest who may not write has the popups of a message box")
	}
}
