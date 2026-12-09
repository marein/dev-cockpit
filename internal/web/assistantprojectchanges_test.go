package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/git"
	"github.com/marein/dev-cockpit/internal/linecomment"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// changeList reads the list of Changes named list out of a view: the files
// it carries, nil where it carries none, and their version, ok where the view
// holds the list.
func changeList(t *testing.T, html, list string) (files []git.RevisionChange, version string, ok bool) {
	t.Helper()
	_, rest, ok := strings.Cut(html, `<div data-assistant-changes-list="`+list+`" data-version="`)
	if !ok {
		return nil, "", false
	}
	version, rest, _ = strings.Cut(rest, `"`)
	if next := strings.Index(rest, "data-assistant-changes-list="); next >= 0 {
		rest = rest[:next]
	}
	_, data, sent := strings.Cut(rest, `<script type="application/json" data-assistant-changes-data>`)
	if !sent {
		return nil, version, true
	}
	data, _, _ = strings.Cut(data, "</script>")
	files = []git.RevisionChange{}
	if err := json.Unmarshal([]byte(data), &files); err != nil {
		t.Fatalf("the list %s carries %s: %v", list, data, err)
	}
	return files, version, true
}

// rowsOf reads files the way a row shows them.
func rowsOf(files []git.RevisionChange) []string {
	rows := make([]string, 0, len(files))
	for _, f := range files {
		rows = append(rows, fmt.Sprintf("%s %s +%d −%d", f.Status, f.Path, f.Added, f.Removed))
	}
	return rows
}

