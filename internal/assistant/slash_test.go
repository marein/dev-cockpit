package assistant

import (
	"strings"
	"testing"
)

func TestParseSlashSkill(t *testing.T) {
	valid := []struct {
		prompt string
		name   string
		rest   string
	}{
		{"/dev-cockpit-git", "dev-cockpit-git", ""},
		{"/my-skill args here", "my-skill", " args here"},
		{"/plugin:skill arg1 arg2", "plugin:skill", " arg1 arg2"},
		{"/document_deliverables\nsecond line", "document_deliverables", "\nsecond line"},
		{"/skill\twith tab", "skill", "\twith tab"},
		{"/a", "a", ""},
	}
	for _, tc := range valid {
		name, rest, ok := ParseSlashSkill(tc.prompt)
		if !ok || name != tc.name || rest != tc.rest {
			t.Errorf("ParseSlashSkill(%q) = (%q, %q, %v), want (%q, %q, true)", tc.prompt, name, rest, ok, tc.name, tc.rest)
		}
	}

	invalid := []string{
		"",
		"/",
		"/ skill",
		"/\nfoo",
		" /skill",
		"\t/skill",
		"\n/skill",
		"hello /skill",
		"/etc/hosts",
		"/etc/hosts read this",
		"//comment",
		"/bad\\path",
		"/bad\x00name",
		"/bad\x1bname",
		"/bad\u200bname",
		"/" + strings.Repeat("a", MaxSlashSkillNameRunes+1),
		"/\xffinvalid",
	}
	for _, prompt := range invalid {
		if name, rest, ok := ParseSlashSkill(prompt); ok {
			t.Errorf("ParseSlashSkill(%q) = (%q, %q, true), want false", prompt, name, rest)
		}
	}
}

func TestWithNotesPreservesLeadingSlashPrompts(t *testing.T) {
	lines := []noteLine{{headline: "DONE: readme-task", count: 1}}

	gotSlash := withNotes(lines, "/dev-cockpit-git push origin main")
	wantSlash := "/dev-cockpit-git push origin main\n\n" +
		"Since your last answer the cockpit wrote 1 note into this thread, newest first. job-list and assistant-show on yourself say what, look only when the user's message needs it.\n" +
		"- DONE: readme-task"
	if gotSlash != wantSlash {
		t.Fatalf("slash prompt with notes:\ngot:\n%s\nwant:\n%s", gotSlash, wantSlash)
	}
	if name, _, ok := ParseSlashSkill(gotSlash); !ok || name != "dev-cockpit-git" {
		t.Fatalf("leading slash token lost after withNotes: %q", gotSlash)
	}

	gotBare := withNotes(lines, "/dev-cockpit-git")
	if !strings.HasPrefix(gotBare, "/dev-cockpit-git\n\nSince your last answer") {
		t.Fatalf("bare slash prompt with notes = %q", gotBare)
	}

	gotAttached := withNotes(lines, withAttachments("/dev-cockpit-git push", []Attachment{{Path: "/tmp/a.txt"}}))
	if !strings.HasPrefix(gotAttached, "/dev-cockpit-git push\n\nAttached files:\n- /tmp/a.txt\n\nSince your last answer") {
		t.Fatalf("slash prompt with attachments and notes = %q", gotAttached)
	}

	for _, nonSlash := range []string{"/etc/hosts", " /dev-cockpit-git", "hello /dev-cockpit-git", "\n/dev-cockpit-git"} {
		got := withNotes(lines, nonSlash)
		if !strings.HasPrefix(got, "Since your last answer") || !strings.HasSuffix(got, "\n\n"+nonSlash) {
			t.Fatalf("non slash prompt %q should keep notes in front, got:\n%s", nonSlash, got)
		}
	}
}
