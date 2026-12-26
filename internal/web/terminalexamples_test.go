package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
	coderclaude "github.com/marein/dev-cockpit/internal/coder/claude"
	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/recent"
	"github.com/marein/dev-cockpit/internal/tmux"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// keepingTmux puts a tmux stand-in on the PATH that keeps the sessions it is
// asked for and lists them, one directory per session with a file per option.
const keepingTmux = `#!/bin/sh
case "$1" in
new-session)
  name=$4; mkdir -p "$KEPT/$name"; for last; do :; done
  echo "$last" > "$KEPT/$name/command"; echo x >> "$KEPT/started" ;;
set-option) [ -d "$KEPT/$3" ] && printf %s "$5" > "$KEPT/$3/$4" ;;
list-panes)
  cd "$KEPT" || exit 0
  for d in */; do
    [ -d "$d" ] || continue
    printf '%s\t1\t1700000000\t0\t0' "${d%/}"
    for o in shell_name shell_dir coder coder_name coder_dir tab_pos tab_group tab_gpos tab_gname tab_gcol coder_at coder_ids; do
      printf '\t%s' "$(cat "$d@dc_$o" 2>/dev/null)"
    done
    echo
  done ;;
esac
exit 0
`

type terminalPages struct {
	s    *Server
	root string
	kept string
	get  func(path string) string
	post func(path string, form url.Values) *httptest.ResponseRecorder
}

func terminalExamplePages(t *testing.T, withCoder bool) terminalPages {
	t.Helper()
	bin, kept, root := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(keepingTmux), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KEPT", kept)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	projects := project.NewRepository(root, nil)
	s, raw := ownerPages(t, projects)
	s.terminalRecent = recent.New(filepath.Join(t.TempDir(), "recent.json"))
	if withCoder {
		s.coders = []*coder.Manager{coder.NewManager(config.Config{}, tmux.New(), coderclaude.New(t.TempDir(), "", nil, nil), projects)}
	}
	return terminalPages{
		s: s, root: root, kept: kept,
		get: func(path string) string { return raw(http.MethodGet, path, "", "").Body.String() },
		post: func(path string, form url.Values) *httptest.ResponseRecorder {
			return raw(http.MethodPost, path, "application/x-www-form-urlencoded", form.Encode())
		},
	}
}

func (p terminalPages) started(t *testing.T) int {
	t.Helper()
	data, _ := os.ReadFile(filepath.Join(p.kept, "started"))
	return strings.Count(string(data), "x")
}