// A card counts what its branch brought since it split from the main branch
// and opens the project on its Changes: the counts, the base it compares
// with, the working copy's files, the branch's files with the largest change
// first for the page to list, a file opening the editor's compare on it, and
// the commits newest first. A project without a forge offers Reviews beside Changes with its
// field of a new project comment and says it has no comment until a local
// thread comes, which its card's review line opens.
func TestAProjectViewShowsTheChangesOfItsBranch(t *testing.T) {
	root := t.TempDir()
	dir := worktreeSourceRepo(t, root, "app")
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	worktreeGit(t, dir, "switch", "-q", "feature")
	write("big.txt", "1\n2\n3\n4\n")
	worktreeGit(t, dir, "add", "-A")
	worktreeGit(t, dir, "commit", "-qm", "Add big")
	write("a.txt", "a\nb\n")
	worktreeGit(t, dir, "commit", "-qam", "Grow a")
	worktreeGit(t, dir, "switch", "-q", "master")
	write("m.txt", "m\n")
	worktreeGit(t, dir, "add", "-A")
	worktreeGit(t, dir, "commit", "-qm", "master moves on")
	worktreeGit(t, dir, "switch", "-q", "feature")
	write("a.txt", "a\nb\nc\n")
	write("new.txt", "n\n")
	split := strings.TrimSpace(gitOutput(t, dir, "merge-base", "master", "feature"))[:7]
	s, raw := ownerPages(t, worktreeProjects(t, root))
	inst, err := s.assistants.Create("claude")
	if err != nil {
		t.Fatal(err)
	}
	assistant.NewJobs(assistant.NewStore(s.cfg.StateDir)).Of(inst.ID).Save(assistant.Job{Terminal: "t-app", Project: "app", CoderID: "claude", DoneWhen: "x", State: assistant.JobSteering, CreatedAt: time.Now().UTC()})

	list := raw(http.MethodGet, assistantProjectsPath+"?assistant="+inst.ID, "", "").Body.String()
	for _, want := range []string{
		`title="Working copy since the split from master at ` + split + `" data-assistant-project-changes data-assistant-project-open="app" data-assistant-project-section="changes">`,
		`<span class="text-truncate"><span data-assistant-project-commits="2">2 commits</span> · <span data-assistant-project-files="3">3 files</span> · <span class="text-green" data-assistant-project-added="7">+7</span> <span class="text-red" data-assistant-project-removed="0">−0</span></span>`,
		`<span class="text-nowrap flex-shrink-0">· <span class="text-warning" data-assistant-project-changed="2">2 uncommitted</span></span>`,
	} {
		if !strings.Contains(list, want) {
			t.Fatalf("the card lacks %s:\n%s", want, list)
		}
	}
	rec := raw(http.MethodGet, assistantProjectViewPath+"?assistant="+inst.ID+"&project=app&section=changes", "", "")
	html := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("the view answered %d: %s", rec.Code, html)
	}
	pane := render.AssistantProjectView{Card: render.AssistantProjectCard{Owner: inst.ID, Name: "app"}}.PaneID()
	for _, want := range []string{
		`data-assistant-project-view-body="app" data-section="changes">`,
		`<section class="tab-pane active" id="` + pane + `-changes" role="tabpanel" aria-labelledby="` + pane + `-changes-tab" data-assistant-project-changes-section>`,
		`data-assistant-changes-commits>2</div>`,
		`data-assistant-changes-files>3</div>`,
		`data-assistant-changes-added>+7</div>`,
		`title="Working copy since the split from master at ` + split + `" data-assistant-changes-base>`,
		`data-assistant-changes-from>master</span>`,
		`data-assistant-changes-to>Working copy</span>`,
		`data-assistant-changes-split>since the split at <span class="font-monospace">` + split + `</span>`,
		`<div data-assistant-changes-list="files" data-version="`,
		`data-file-url="/projects/app/editor?view=compare">`,
		`<a class="btn btn-sm" data-file-link data-assistant-changed-open>`,
		`data-assistant-uncommitted-count>2</span>`,
		`data-assistant-changes-subject>Grow a</div>`,
		`data-assistant-changes-author>t</span> · <dc-time datetime="`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("the view lacks %s:\n%s", want, html)
		}
	}
	files, _, _ := changeList(t, html, render.ChangesFiles)
	uncommitted, _, _ := changeList(t, html, render.ChangesUncommitted)
	if got := strings.Join(rowsOf(files), ", "); got != "A big.txt +4 −0, M a.txt +2 −0, ? new.txt +1 −0" || len(uncommitted) != 2 || strings.Contains(html, `data-assistant-changed-file="`) || strings.Contains(html, "data-assistant-changed-more") || strings.Contains(html, "data-assistant-rest-wait") || strings.Index(html, "Grow a") > strings.Index(html, "Add big") {
		t.Fatalf("Changes is not the uncommitted files over one list of three files, the largest and the newest commit first: %s, %v\n%s", got, uncommitted, html)
	}
	for _, want := range []string{
		`data-assistant-project-switch="reviews">Reviews<span class="badge bg-secondary-lt" data-assistant-project-reviews-count>0</span>`,
		`<section class="tab-pane" id="` + pane + `-reviews" role="tabpanel" aria-labelledby="` + pane + `-reviews-tab" data-assistant-project-reviews="0" data-comments-url="/projects/app/editor/comments">`,
		`<div class="mb-3" data-assistant-project-comment>`,
		`data-assistant-project-threads-none>No comment.</div>`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("Reviews of a project without a comment lacks %s:\n%s", want, html)
		}
	}
	here, _, err := s.lineComments.Save("app", linecomment.Comment{Path: "a.txt", Line: 1, LineText: "a", Text: "here"}, linecomment.Writer{})
	if err != nil {
		t.Fatal(err)
	}
	list = raw(http.MethodGet, assistantProjectsPath+"?assistant="+inst.ID, "", "").Body.String()
	if want := `data-assistant-project-open="app" data-assistant-project-section="reviews" data-assistant-project-threads="1" data-assistant-project-unpublished="0">`; !strings.Contains(list, want) {
		t.Fatalf("the card without a forge lacks %s:\n%s", want, list)
	}
	html = raw(http.MethodGet, assistantProjectViewPath+"?assistant="+inst.ID+"&project=app&section=reviews", "", "").Body.String()
	for _, want := range []string{
		`data-assistant-project-switch="reviews"`,
		`data-assistant-project-reviews="1" data-comments-url="/projects/app/editor/comments">`,
		`<div class="card" data-line-thread="` + here.ID + `" data-line-thread-local data-line-thread-path="a.txt" data-line-thread-line="1" data-line-thread-mark="open">`,
		"data-line-thread-handoff=\"Line comment " + here.ID + " in project app on branch feature at a.txt:1.\n\"",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("the reviews of a project without a forge lack %s:\n%s", want, html)
		}
	}
	if strings.Contains(html, "data-assistant-project-unpublished-box") || strings.Contains(html, "data-thread-url") {
		t.Fatalf("a project without a forge offers a publish or the forge's thread route:\n%s", html)
	}

	same := worktreeSourceRepo(t, root, "same")
	worktreeGit(t, same, "switch", "-q", "feature")
	assistant.NewJobs(assistant.NewStore(s.cfg.StateDir)).Of(inst.ID).Save(assistant.Job{Terminal: "t-same", Project: "same", CoderID: "claude", DoneWhen: "x", State: assistant.JobSteering, CreatedAt: time.Now().UTC()})
	list = raw(http.MethodGet, assistantProjectsPath+"?assistant="+inst.ID, "", "").Body.String()
	html = raw(http.MethodGet, assistantProjectViewPath+"?assistant="+inst.ID+"&project=same&section=changes", "", "").Body.String()
	if !strings.Contains(list, `title="Working copy since master" data-assistant-project-changes data-assistant-project-open="same"`) || !strings.Contains(html, `title="Working copy since master" data-assistant-changes-base>`) || strings.Contains(html, "data-assistant-changes-split") || !strings.Contains(html, `data-assistant-changes-commits>0</div>`) || !strings.Contains(html, "data-assistant-changed-none>No file differs.</div>") || strings.Contains(html, "data-assistant-uncommitted") || strings.Contains(html, "data-assistant-changes-list") {
		t.Fatalf("a branch at its base's commit does not name the base:\n%s\n%s", list, html)
	}

	fresh := filepath.Join(root, "fresh")
	if err := os.MkdirAll(fresh, 0o755); err != nil {
		t.Fatal(err)
	}
	worktreeGit(t, fresh, "init", "-q")
	assistant.NewJobs(assistant.NewStore(s.cfg.StateDir)).Of(inst.ID).Save(assistant.Job{Terminal: "t-fresh", Project: "fresh", CoderID: "claude", DoneWhen: "x", State: assistant.JobSteering, CreatedAt: time.Now().UTC()})
	html = raw(http.MethodGet, assistantProjectViewPath+"?assistant="+inst.ID+"&project=fresh&section=changes", "", "").Body.String()
	if !strings.Contains(html, "data-assistant-changes-no-commit>") || strings.Contains(html, "data-assistant-changes-list") || strings.Contains(html, "data-assistant-changes-error") {
		t.Fatalf("a repository without a commit reads:\n%s", html)
	}
}

