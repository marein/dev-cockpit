package web

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
)

// A card leads into its project's editor beside the name, on the card and
// over the project it opens, and a commit of Changes into the editor's
// compare of the commit with its parent: a merge with its first parent, a
// root commit nowhere, having none. A guest is led there only on a project
// the link grants, every other commit standing as text.
func TestAProjectLeadsIntoItsEditorFromItsCardAndItsCommits(t *testing.T) {
	path := os.Getenv("PATH")
	sa := newSharedAssistant(t)
	t.Setenv("PATH", path)
	root := sa.s.projects.Root
	repo := func(name string) func(args ...string) string {
		dir := filepath.Join(root, name)
		worktreeGit(t, dir, "init", "-q", "-b", "master")
		for _, kv := range [][2]string{{"user.email", "t@example.com"}, {"user.name", "t"}, {"commit.gpgsign", "false"}} {
			worktreeGit(t, dir, "config", kv[0], kv[1])
		}
		return func(args ...string) string {
			worktreeGit(t, dir, args...)
			if args[0] != "commit" && args[0] != "merge" {
				return ""
			}
			return strings.TrimSpace(gitOutput(t, dir, "rev-parse", "HEAD"))
		}
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	shop := repo("shop")
	shop("add", "-A")
	start := shop("commit", "-qm", "init")
	shop("switch", "-qc", "feature")
	write("shop/a.txt", "a\n")
	shop("add", "-A")
	first := shop("commit", "-qm", "Add a")
	shop("switch", "-qc", "side")
	write("shop/side.txt", "s\n")
	shop("add", "-A")
	side := shop("commit", "-qm", "Side work")
	shop("switch", "-q", "feature")
	merge := shop("merge", "-q", "--no-ff", "-m", "Merge side", "side")
	shop("switch", "-q", "--orphan", "vendor")
	write("shop/vendor.txt", "v\n")
	shop("add", "vendor.txt")
	vendor := shop("commit", "-qm", "Vendor root")
	shop("switch", "-q", "feature")
	vendored := shop("merge", "-q", "--no-ff", "--allow-unrelated-histories", "-m", "Merge vendor", "vendor")
	write("shop/b.txt", "b\n")
	shop("add", "-A")
	last := shop("commit", "-qm", "Add b")
	blog := repo("blog")
	blog("add", "-A")
	blog("commit", "-qm", "init")
	write("blog/notes.md", "y\n")
	blogged := blog("commit", "-qam", "More notes")
	jobs := assistant.NewJobs(assistant.NewStore(sa.s.cfg.StateDir)).Of(sa.id)
	now := time.Now().UTC()
	for _, job := range []assistant.Job{
		{Terminal: "coder-shop", Project: "shop", State: assistant.JobSteering, CreatedAt: now},
		{Terminal: "coder-blog", Project: "blog", State: assistant.JobDone, CreatedAt: now},
	} {
		job.CoderID, job.DoneWhen = "claude", "x"
		jobs.Save(job)
	}
	pair := func(base, from, to string) string {
		return `href="` + base + `/projects/shop/editor?from=` + from + `&amp;to=` + to + `&amp;view=compare" title="Compare ` + to[:7] + ` with its parent in the editor" data-file-link data-assistant-changes-commit="` + to[:7] + `">`
	}
	text := func(sha string) string {
		return `<div class="list-group-item border-0 d-flex align-items-start gap-2 px-2 py-1 small" data-assistant-changes-commit="` + sha[:7] + `">`
	}
	view := func(base, project string) string {
		return base + assistantProjectViewPath + "?assistant=" + sa.id + "&project=" + project + "&section=changes&more=commits"
	}
	expect := func(who, page string, want, never []string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(page, w) {
				t.Fatalf("%s lacks %s:\n%s", who, w, page)
			}
		}
		for _, n := range never {
			if strings.Contains(page, n) {
				t.Fatalf("%s carries %s:\n%s", who, n, page)
			}
		}
	}

	editor := func(base, project string) string {
		return `href="` + base + `/projects/` + project + `/editor" title="Open ` + project + ` in the editor" data-assistant-project-editor>`
	}
	expect("the owner's cards", sa.get(assistantProjectsPath+"?assistant="+sa.id), []string{editor("", "shop"), editor("", "blog"), `href="/projects#project-shop" data-assistant-project-link>`}, nil)
	expect("the owner's view", sa.get(view("", "shop")), []string{
		editor("", "shop"),
		pair("", vendored, last), pair("", merge, vendored), pair("", first, merge), pair("", first, side), pair("", start, first),
		text(vendor),
	}, []string{"to=" + vendor})
	expect("the owner's view of a project on its main branch", sa.get(view("", "blog")), []string{`href="/projects/blog/editor?from=`}, nil)

	base := sa.link(t, []string{"shop"}, sa.id)
	rec := sa.guest(base + assistantProjectsPath + "?assistant=" + sa.id)
	if rec.Code != http.StatusOK {
		t.Fatalf("the guest's tab answered %d", rec.Code)
	}
	expect("the guest's cards", rec.Body.String(), []string{editor(base, "shop")}, []string{"/projects/blog/editor"})
	rec = sa.guest(view(base, "shop"))
	expect("the guest's view", rec.Body.String(), []string{editor(base, "shop"), pair(base, vendored, last), pair(base, first, merge), text(vendor)}, []string{`href="/projects`})
	rec = sa.guest(view(base, "blog"))
	expect("the guest's view off the link", rec.Body.String(), []string{text(blogged)}, []string{"data-assistant-project-editor", "/projects/blog/editor"})
}
