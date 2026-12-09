package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/forge"
	"github.com/marein/dev-cockpit/internal/forge/github"
	"github.com/marein/dev-cockpit/internal/forge/gitlab"
	"github.com/marein/dev-cockpit/internal/linecomment"
	"github.com/marein/dev-cockpit/internal/web/render"
)

func forgeThreadAt(id, quote string, resolved bool, created time.Time) linecomment.ForgeThread {
	return linecomment.ForgeThread{Kind: "gitlab", ID: id, URL: "https://gitlab.example.com/group/sub/app/-/merge_requests/4#note_" + id, Resolved: resolved,
		At:    linecomment.Place{Path: "a.txt", Line: 1, Quote: quote, Quoted: true},
		Notes: []linecomment.ForgeNote{{ID: id + "-1", Author: "root", Text: "Why " + id + "?", Created: created}, {ID: id + "-2", Text: "Because.", Created: created}}}
}

// A card opened in the aside lists the review threads of its branch and the
// local threads from the line comments: the open ones with file, line, where
// they live, quote, notes and what they take, a thread of the forge there and
// a local one through the editor's line comments, outdated where the file lost
// the quoted line, the resolved ones folded, a local one to reopen, and the
// owner's comments a publish would post. The project comments stand first,
// titled without a place: a local one, a general thread of the forge, a
// general note the forge resolves not and one it keeps alone, each taking
// what the forge takes. The hand off names the thread, the project, the
// branch and the place where there is one. A project no job names answers
// 404.
func TestAProjectViewListsTheReviewThreadsOfItsBranch(t *testing.T) {
	var (
		asked  []string
		mu     sync.Mutex
		failed atomic.Bool
	)
	root := t.TempDir()
	dir := worktreeSourceRepo(t, root, "app")
	out, err := exec.Command("git", "-C", dir, "rev-parse", "feature").Output()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(failingGitLab(strings.TrimSpace(string(out)), &failed, &asked, &mu))
	defer srv.Close()
	worktreeGit(t, dir, "remote", "add", "origin", srv.URL+"/group/sub/app.git")
	worktreeGit(t, dir, "update-ref", "refs/remotes/origin/feature", "feature")
	worktreeGit(t, dir, "switch", "-q", "feature")
	worktreeSourceRepo(t, root, "elsewhere")
	s, raw := ownerPages(t, worktreeProjects(t, root))
	f := forge.New(t.TempDir(), []forge.Provider{github.Provider{}, gitlab.Provider{}}, github.Builtin(), gitlab.Builtin())
	s.SetForge(f)
	addForgeHost(t, f, forge.Input{Kind: "gitlab", WebURL: srv.URL}, forgeStatusToken)
	inst, err := s.assistants.Create("claude")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	assistant.NewJobs(assistant.NewStore(s.cfg.StateDir)).Of(inst.ID).Save(assistant.Job{Terminal: "t-app", Project: "app", CoderID: "claude", DoneWhen: "x", State: assistant.JobSteering, CreatedAt: now})
	save := func(text string) linecomment.Comment {
		t.Helper()
		c, _, err := s.lineComments.Save("app", linecomment.Comment{Path: "a.txt", Line: 1, LineText: "a", Text: text}, linecomment.Writer{})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	mine, answered, done := save("mine"), save("answered"), save("done")
	whole, _, err := s.lineComments.Save("app", linecomment.Comment{Project: true, Text: "whole"}, linecomment.Writer{})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.lineComments.Reply("app", answered.ID, linecomment.Reply{Text: "yes"}, linecomment.Writer{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.lineComments.Resolve("app", done.ID, true, linecomment.Writer{}); err != nil {
		t.Fatal(err)
	}
	general := func(id string, unresolvable bool) linecomment.ForgeThread {
		return linecomment.ForgeThread{Kind: "gitlab", ID: id, URL: "https://gitlab.example.com/group/sub/app/-/merge_requests/4#note_" + id + "n", Project: true, Unresolvable: unresolvable,
			Notes: []linecomment.ForgeNote{{ID: id + "n", Author: "root", Text: "General " + id, Created: now}}}
	}
	s.lineComments.SyncForge("app", dir, []linecomment.ForgeThread{forgeThreadAt("d1", "a", false, now), forgeThreadAt("d2", "a", true, now), forgeThreadAt("d3", "gone", false, now),
		general("g1", false), general("g2", true), general("", true)}, true)
	lone := ""
	for _, c := range s.lineComments.List("app") {
		if c.Forge != nil && c.Project && c.Forge.Thread == "" {
			lone = c.ID
		}
	}
	if lone == "" {
		t.Fatal("the note the forge keeps alone is not a project comment")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go f.Run(ctx, s.ForgeWatches, func(string) {})
	p, err := s.projects.FindByName("app")
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if _, polled, ok := s.forgePolledOf(p); ok && polled.Status.Change != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the poller read no change request")
		}
	}
	view := func(project string) *httptest.ResponseRecorder {
		return raw(http.MethodGet, assistantProjectViewPath+"?assistant="+inst.ID+"&project="+project, "", "")
	}
	rec := view("app")
	html := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("the view answered %d: %s", rec.Code, html)
	}
	for _, want := range []string{
		`data-assistant-project-view-body="app"`,
		`data-assistant-project-back>`,
		`data-assistant-project-change="open" data-assistant-project-draft>`,
		`data-assistant-project-reviews="8" data-thread-url="/projects/app/forge/thread" data-branch="feature" data-comments-url="/projects/app/editor/comments">`,
		`<div class="card" data-line-thread="`,
		`data-thread="d1" data-line-thread-path="a.txt" data-line-thread-line="1" data-line-thread-mark="open">`,
		`href="/projects/app/editor?file=a.txt&amp;line=1" title="a.txt:1" data-file-link data-line-thread-file>a.txt:1</a>`,
		`title="A review thread on GitLab" data-line-thread-origin="forge"><i class="ti ti-brand-gitlab me-1" aria-hidden="true"></i>GitLab</span>`,
		`<div class="card" data-line-thread="` + mine.ID + `" data-line-thread-local data-line-thread-path="a.txt" data-line-thread-line="1" data-line-thread-mark="open">`,
		`data-line-thread-origin="local">local</span>`,
		`<template data-assistant-diff-comment="/projects/app/editor/comments">`,
		"data-line-thread-handoff=\"Line comment " + mine.ID + " in project app on branch feature at a.txt:1.\n\"",
		`data-line-thread-quote>a</div>`,
		`data-comment-note-author>root</span>`,
		`data-comment-note-text>Why d1?</div>`,
		`data-comment-note-author>GitLab</span>`,
		`href="https://gitlab.example.com/group/sub/app/-/merge_requests/4#note_d1" target="_blank" rel="noopener" title="Open the thread on GitLab"`,
		"data-line-thread-handoff=\"Review thread d1 in project app on branch feature at a.txt:1.\n\"",
		`data-line-thread-reply-open>`,
		`data-line-thread-resolve>`,
		`<form class="px-3 pb-2" hidden novalidate data-line-thread-reply data-thread="d1">`,
		`It is posted on merge request !4 on GitLab, for everybody who can read it there.`,
		`data-assistant-project-unpublished-box="3"`,
		`2 line comments and 1 project comment not published`,
		`data-assistant-project-publish="/projects/app/forge/publish" data-forge-publish-forge="GitLab" data-forge-publish-noun="merge request" data-forge-publish-ref="!4" data-ids="` + whole.ID + ` ` + mine.ID + ` ` + done.ID + `" data-general="1"><i class="ti ti-send me-1" aria-hidden="true"></i>Publish</button>`,
		`data-assistant-project-resolved-toggle><span data-fold-shut>Show 2 resolved threads</span><span data-fold-open>Hide resolved threads</span></button>`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("the view lacks %s:\n%s", want, html)
		}
	}
	open, resolved, _ := strings.Cut(html, "data-assistant-project-threads-resolved")
	if strings.Contains(open, `data-thread="d2"`) || !strings.Contains(resolved, `data-thread="d2"`) || strings.Count(resolved, "data-line-thread-resolve>") != 0 {
		t.Fatalf("the resolved thread stands among the open ones or offers a resolve:\n%s", html)
	}
	local := func(id string) string {
		at := html[strings.Index(html, `data-line-thread="`+id+`"`):]
		if end := strings.Index(at[1:], `<div class="card" data-line-thread=`); end >= 0 {
			return at[:end+1]
		}
		return at
	}
	for id, want := range map[string][]string{
		mine.ID:     {`data-comment-note-author>You</span>`, `data-comment-note-text>mine</div>`, `data-line-thread-reply-open>`, `data-line-thread-resolve>`, `<form class="px-3 pb-2" hidden novalidate data-line-thread-reply>`, `value="1" data-line-thread-reply-resolve><span class="form-check-label">Resolve the thread</span>`, `title="Edit comment" aria-label="Edit comment" data-comment-note-edit>`, `<form class="mt-1" hidden novalidate data-comment-note-form>`, `aria-label="Edit comment" data-comment-note-field></textarea>`},
		answered.ID: {`data-comment-note-text>yes</div>`, `data-line-thread-resolve>`, `<span class="ms-auto d-flex gap-1 me-n2">`, `title="Delete reply" aria-label="Delete reply" data-comment-note-drop>`, `title="Edit reply" aria-label="Edit reply" data-comment-note-edit>`, `<div class="invalid-feedback">A reply is required.</div>`},
		done.ID:     {`data-line-thread-reopen>`, `value="0" data-line-thread-reply-resolve><span class="form-check-label">Reopen the thread</span>`},
	} {
		chunk := local(id)
		for _, w := range append(want, `title="Delete comment" aria-label="Delete comment" data-line-thread-delete>`) {
			if !strings.Contains(chunk, w) {
				t.Fatalf("the local thread lacks %s:\n%s", w, chunk)
			}
		}
		if strings.Contains(chunk, "form-hint") || strings.Contains(chunk, "data-thread=") || strings.Contains(chunk, "data-line-thread-forge") {
			t.Fatalf("a local thread speaks of the forge:\n%s", chunk)
		}
		head, rest, _ := strings.Cut(chunk, "data-line-thread-notes")
		_, bin, _ := strings.Cut(head, `data-line-thread-origin="local">local</span>`)
		if !strings.Contains(bin, "data-line-thread-delete>") || strings.Contains(rest, "data-line-thread-delete") {
			t.Fatalf("the bin of a local thread does not stand in its head after the badge:\n%s", chunk)
		}
	}
	card := func(id string) string { return `data-line-thread="` + id + `"` }
	if strings.Contains(open, card(done.ID)) || !strings.Contains(resolved, card(done.ID)) || strings.Contains(resolved, card(answered.ID)) {
		t.Fatalf("the resolved local thread stands among the open ones:\n%s", html)
	}
	firstLine := strings.Index(open, "data-line-thread-file")
	for id, want := range map[string][]string{
		whole.ID: {`data-line-thread-local>`, `title="In the cockpit only" data-line-thread-origin="local">local</span>`, `data-comment-note-text>whole</div>`,
			`data-line-thread-reply-open>`, `data-line-thread-resolve>`, "data-line-thread-handoff=\"Project comment " + whole.ID + " in project app on branch feature.\n\""},
		"g1": {`data-thread="g1">`, `title="A general comment on GitLab" data-line-thread-origin="forge">`, `data-comment-note-text>General g1</div>`, `data-line-thread-forge>`,
			`data-line-thread-reply-open>`, `data-line-thread-resolve>`, "data-line-thread-handoff=\"General thread g1 in project app on branch feature.\n\""},
		"g2": {`data-thread="g2">`, `data-line-thread-reply-open>`, "data-line-thread-handoff=\"General thread g2 in project app on branch feature.\n\""},
		lone: {`data-comment-note-text>General </div>`, "data-line-thread-handoff=\"Project comment " + lone + " in project app on branch feature.\n\""},
	} {
		at := strings.Index(open, `data-line-thread="`+id+`"`)
		if id == "g1" || id == "g2" {
			at = strings.LastIndex(open[:strings.Index(open, `data-thread="`+id+`"`)], `<div class="card"`)
		}
		if at < 0 || at > firstLine {
			t.Fatalf("the project comment %s does not stand before the line comments:\n%s", id, html)
		}
		chunk := open[at:]
		if end := strings.Index(chunk[1:], `<div class="card" data-line-thread=`); end >= 0 {
			chunk = chunk[:end+1]
		}
		for _, w := range append(want, `data-line-thread-project>Project comment</span>`) {
			if !strings.Contains(chunk, w) {
				t.Fatalf("the project comment %s lacks %s:\n%s", id, w, chunk)
			}
		}
		if strings.Contains(chunk, "data-line-thread-file") || strings.Contains(chunk, "data-line-thread-quote") || strings.Contains(chunk, "data-line-thread-outdated") {
			t.Fatalf("the project comment %s names a place:\n%s", id, chunk)
		}
		if id == "g2" && strings.Contains(chunk, "data-line-thread-resolve") {
			t.Fatalf("a general note the forge does not resolve offers a resolve:\n%s", chunk)
		}
		if id == lone && (strings.Contains(chunk, "data-thread=") || strings.Contains(chunk, "data-line-thread-reply") || strings.Contains(chunk, "data-line-thread-resolve")) {
			t.Fatalf("a note the forge keeps alone takes a write:\n%s", chunk)
		}
	}
	d3 := html[strings.Index(html, `data-thread="d3"`):]
	if !strings.Contains(d3[:strings.Index(d3, "data-comment-note")], "data-line-thread-outdated>outdated</span>") {
		t.Fatalf("the thread whose line is gone is not outdated:\n%s", html)
	}
	if strings.Count(open, "data-line-thread-outdated") != 1 {
		t.Fatalf("a thread that stands is outdated:\n%s", html)
	}
	if strings.Count(html, "data-comment-note-edit>") != 5 || strings.Count(html, "data-comment-note-form>") != 5 {
		t.Fatalf("a note of the forge offers an edit or a local one none:\n%s", html)
	}
	if strings.Count(html, "data-line-thread-delete>") != 4 || strings.Count(html, "data-comment-note-drop>") != 1 {
		t.Fatalf("a thread of the forge or its note offers a delete:\n%s", html)
	}
	for at, mark := range map[string]string{card(mine.ID): "open", `data-thread="d2"`: "resolved", `data-thread="d3"`: "outdated", card(done.ID): "resolved"} {
		rest := html[strings.Index(html, at):]
		if head := rest[:strings.Index(rest, ">")]; !strings.Contains(head, `data-line-thread-mark="`+mark+`"`) {
			t.Fatalf("the thread %s is not marked %s for the diff:\n%s", at, mark, head)
		}
	}
	if rec := view("elsewhere"); rec.Code != http.StatusNotFound {
		t.Fatalf("a project no job names answered %d", rec.Code)
	}
	if rec := view(""); rec.Code != http.StatusNotFound {
		t.Fatalf("no project answered %d", rec.Code)
	}
	if rec := raw(http.MethodGet, assistantProjectViewPath+"?assistant=nobody&project=app", "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("an unknown assistant answered %d", rec.Code)
	}
}