func (p terminalPages) command(t *testing.T, id string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(p.kept, id, "command"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestTheEmptyTerminalsOfferTheExamplesWithoutAProject(t *testing.T) {
	p := terminalExamplePages(t, true)
	page := p.get("/terminals")
	work := page[strings.LastIndex(page, "data-terminals-empty"):]
	for name, body := range map[string]string{"page": work, "sheet": p.get("/ctx/terminals?path=/terminals"), "strip": p.get("/terminal-tabs?path=/terminals")} {
		for _, part := range []string{`href="/terminals/new?example=confetti"`, `name="example" value="crash"`, `name="csrf_token"`, `href="/coders/new"`, `href="/shells/new"`} {
			if !strings.Contains(body, part) {
				t.Errorf("the %s misses %s", name, part)
			}
		}
		if strings.Count(body, "Creates the project party-page.") != 2 {
			t.Errorf("the %s does not say what the examples create", name)
		}
	}
	for _, modal := range []string{"", "&modal=1"} {
		choice := p.get("/terminals/new?example=confetti" + modal)
		if !strings.Contains(choice, html.EscapeString(assistant.TerminalExampleTask("confetti"))) || !strings.Contains(choice, "Creates the project party-page.") || strings.Count(choice, `data-coder-pick="claude"`) != 1 {
			t.Errorf("the choice%s is %s", modal, choice)
		}
	}
	for _, other := range []string{"/terminals/new", "/terminals/new?example=crash", "/terminals/new?example=../x"} {
		if body := p.get(other); !strings.Contains(body, "data-terminals-empty") || strings.Contains(body, "data-coder-choice") {
			t.Errorf("%s is not the area", other)
		}
	}
	if left, err := os.ReadDir(p.root); err != nil || len(left) != 0 || p.started(t) != 0 {
		t.Errorf("a look made %v %v and started %d", left, err, p.started(t))
	}
}

func TestAddConfettiStartsOneCoderWithTheTask(t *testing.T) {
	p := terminalExamplePages(t, true)
	form := url.Values{"example": {"confetti"}, "coder": {"claude"}}
	first := p.post("/terminals/new?modal=1", form)
	at := regexp.MustCompile(`"location":"/coders/([^"]+)"`).FindStringSubmatch(first.Body.String())
	if first.Code != http.StatusOK || at == nil {
		t.Fatalf("the pick answered %d %s", first.Code, first.Body.String())
	}
	command := p.command(t, at[1])
	if !strings.Contains(command, filepath.Join(p.root, "party-page")) || !strings.Contains(command, "throws confetti over the whole screen") {
		t.Errorf("the coder runs %s", command)
	}
	if again := p.post("/terminals/new", form); again.Code != http.StatusSeeOther || again.Header().Get("Location") != "/coders/"+at[1] || p.started(t) != 1 {
		t.Errorf("a second pick answered %d %s, %d started", again.Code, again.Header().Get("Location"), p.started(t))
	}
	for path, body := range map[string]string{"sheet": p.get("/ctx/terminals?path=/projects"), "strip": p.get("/terminal-tabs?path=/projects")} {
		if strings.Contains(body, "data-example") || strings.Contains(body, "data-terminals-empty") {
			t.Errorf("the %s offers the examples beside a terminal", path)
		}
	}
	if err := os.RemoveAll(filepath.Join(p.kept, at[1])); err != nil {
		t.Fatal(err)
	}
	if next := p.post("/terminals/new", form); next.Code != http.StatusSeeOther || next.Header().Get("Location") == "/coders/"+at[1] || p.started(t) != 2 {
		t.Errorf("after the first one ended a pick answered %d %s", next.Code, next.Header().Get("Location"))
	}
	if entries, err := os.ReadDir(p.root); err != nil || len(entries) != 1 {
		t.Errorf("the root holds %v %v", entries, err)
	}
}

func TestCrashThePartyStartsOneShellInTheProject(t *testing.T) {
	p := terminalExamplePages(t, false)
	if page := p.get("/terminals"); strings.Contains(page, "Add confetti") || !strings.Contains(page, "Crash the party") {
		t.Error("without a coder the page offers the wrong examples")
	}
	if body := p.get("/terminals/new?example=confetti"); strings.Contains(body, "data-coder-choice") {
		t.Error("without a coder there is a choice")
	}
	if answer := p.post("/terminals/new", url.Values{"example": {"confetti"}}); answer.Code != http.StatusBadRequest || !strings.Contains(answer.Body.String(), "No coder is installed.") {
		t.Errorf("without a coder a pick answered %d", answer.Code)
	}
	foreign := filepath.Join(p.root, "party-page")
	if err := os.Mkdir(foreign, 0o755); err != nil {
		t.Fatal(err)
	}
	taken := "The name party-page is already taken."
	if page := p.get("/terminals"); !strings.Contains(page, taken) || strings.Contains(page, "Creates the project") {
		t.Error("the page does not say that the name is taken")
	}
	if answer := p.post("/terminals/new", url.Values{"example": {"crash"}}); answer.Code != http.StatusBadRequest || !strings.Contains(answer.Body.String(), taken) || p.started(t) != 0 {
		t.Errorf("a taken name answered %d, %d started", answer.Code, p.started(t))
	}
	if left, err := os.ReadDir(foreign); err != nil || len(left) != 0 {
		t.Errorf("the other directory holds %v %v", left, err)
	}
	if err := os.Remove(foreign); err != nil {
		t.Fatal(err)
	}
	answer := p.post("/terminals/new", url.Values{"example": {"crash"}})
	id, ok := strings.CutPrefix(answer.Header().Get("Location"), "/shells/")
	if answer.Code != http.StatusSeeOther || !ok {
		t.Fatalf("the tap answered %d %s", answer.Code, answer.Body.String())
	}
	if command := strings.TrimSpace(p.command(t, id)); command != crashCommand("") {
		t.Errorf("the shell runs %s", command)
	}
	if again := p.post("/terminals/new", url.Values{"example": {"crash"}}); again.Header().Get("Location") != "/shells/"+id || p.started(t) != 1 {
		t.Errorf("a second tap answered %s, %d started", again.Header().Get("Location"), p.started(t))
	}
	if err := os.RemoveAll(filepath.Join(p.kept, id)); err != nil {
		t.Fatal(err)
	}
	p.s.shells.Invalidate()
	if page := p.get("/terminals"); !strings.Contains(page, "Uses the project party-page.") {
		t.Error("the page does not say that it uses the project")
	}
}

func TestTheCrashShowsItsLineRunsItAndKeepsTheHost(t *testing.T) {
	bin := t.TempDir()
	for name, script := range map[string]string{
		"docker": "#!/bin/sh\n[ \"$2\" != ps ] || { echo page; exit; }\necho \"$DOCKER_HOST runs $*\"\n",
		"bash":   "#!/bin/sh\necho \"$DOCKER_HOST stays\"\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DOCKER_HOST", "")
	for _, host := range []string{"", "unix:///a dir/s.sock"} {
		want := crashLine + "\n" +
			host + " runs compose --progress plain up -d --wait\n" +
			host + " runs run --rm -it --network container:page httpd:2-alpine ab -n 10000 -c 100 http://127.0.0.1/\n" +
			host + " stays\n"
		if out, err := exec.Command("/bin/sh", "-c", crashCommand(host)).CombinedOutput(); err != nil || string(out) != want {
			t.Errorf("with the host %q the shell says %q, %v", host, out, err)
		}
	}
}

func TestAnExampleThatCannotStartSaysWhyOnItsPage(t *testing.T) {
	p := terminalExamplePages(t, true)
	if _, err := p.s.exampleProject(t.Context()); err != nil {
		t.Fatal(err)
	}
	p.s.deletes.start(project.PartyPage, filepath.Join(p.root, project.PartyPage))
	for example, mark := range map[string]string{"confetti": "data-coder-choice", "crash": "data-terminals-empty", "nope": "data-terminals-empty"} {
		want := "being deleted"
		if example == "nope" {
			want = "Unknown example."
		}
		form := url.Values{"example": {example}}
		if page := p.post("/terminals/new", form); page.Code != http.StatusBadRequest || !strings.Contains(page.Body.String(), want) || !strings.Contains(page.Body.String(), mark) {
			t.Errorf("%s answered %d without its page", example, page.Code)
		}
		if dialog := p.post("/terminals/new?modal=1", form); dialog.Code != http.StatusBadRequest || !strings.Contains(dialog.Body.String(), `{"error":`) {
			t.Errorf("%s answered the dialog %d %s", example, dialog.Code, dialog.Body.String())
		}
	}
	if p.started(t) != 0 {
		t.Error("a refused example started something")
	}
}

func TestAGuestSeesNoTerminalExample(t *testing.T) {
	f := newGuestFixture(t)
	page := render.Page{Access: render.Access{Guest: true, Base: "/share/x"}, TerminalExamples: []render.Example{{Name: "Some example", URL: terminalNewPath}}}
	rec := httptest.NewRecorder()
	if err := render.HTMLTemplate(func(p string) string { return p }, "test", "test", nil, nil).ExecuteTemplate(rec, "terminals_empty.gohtml", page); err != nil {
		t.Fatal(err)
	}
	if body := rec.Body.String(); strings.Contains(body, "data-example") || strings.Contains(body, "data-terminals-empty") {
		t.Errorf("a guest's empty page is %s", body)
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if !neverForGuest(terminalNewPath) || guestMayRead(method, terminalNewPath) {
			t.Errorf("a link reaches %s %s", method, terminalNewPath)
		}
		if rec := f.do(method, sharePathPrefix+f.token+terminalNewPath, "example=crash", nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s under a link answered %d", method, rec.Code)
		}
	}
}
