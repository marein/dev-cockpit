package assistant

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A template comes back exactly as it was typed: line breaks, Markdown, a
// code fence, umlauts, emoji, a first empty line, a last line break and a
// line that looks like the front matter's end. Only the CRLF a form sends
// becomes a plain line break.
func TestAMessageTemplateKeepsItsTextExactly(t *testing.T) {
	store := NewMessageTemplates(t.TempDir())
	text := "\nOwn worktree, **until releasable**.\n\n```go\nfmt.Println(\"Grüße 🚀\")\n```\n---\ntitle: not mine\n  indented\n"
	saved, err := store.Save("", "  Own   worktree ", text)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if saved.Title != "Own worktree" {
		t.Fatalf("title = %q", saved.Title)
	}
	list := store.List()
	if len(list) != 1 || list[0].Text != text || list[0].Title != "Own worktree" || list[0].Slug != saved.Slug {
		t.Fatalf("listed %#v", list)
	}
	if _, err := store.Save(saved.Slug, "Own worktree", "one\r\ntwo\rthree"); err != nil {
		t.Fatalf("save crlf: %v", err)
	}
	if got := store.List()[0].Text; got != "one\ntwo\nthree" {
		t.Fatalf("crlf text = %q", got)
	}
}

// The same title saved twice is two templates, never one written over the
// other; an edit keeps the file it names.
func TestTheSameTemplateTitleTwiceIsTwoTemplates(t *testing.T) {
	store := NewMessageTemplates(t.TempDir())
	first, _ := store.Save("", "Standup", "first")
	second, err := store.Save("", "Standup", "second")
	if err != nil || first.Slug == second.Slug {
		t.Fatalf("second save: %v, slugs %q %q", err, first.Slug, second.Slug)
	}
	if _, err := store.Save(first.Slug, "Standup again", "first edited"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	texts := map[string]string{}
	for _, entry := range store.List() {
		texts[entry.Slug] = entry.Title + ": " + entry.Text
	}
	if len(texts) != 2 || texts[first.Slug] != "Standup again: first edited" || texts[second.Slug] != "Standup: second" {
		t.Fatalf("listed %v", texts)
	}
}

// The list is sorted by title, whatever the case.
func TestTheTemplatesAreSortedByTitle(t *testing.T) {
	store := NewMessageTemplates(t.TempDir())
	for _, title := range []string{"release", "Alpha", "beta", "Zulu"} {
		if _, err := store.Save("", title, "x"); err != nil {
			t.Fatalf("save %s: %v", title, err)
		}
	}
	var titles []string
	for _, entry := range store.List() {
		titles = append(titles, entry.Title)
	}
	if got := strings.Join(titles, ","); got != "Alpha,beta,release,Zulu" {
		t.Fatalf("order %s", got)
	}
}

// The bounds hold on the server: a title is required and at most
// MaxTemplateTitle characters, a text is required and at most one message.
func TestATemplateIsRefusedOutsideItsBounds(t *testing.T) {
	store := NewMessageTemplates(t.TempDir())
	for name, c := range map[string]struct {
		slug, title, text string
		want              error
	}{
		"no title":       {"", " \n ", "x", ErrTemplateTitleMissing},
		"a long title":   {"", strings.Repeat("ä", MaxTemplateTitle+1), "x", ErrTemplateTitleTooLong},
		"no text":        {"", "t", " \r\n\t ", ErrTemplateTextMissing},
		"a long text":    {"", "t", strings.Repeat("x", MaxPromptBytes+1), ErrTemplateTextTooLong},
		"a path":         {"../memory/x", "t", "x", ErrTemplateUnknown},
		"a dotted slug":  {"a.b", "t", "x", ErrTemplateUnknown},
		"uppercase slug": {"ABC", "t", "x", ErrTemplateUnknown},
	} {
		if _, err := store.Save(c.slug, c.title, c.text); !errors.Is(err, c.want) {
			t.Fatalf("%s: err = %v, want %v", name, err, c.want)
		}
	}
	if list := store.List(); len(list) != 0 {
		t.Fatalf("a refused template was stored: %#v", list)
	}
	if _, err := store.Save("", strings.Repeat("🚀", MaxTemplateTitle), strings.Repeat("x", MaxPromptBytes)); err != nil {
		t.Fatalf("a template at its bounds was refused: %v", err)
	}
}

// At MaxTemplates a new template is refused, an edit of one is not.
func TestTheTemplatesStopAtTheirCount(t *testing.T) {
	store := NewMessageTemplates(t.TempDir())
	var first MessageTemplate
	for i := 0; i < MaxTemplates; i++ {
		saved, err := store.Save("", "t", "x")
		if err != nil {
			t.Fatalf("save %d: %v", i, err)
		}
		if i == 0 {
			first = saved
		}
	}
	if _, err := store.Save("", "one more", "x"); !errors.Is(err, ErrTemplatesFull) {
		t.Fatalf("one more: %v", err)
	}
	if _, err := store.Save(first.Slug, "edited", "y"); err != nil {
		t.Fatalf("edit at the bound: %v", err)
	}
}

// A delete takes the one file it names, a gone one is no refusal, and a slug
// that is no file name of the directory reaches nothing outside it.
func TestATemplateDeleteStaysInItsDirectory(t *testing.T) {
	state := t.TempDir()
	store := NewMessageTemplates(state)
	kept, _ := store.Save("", "kept", "x")
	gone, _ := store.Save("", "gone", "x")
	outside := filepath.Join(Root(state), "outside.md")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(gone.Slug); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := store.Delete(gone.Slug); err != nil {
		t.Fatalf("delete of a gone one: %v", err)
	}
	for _, slug := range []string{"../outside", "", "a/b", ".."} {
		if err := store.Delete(slug); !errors.Is(err, ErrTemplateUnknown) {
			t.Fatalf("delete %q: %v", slug, err)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("a delete reached outside: %v", err)
	}
	if list := store.List(); len(list) != 1 || list[0].Slug != kept.Slug {
		t.Fatalf("listed %#v", list)
	}
}

// The list reads regular template files alone: a link in the directory is
// never followed out of it.
func TestTheTemplateListFollowsNoLink(t *testing.T) {
	state := t.TempDir()
	store := NewMessageTemplates(state)
	if _, err := store.Save("", "real", "x"); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(secret, []byte("---\ntitle: secret\n---\nkey"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(Root(state), "templates", "linked.md")); err != nil {
		t.Fatal(err)
	}
	if list := store.List(); len(list) != 1 || list[0].Title != "real" {
		t.Fatalf("listed %#v", list)
	}
}

// Templates are the user's alone: they stand in a directory of their own
// beside the memory, and the instruction files a coder reads stay the same
// with templates present.
func TestTemplatesNeverReachTheInstructionFiles(t *testing.T) {
	state := t.TempDir()
	assistants, workspace, err := New(state, fakeCoders{runner: &fakeRunner{dir: t.TempDir()}}, Cockpit{StateDir: state})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	instance, err := assistants.Create("claude")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := workspace.Prepare(instance.ID); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	read := func() string {
		t.Helper()
		var b strings.Builder
		for _, name := range instructionFiles {
			data, err := os.ReadFile(filepath.Join(workspace.Dir(instance.ID), name))
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			b.Write(data)
		}
		return b.String()
	}
	before := read()
	saved, err := NewMessageTemplates(state).Save("", "Release ritual", "TEMPLATE-ONLY-WORDS")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := workspace.Prepare(instance.ID); err != nil {
		t.Fatalf("prepare again: %v", err)
	}
	if after := read(); after != before || strings.Contains(after, "TEMPLATE-ONLY-WORDS") {
		t.Fatal("a template changed the instruction files")
	}
	if _, err := os.Stat(filepath.Join(Root(state), "templates", saved.Slug+".md")); err != nil {
		t.Fatalf("the template file: %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(Root(state), "memory")); len(entries) != 0 {
		t.Fatalf("a template landed in the memory: %v", entries)
	}
}

// A picker offers the templates used last first, the most recent on top, at
// most RecentTemplates of them, the rest by title. A use of a template that
// is gone or never was is refused and a deleted one drops out of the marks.
func TestTheTemplatesUsedLastComeFirst(t *testing.T) {
	state := t.TempDir()
	store := NewMessageTemplates(state)
	slugs := map[string]string{}
	for _, title := range []string{"echo", "delta", "charlie", "bravo", "alpha"} {
		saved, err := store.Save("", title, title+" text")
		if err != nil {
			t.Fatal(err)
		}
		slugs[title] = saved.Slug
	}
	order := func() string {
		var out []string
		for _, entry := range store.Picks() {
			mark := ""
			if entry.Recent {
				mark = "*"
			}
			out = append(out, entry.Title+mark)
		}
		return strings.Join(out, " ")
	}
	if got := order(); got != "alpha bravo charlie delta echo" {
		t.Fatalf("unused order = %s", got)
	}
	for _, title := range []string{"delta", "bravo", "echo", "charlie", "bravo"} {
		if err := store.Use(slugs[title]); err != nil {
			t.Fatalf("use %s: %v", title, err)
		}
	}
	if got := order(); got != "bravo* charlie* echo* alpha delta" {
		t.Fatalf("used order = %s", got)
	}
	for _, slug := range []string{"", "../alpha", "ffffffffffffffff"} {
		if err := store.Use(slug); !errors.Is(err, ErrTemplateUnknown) {
			t.Fatalf("use of %q = %v", slug, err)
		}
	}
	if err := store.Delete(slugs["bravo"]); err != nil {
		t.Fatal(err)
	}
	if got := order(); got != "charlie* echo* delta* alpha" {
		t.Fatalf("after a delete = %s", got)
	}
	if err := store.Use(slugs["alpha"]); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(Root(state), "templates", "used.json"))
	if err != nil || strings.Contains(string(data), slugs["bravo"]) || !strings.Contains(string(data), slugs["alpha"]) {
		t.Fatalf("used.json = %s, %v", data, err)
	}
	if got := len(store.List()); got != 4 {
		t.Fatalf("the marks file is listed as a template: %d", got)
	}
}