// A guest of an assistant's link reads a project of its jobs read only: the
// threads of the forge and the local ones with their notes, a file leading
// into the share where the link grants the project and nowhere else, and
// nothing that writes, no thread id of the forge and no hand off. A project of
// another assistant is the plain 404.
func TestAGuestReadsAProjectViewReadOnly(t *testing.T) {
	sa := newSharedAssistant(t)
	jobs := assistant.NewJobs(assistant.NewStore(sa.s.cfg.StateDir))
	now := time.Now().UTC()
	for _, job := range []assistant.Job{
		{Terminal: "coder-shop", Project: "shop", State: assistant.JobSteering, CreatedAt: now},
		{Terminal: "coder-blog", Project: "blog", State: assistant.JobDone, CreatedAt: now},
	} {
		job.CoderID, job.DoneWhen = "claude", "x"
		jobs.Of(sa.id).Save(job)
	}
	jobs.Of(sa.other).Save(assistant.Job{Terminal: "coder-other", Project: "other", CoderID: "claude", DoneWhen: "x", State: assistant.JobSteering, CreatedAt: now})
	root := sa.s.projects.Root
	thread := forgeThreadAt("d1", "x", false, now)
	thread.At.Path = "README.md"
	sa.s.lineComments.SyncForge("shop", root+"/shop", []linecomment.ForgeThread{thread}, true)
	thread.At.Path = "notes.md"
	sa.s.lineComments.SyncForge("blog", root+"/blog", []linecomment.ForgeThread{thread}, true)
	mine, _, err := sa.s.lineComments.Save("shop", linecomment.Comment{Path: "README.md", Line: 1, Text: "local note"}, linecomment.Writer{})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := sa.s.lineComments.Save("blog", linecomment.Comment{Path: "notes.md", Line: 1, Text: "done"}, linecomment.Writer{}); err != nil {
		t.Fatal(err)
	}
	for _, c := range sa.s.lineComments.List("blog") {
		if c.Forge == nil {
			if _, _, err := sa.s.lineComments.Resolve("blog", c.ID, true, linecomment.Writer{}); err != nil {
				t.Fatal(err)
			}
		}
	}
	base := sa.link(t, []string{"shop"}, sa.id)

	page := sa.guest(base + "/assistants/" + sa.id).Body.String()
	if want := `view-url="` + base + assistantProjectViewPath + `?assistant=` + sa.id + `"`; !strings.Contains(page, want) {
		t.Fatalf("the guest's aside lacks %s", want)
	}
	read := func(project string) string {
		t.Helper()
		rec := sa.guest(base + assistantProjectViewPath + "?assistant=" + sa.id + "&project=" + project)
		if rec.Code != http.StatusOK {
			t.Fatalf("the guest's view of %s answered %d", project, rec.Code)
		}
		return rec.Body.String()
	}
	shop, blog := read("shop"), read("blog")
	for _, want := range []string{`href="` + base + `/projects/shop/editor?file=README.md&amp;line=1" title="README.md:1" data-file-link`, `data-comment-note-author>root</span>`, `data-comment-note-text>Why d1?</div>`, `<div class="card" data-line-thread="` + mine.ID + `" data-line-thread-local data-line-thread-path="README.md" data-line-thread-line="1" data-line-thread-mark="`, `data-comment-note-author>Owner</span>`, `data-comment-note-text>local note</div>`} {
		if !strings.Contains(shop, want) {
			t.Fatalf("the guest's view lacks %s:\n%s", want, shop)
		}
	}
	if !strings.Contains(blog, `<span class="text-truncate min-w-0 font-monospace" title="notes.md:1" data-line-thread-file>notes.md:1</span>`) || !strings.Contains(blog, `data-line-thread-origin="local"`) || strings.Contains(blog, "/projects/blog/editor") {
		t.Fatalf("a project the link does not grant leads somewhere:\n%s", blog)
	}
	for _, never := range []string{"data-thread=", "data-line-thread-handoff", "data-line-thread-reply", "data-line-thread-resolve", "data-line-thread-reopen", "data-comments-url", "data-comment-note-edit", "data-comment-note-drop", "data-line-thread-delete", "data-assistant-project-publish", "data-assistant-diff-comment", "data-assistant-project-comment", "data-project-comment", `href="/projects`, "<form", "csrf_token"} {
		if strings.Contains(shop+blog, never) {
			t.Fatalf("the guest's view carries %s:\n%s", never, shop+blog)
		}
	}
	sa.notFound(t, "a project of another assistant", base+assistantProjectViewPath+"?assistant="+sa.id+"&project=other")
	sa.notFound(t, "another assistant's view", base+assistantProjectViewPath+"?assistant="+sa.other+"&project=other")
}