// The files of a list of Changes come whole for the page to list, the
// commits past the first ten stand behind a fold that waits for them and come
// once the view is pulled with them unfolded. A view asked with the version
// of a list the page holds comes without its files until they change, and
// more naming a list of files, which a released page asked for its rest,
// answers the same view.
func TestChangesCarryTheirFilesUntilThePageHoldsThem(t *testing.T) {
	root := t.TempDir()
	dir := worktreeSourceRepo(t, root, "many")
	worktreeGit(t, dir, "switch", "-q", "feature")
	for i := 1; i <= 12; i++ {
		name := fmt.Sprintf("f%02d.txt", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Repeat("x\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		worktreeGit(t, dir, "add", "-A")
		worktreeGit(t, dir, "commit", "-qm", "Add "+name)
	}
	s, raw := ownerPages(t, worktreeProjects(t, root))
	inst, err := s.assistants.Create("claude")
	if err != nil {
		t.Fatal(err)
	}
	assistant.NewJobs(assistant.NewStore(s.cfg.StateDir)).Of(inst.ID).Save(assistant.Job{Terminal: "t-many", Project: "many", CoderID: "claude", DoneWhen: "x", State: assistant.JobSteering, CreatedAt: time.Now().UTC()})
	view := func(more, have []string) string {
		t.Helper()
		query := url.Values{"assistant": {inst.ID}, "project": {"many"}, "section": {"changes"}, "more": more, "have": have}
		rec := raw(http.MethodGet, assistantProjectViewPath+"?"+query.Encode(), "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("the view answered %d: %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	folded := view(nil, nil)
	files, version, _ := changeList(t, folded, render.ChangesFiles)
	if len(files) != 12 || files[0].Path != "f12.txt" || files[11].Path != "f01.txt" || version == "" {
		t.Fatalf("the list does not carry its twelve files, the largest first: %s %v", version, rowsOf(files))
	}
	if !strings.Contains(folded, `data-assistant-changes-older><span data-fold-shut>Show 2 older commits</span><span data-fold-open>Show fewer commits</span></button>`) || strings.Count(folded, `data-assistant-changes-commit="`) != 10 || strings.Count(folded, "data-assistant-rest-wait") != 1 || strings.Contains(folded, "data-assistant-changed-more") {
		t.Fatalf("the folded view does not show the first ten commits:\n%s", folded)
	}
	asked := view([]string{render.ChangesFiles}, nil)
	if again, v, _ := changeList(t, asked, render.ChangesFiles); len(again) != 12 || v != version || strings.Count(asked, `data-assistant-changes-commit="`) != 10 {
		t.Fatalf("more=files does not answer the view: %s %v\n%s", v, rowsOf(again), asked)
	}
	unfolded := view([]string{render.ChangesCommits}, nil)
	if strings.Count(unfolded, `data-assistant-changes-commit="`) != 12 || strings.Contains(unfolded, "data-assistant-rest-wait") || strings.Count(unfolded, `<div class="collapse show" id="assistant-project-`) != 1 || strings.Count(unfolded, `aria-expanded="true"`) != 1 {
		t.Fatalf("the unfolded view does not render the rest of the commits open:\n%s", unfolded)
	}

	held := view(nil, []string{render.ChangesFiles + ":" + version})
	if again, v, ok := changeList(t, held, render.ChangesFiles); !ok || again != nil || v != version {
		t.Fatalf("a list the page holds comes again: %s %v", v, rowsOf(again))
	}
	if again, _, _ := changeList(t, view(nil, []string{render.ChangesFiles + ":0000"}), render.ChangesFiles); len(again) != 12 {
		t.Fatalf("a list the page holds in another version comes without its files")
	}
	if err := os.WriteFile(filepath.Join(dir, "f13.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	moved := view(nil, []string{render.ChangesFiles + ":" + version})
	if again, v, _ := changeList(t, moved, render.ChangesFiles); len(again) != 13 || v == version {
		t.Fatalf("a list that changed comes without its files: %s %v", v, rowsOf(again))
	}
}

// Changes shows on top what the working copy holds uncommitted against HEAD,
// over the pair's list, which holds the same file again: each file opening
// the commit view on its diff against HEAD and answering that diff, the list
// whole however long. A file the list does not show and a list Changes has
// not are refused, and once everything is committed the section is gone.
func TestChangesShowWhatIsUncommittedOnTop(t *testing.T) {
	root := t.TempDir()
	dir := worktreeSourceRepo(t, root, "app")
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	worktreeGit(t, dir, "switch", "-q", "feature")
	write("a.txt", "a\nb\n")
	write("b.txt", "b\n")
	write("gone.txt", "g\n")
	worktreeGit(t, dir, "add", "-A")
	worktreeGit(t, dir, "commit", "-qm", "Feature")
	write("a.txt", "a\nb\nc\n")
	write("new.txt", "n\n")
	write("staged.txt", "s\n")
	worktreeGit(t, dir, "add", "staged.txt")
	worktreeGit(t, dir, "rm", "-q", "gone.txt")
	s, raw := ownerPages(t, worktreeProjects(t, root))
	inst, err := s.assistants.Create("claude")
	if err != nil {
		t.Fatal(err)
	}
	assistant.NewJobs(assistant.NewStore(s.cfg.StateDir)).Of(inst.ID).Save(assistant.Job{Terminal: "t-app", Project: "app", CoderID: "claude", DoneWhen: "x", State: assistant.JobSteering, CreatedAt: time.Now().UTC()})
	view := func(more ...string) string {
		t.Helper()
		query := url.Values{"assistant": {inst.ID}, "project": {"app"}, "section": {"changes"}, "more": more}
		rec := raw(http.MethodGet, assistantProjectViewPath+"?"+query.Encode(), "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("the view answered %d: %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	html := view()
	top, pair, ok := strings.Cut(html, "data-assistant-changes-base>")
	if !ok || !strings.Contains(top, "data-assistant-uncommitted>") {
		t.Fatalf("Uncommitted does not stand over the pair:\n%s", html)
	}
	if !strings.Contains(top, `data-assistant-uncommitted-count>4</span>`) || !strings.Contains(top, `data-file-url="/projects/app/editor?view=commit">`) || strings.Contains(top, "view=compare") || !strings.Contains(top, `data-fold-prefix="assistant-diff-uncommitted-`) {
		t.Fatalf("Uncommitted does not open the commit view on its files:\n%s", top)
	}
	uncommitted, _, _ := changeList(t, html, render.ChangesUncommitted)
	if got := strings.Join(rowsOf(uncommitted), ", "); got != "M a.txt +1 −0, D gone.txt +0 −1, A staged.txt +1 −0, ? new.txt +1 −0" {
		t.Fatalf("Uncommitted lists %s", got)
	}
	files, _, _ := changeList(t, html, render.ChangesFiles)
	if !slices.Contains(rowsOf(files), "M a.txt +2 −0") || !slices.ContainsFunc(files, func(f git.RevisionChange) bool { return f.Path == "b.txt" }) || !strings.Contains(pair, `data-file-url="/projects/app/editor?view=compare">`) || strings.Contains(pair, "view=commit") || !strings.Contains(pair, `data-fold-prefix="assistant-diff-files-`) {
		t.Fatalf("the pair's list reads %v:\n%s", rowsOf(files), pair)
	}

	diff := func(list, path string) (int, projectDiff) {
		t.Helper()
		rec := raw(http.MethodGet, assistantProjectDiffPath+"?"+url.Values{"assistant": {inst.ID}, "project": {"app"}, "list": {list}, "path": {path}}.Encode(), "", "")
		var got projectDiff
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("%s answered %s", path, rec.Body.String())
			}
		}
		return rec.Code, got
	}
	for c, want := range map[[2]string]projectDiff{
		{render.ChangesUncommitted, "a.txt"}:      {Original: "a\nb\n", Content: "a\nb\nc\n"},
		{render.ChangesFiles, "a.txt"}:            {Original: "a\n", Content: "a\nb\nc\n"},
		{render.ChangesUncommitted, "new.txt"}:    {Content: "n\n"},
		{render.ChangesUncommitted, "staged.txt"}: {Content: "s\n"},
		{render.ChangesUncommitted, "gone.txt"}:   {Note: render.DiffNoteDeleted},
	} {
		if code, got := diff(c[0], c[1]); code != http.StatusOK || got != want {
			t.Fatalf("%s of %s answered %d %+v, want %+v", c[1], c[0], code, got, want)
		}
	}
	for what, c := range map[string][2]string{
		"a committed file":         {render.ChangesUncommitted, "b.txt"},
		"no list":                  {"", "a.txt"},
		"a list of no files":       {render.ChangesCommits, "a.txt"},
		"a list Changes never has": {"tree", "a.txt"},
	} {
		if code, _ := diff(c[0], c[1]); code != http.StatusNotFound {
			t.Fatalf("%s answered %d", what, code)
		}
	}

	for i := 1; i <= 12; i++ {
		write(fmt.Sprintf("u%02d.txt", i), strings.Repeat("u\n", i))
	}
	for _, more := range [][]string{nil, {render.ChangesUncommitted}} {
		html := view(more...)
		top, _, _ = strings.Cut(html, "data-assistant-changes-base>")
		uncommitted, _, _ := changeList(t, html, render.ChangesUncommitted)
		if !strings.Contains(top, `data-assistant-uncommitted-count>16</span>`) || len(uncommitted) != 16 || strings.Contains(top, "data-assistant-rest") {
			t.Fatalf("Uncommitted with more %v does not carry its sixteen files: %v\n%s", more, rowsOf(uncommitted), top)
		}
	}

	worktreeGit(t, dir, "add", "-A")
	worktreeGit(t, dir, "commit", "-qm", "All")
	if html := view(); strings.Contains(html, "data-assistant-uncommitted") || !strings.Contains(html, `data-assistant-changes-files>16</div>`) {
		t.Fatalf("a clean working copy shows Uncommitted:\n%s", html)
	}
}

// A changed file of Changes answers its diff, the base against the disk: a
// file the branch and the working copy changed, one untracked against
// nothing. A binary file, a deleted one, one with a side of more lines than
// the editor's diff limit and one with a side of more KiB answer the line it
// shows instead, naming the limit, the view listing what git tells. A
// limit of zero is off. A path the list does not hold, a project no job names
// and a project whose files the view does not list, one below the root of
// another repository, are refused.
func TestAChangedFileAnswersItsDiff(t *testing.T) {
	root := t.TempDir()
	dir := worktreeSourceRepo(t, root, "app")
	worktreeSourceRepo(t, root, "elsewhere")
	write := func(name, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	large := strings.Repeat("a line that fills the file\n", 8<<10/27+1)
	write("app/gone.txt", "g\n")
	write("app/large.txt", large)
	worktreeGit(t, dir, "add", "-A")
	worktreeGit(t, dir, "commit", "-qm", "more")
	worktreeGit(t, dir, "branch", "-f", "feature")
	worktreeGit(t, dir, "switch", "-q", "feature")
	write("app/a.txt", "a\nb\n")
	write("app/bin.dat", "x\x00y")
	write("app/many.txt", strings.Repeat("m\n", 100))
	worktreeGit(t, dir, "rm", "-q", "gone.txt")
	worktreeGit(t, dir, "add", "-A")
	worktreeGit(t, dir, "commit", "-qm", "Feature")
	write("app/a.txt", "a\nb\nc\n")
	write("app/new.txt", "n\n")
	write("app/large.txt", large+"one more\n")
	write("nested/n.txt", "n\n")
	if err := os.Symlink("/etc/hostname", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "-b", "master"}, {"config", "user.email", "t@example.com"}, {"config", "user.name", "t"}, {"config", "commit.gpgsign", "false"}, {"add", "nested/n.txt"}, {"commit", "-qm", "root"}} {
		worktreeGit(t, root, args...)
	}
	write("nested/n.txt", "n\nm\n")
	s, raw := ownerPages(t, worktreeProjects(t, root))
	s.settings.Set(editorDiffMaxLinesKey, "100")
	s.settings.Set(editorDiffMaxKiBKey, "8")
	inst, err := s.assistants.Create("claude")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"app", "nested"} {
		assistant.NewJobs(assistant.NewStore(s.cfg.StateDir)).Of(inst.ID).Save(assistant.Job{Terminal: "t-" + name, Project: name, CoderID: "claude", DoneWhen: "x", State: assistant.JobSteering, CreatedAt: time.Now().UTC()})
	}
	diff := func(project, path string) (int, projectDiff) {
		t.Helper()
		rec := raw(http.MethodGet, assistantProjectDiffPath+"?"+url.Values{"assistant": {inst.ID}, "project": {project}, "list": {render.ChangesFiles}, "path": {path}}.Encode(), "", "")
		var got projectDiff
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("%s answered %s", path, rec.Body.String())
			}
		}
		return rec.Code, got
	}
	for path, want := range map[string]projectDiff{
		"a.txt":     {Original: "a\n", Content: "a\nb\nc\n"},
		"new.txt":   {Content: "n\n"},
		"large.txt": {Note: "Larger than 8 KiB, not shown here."},
		"gone.txt":  {Note: render.DiffNoteDeleted},
		"bin.dat":   {Note: render.DiffNoteBinary},
		"many.txt":  {Note: "More than 100 lines, not shown here."},
		"link":      {Note: render.DiffNoteIrregular},
	} {
		if code, got := diff("app", path); code != http.StatusOK || got != want {
			t.Fatalf("%s answered %d %+v, want %+v", path, code, got, want)
		}
	}
	s.settings.Set(editorDiffMaxLinesKey, "0")
	s.settings.Set(editorDiffMaxKiBKey, "0")
	for path, want := range map[string]string{"many.txt": strings.Repeat("m\n", 100), "large.txt": large + "one more\n"} {
		if code, got := diff("app", path); code != http.StatusOK || got.Note != "" || got.Content != want {
			t.Fatalf("%s answered %d %q without a limit", path, code, got.Note)
		}
	}
	for what, c := range map[string][2]string{
		"a path the list does not show":      {"app", "nope.txt"},
		"a path no list holds":               {"app", "../elsewhere/a.txt"},
		"a project no job names":             {"elsewhere", "a.txt"},
		"a project below another repository": {"nested", "n.txt"},
	} {
		if code, _ := diff(c[0], c[1]); code != http.StatusNotFound {
			t.Fatalf("%s answered %d", what, code)
		}
	}
	html := raw(http.MethodGet, assistantProjectViewPath+"?assistant="+inst.ID+"&project=app&section=changes", "", "").Body.String()
	files, _, _ := changeList(t, html, render.ChangesFiles)
	for _, want := range []git.RevisionChange{{Path: "gone.txt", Status: "D", Removed: 1}, {Path: "bin.dat", Status: "A", Binary: true}} {
		if !slices.Contains(files, want) {
			t.Fatalf("the view lists %+v without %+v", files, want)
		}
	}
	if html := raw(http.MethodGet, assistantProjectViewPath+"?assistant="+inst.ID+"&project=nested&section=changes", "", "").Body.String(); strings.Contains(html, "data-assistant-changes-list") || !strings.Contains(html, "data-assistant-project-norepo") {
		t.Fatalf("the view of a project below another repository lists files:\n%s", html)
	}
}

// A side over the editor's diff limits shows the line naming the limit it
// hit, lines counted like the editor's countLines, a limit of zero off, a
// side larger than the editor reads at all over a limit of that size.
func TestTheDiffLimitsAreTheEditors(t *testing.T) {
	set := editorSettings{DiffMaxLines: 3, DiffMaxKiB: 1}
	for _, c := range []struct {
		set  editorSettings
		text string
		size int
		want string
	}{
		{set, "a\nb\nc", 0, ""},
		{set, "a\nb\nc\n", 0, render.DiffNoteLines(3)},
		{set, "", 1 << 10, ""},
		{set, "", 1<<10 + 1, render.DiffNoteBytes(1)},
		{editorSettings{}, strings.Repeat("a\n", 1000), 0, ""},
		{editorSettings{}, "", filesystem.MaxEditableBytes + 1, render.DiffNoteBytes(filesystem.MaxEditableBytes >> 10)},
	} {
		size := c.size
		if size == 0 {
			size = len(c.text)
		}
		if got := overDiffLimits(c.set, size, textLines([]byte(c.text))); got != c.want {
			t.Fatalf("%d bytes, %q under %+v answered %q, want %q", size, c.text, c.set, got, c.want)
		}
	}
}