// A guest reads the diff of a file the view lists, on a project the link does
// not grant too, and nothing else: a file the view does not list, a project
// no job of the link's assistant names and another assistant are the plain
// 404.
func TestAGuestReadsTheDiffOfAListedFile(t *testing.T) {
	sa := newSharedAssistant(t)
	jobs := assistant.NewJobs(assistant.NewStore(sa.s.cfg.StateDir))
	now := time.Now().UTC()
	jobs.Of(sa.id).Save(assistant.Job{Terminal: "coder-blog", Project: "blog", CoderID: "claude", DoneWhen: "x", State: assistant.JobDone, CreatedAt: now})
	jobs.Of(sa.other).Save(assistant.Job{Terminal: "coder-shop", Project: "shop", CoderID: "claude", DoneWhen: "x", State: assistant.JobSteering, CreatedAt: now})
	blog := filepath.Join(sa.s.projects.Root, "blog")
	for name, content := range map[string]string{".gitignore": "secret.txt\n", "secret.txt": "secret\n"} {
		if err := os.WriteFile(filepath.Join(blog, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q", "-b", "master"}, {"config", "user.email", "t@example.com"}, {"config", "user.name", "t"}, {"config", "commit.gpgsign", "false"}, {"add", "-A"}, {"commit", "-qm", "init"}} {
		worktreeGit(t, blog, args...)
	}
	if err := os.WriteFile(filepath.Join(blog, "notes.md"), []byte("x\ny\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	base := sa.link(t, []string{"shop"}, sa.id)
	if page := sa.guest(base + "/assistants/" + sa.id).Body.String(); !strings.Contains(page, `diff-url="`+base+assistantProjectDiffPath+`?assistant=`+sa.id+`"`) {
		t.Fatalf("the guest's aside lacks its diff path:\n%s", page)
	}
	ask := func(assistant, project, list, path string) string {
		return base + assistantProjectDiffPath + "?" + url.Values{"assistant": {assistant}, "project": {project}, "list": {list}, "path": {path}}.Encode()
	}
	for _, list := range []string{render.ChangesFiles, render.ChangesUncommitted} {
		rec := sa.guest(ask(sa.id, "blog", list, "notes.md"))
		var got projectDiff
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got != (projectDiff{Original: "x\n", Content: "x\ny\n"}) {
			t.Fatalf("the guest's diff of the list %s answered %d %s", list, rec.Code, rec.Body.String())
		}
	}
	view := sa.guest(base + assistantProjectViewPath + "?assistant=" + sa.id + "&project=blog&section=changes").Body.String()
	if files, _, _ := changeList(t, view, render.ChangesUncommitted); !strings.Contains(strings.Join(rowsOf(files), ", "), "? notes.md +2 −0") || strings.Contains(view, `href="/projects`) || strings.Contains(view, "data-file-url") || strings.Contains(view, "data-assistant-changed-open") {
		t.Fatalf("the guest's uncommitted files lead off the link:\n%s", view)
	}
	sa.notFound(t, "a file the view does not list", ask(sa.id, "blog", render.ChangesUncommitted, "secret.txt"))
	sa.notFound(t, "a list the view does not show", ask(sa.id, "blog", "commits", "notes.md"))
	sa.notFound(t, "a project no job of the assistant names", ask(sa.id, "shop", render.ChangesFiles, "README.md"))
	sa.notFound(t, "another assistant's project", ask(sa.other, "shop", render.ChangesUncommitted, "README.md"))
}

// A thread is one rendering the editor pulls, under its line and in its
// dialog: each note by who wrote it in the reader's words with the edit and
// the delete of what the reader may change, a reply for whoever writes
// comments, a resolve for whoever may change the thread, a thread of the
// forge by its authors there and with neither. A thread nobody holds is a
// 404.
func TestTheThreadNotesNameTheirWritersForEachReader(t *testing.T) {
	f := newCommentGuests(t)
	f.r.GET("/projects/:name/editor/comments/thread", f.s.handleEditorCommentThread)
	if rec := f.send(f.anna, "/projects/shop/editor/comments/reply", map[string]string{"thread": f.owner.ID, "text": "anna's reply"}); rec.Code != http.StatusOK {
		t.Fatalf("Anna's reply answered %d %s", rec.Code, rec.Body.String())
	}
	notes := func(token, id string) (int, string) {
		target := "/projects/shop/editor/comments/thread?id=" + id
		if token != "" {
			target = sharePathPrefix + token + target
		}
		rec := httptest.NewRecorder()
		f.r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		return rec.Code, rec.Body.String()
	}
	shape := func(html string) string {
		var out []string
		for _, note := range strings.Split(html, "data-comment-note=")[1:] {
			author := note[strings.Index(note, "data-comment-note-author>")+len("data-comment-note-author>"):]
			line := author[:strings.Index(author, "</span>")]
			if strings.Contains(note, "data-comment-note-edit") {
				line += " +edit"
			}
			if strings.Contains(note, "data-comment-note-drop") {
				line += " +drop"
			}
			out = append(out, line)
		}
		return strings.Join(out, " | ")
	}
	for _, c := range []struct{ who, token, want string }{
		{"the owner", "", "You +edit | Anna +edit +drop"},
		{"Anna", f.anna, "Owner | You +edit +drop"},
		{"Bert", f.bert, "Owner | Anna"},
	} {
		code, html := notes(c.token, f.owner.ID)
		if code != http.StatusOK || shape(html) != c.want {
			t.Fatalf("%s reads %d %q, want %q:\n%s", c.who, code, shape(html), c.want, html)
		}
	}
	if code, html := notes("", f.owner.ID); !strings.Contains(html, `title="Edit comment" aria-label="Edit comment"`) || !strings.Contains(html, `title="Delete reply" aria-label="Delete reply"`) || !strings.Contains(html, `<dc-time class="text-nowrap" datetime="`) || code != http.StatusOK {
		t.Fatalf("the owner's notes lack their labels or times:\n%s", html)
	}
	actions := func(html string) string {
		var out []string
		for _, mark := range []string{"data-line-thread-reply-open", "data-line-thread-resolve", "data-line-thread-delete", "data-line-thread-file", "data-line-thread-kind>Line comment"} {
			if strings.Contains(html, mark) {
				out = append(out, mark)
			}
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct{ who, token, want string }{
		{"the owner", "", "data-line-thread-reply-open data-line-thread-resolve data-line-thread-delete data-line-thread-kind>Line comment"},
		{"Anna", f.anna, "data-line-thread-reply-open data-line-thread-kind>Line comment"},
		{"Bert", f.bert, "data-line-thread-kind>Line comment"},
	} {
		if _, html := notes(c.token, f.owner.ID); actions(html) != c.want {
			t.Fatalf("%s's card offers %q, want %q:\n%s", c.who, actions(html), c.want, html)
		}
	}
	thread := forgeThreadAt("d1", "one", false, time.Now())
	f.s.lineComments.SyncForge("shop", f.s.projects.Root+"/shop", []linecomment.ForgeThread{thread}, true)
	var forgeID string
	for _, c := range f.s.lineComments.List("shop") {
		if c.Forge != nil {
			forgeID = c.ID
		}
	}
	if code, html := notes("", forgeID); code != http.StatusOK || shape(html) != "root | gitlab" || actions(html) != "data-line-thread-kind>Line comment" {
		t.Fatalf("the forge's thread reads %d %q and offers %q:\n%s", code, shape(html), actions(html), html)
	}
	if code, _ := notes("", "nobody"); code != http.StatusNotFound {
		t.Fatalf("a thread nobody holds answered %d", code)
	}
}

// A line that would break shows its breaks as escapes, the way the editor's
// visibleLine shows them.
func TestVisibleLineEscapesWhatBreaksALine(t *testing.T) {
	got := ""
	for _, part := range render.VisibleLine("a\tb\u2028c\x01\u0085") {
		if part.Escape {
			got += "[" + part.Text + "]"
		} else {
			got += part.Text
		}
	}
	if want := `a[\t]b[\u2028]c[\x01][\x85]`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
