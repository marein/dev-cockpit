package project

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func treeOf(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			out = append(out, rel)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, " ")
}

func asItIs(string) error { return nil }

func TestThePartyPageIsAComposeFileAndOnePage(t *testing.T) {
	r := NewRepository(t.TempDir(), nil)
	entries, err := exampleFiles.ReadDir("examples")
	if err != nil || len(entries) != 1 || entries[0].Name() != "party-page" {
		t.Fatalf("the examples are %v %v", entries, err)
	}
	p, _, err := r.ExampleProject(neverBegan, asItIs)
	if err != nil {
		t.Fatal(err)
	}
	dir := p.Path
	if got := treeOf(t, dir); got != "compose.yaml public/index.html" {
		t.Errorf("it made %s with %q", dir, got)
	}
	compose, err := os.ReadFile(filepath.Join(dir, "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"image: nginx:1-alpine\n", "stop_signal: SIGTERM", `- "0:80"`, "- ./public:/usr/share/nginx/html"} {
		if !strings.Contains(string(compose), part) {
			t.Errorf("the compose file misses %q", part)
		}
	}
	page, err := os.ReadFile(filepath.Join(dir, "public", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"http:", "https:", "//cdn", "<link", " src=", "@import", "url(http"} {
		if strings.Contains(string(page), part) {
			t.Errorf("the page reaches outside with %q", part)
		}
	}
	info, err := os.Stat(filepath.Join(dir, "public", "index.html"))
	if err != nil || info.Mode().Perm()&0o600 != 0o600 {
		t.Errorf("nobody can edit the page: %v %v", info.Mode(), err)
	}
}

func TestANameTakenWhileAnExampleIsMadeStaysAsItIs(t *testing.T) {
	root := t.TempDir()
	files := fstest.MapFS{"first": {Data: []byte("1")}}
	for name, take := range map[string]func(dir string) error{
		"empty": func(dir string) error { return os.Mkdir(dir, 0o700) },
		"full": func(dir string) error {
			return os.MkdirAll(filepath.Join(dir, "somebody"), 0o755)
		},
	} {
		dir := filepath.Join(root, name)
		if err := placeDirectory(root, name, files, func(string) error { return take(dir) }); !errors.Is(err, ErrExists) {
			t.Errorf("%s answered %v, want ErrExists", name, err)
		}
		if got := treeOf(t, dir); got != "" {
			t.Errorf("%s was filled with %q", name, got)
		}
	}
	if info, err := os.Stat(filepath.Join(root, "empty")); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the empty directory was replaced: %v %v", info.Mode(), err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 2 {
		t.Errorf("the root holds %v %v", entries, err)
	}
}

type brokenFS struct{ fstest.MapFS }

func (b brokenFS) Open(name string) (fs.File, error) {
	if name == "second" {
		return nil, errors.New("disk gone")
	}
	return b.MapFS.Open(name)
}

func TestAFailureHalfWayLeavesNothing(t *testing.T) {
	root := t.TempDir()
	files := fstest.MapFS{"first": {Data: []byte("1")}, "second": {Data: []byte("2")}}
	copying := placeDirectory(root, "half", brokenFS{files}, asItIs)
	finishing := placeDirectory(root, "half", files, func(dir string) error {
		if got := treeOf(t, dir); got != "first second" {
			t.Errorf("finish got %q", got)
		}
		return errors.New("disk gone")
	})
	for _, err := range []error{copying, finishing} {
		if err == nil || !strings.Contains(err.Error(), "disk gone") {
			t.Errorf("placeDirectory = %v, want the failure", err)
		}
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("the failure left %v %v", entries, err)
	}
}

func neverBegan(string) bool { return false }

func TestExampleProjectReusesTheOneThereIs(t *testing.T) {
	r := NewRepository(t.TempDir(), nil)
	if there, err := r.HasExample(neverBegan); there || err != nil {
		t.Fatalf("without a project it answered %v %v", there, err)
	}
	first, made, err := r.ExampleProject(neverBegan, asItIs)
	if err != nil || !made || first.Name != "party-page" {
		t.Fatalf("the first call answered %+v %v %v", first, made, err)
	}
	if err := os.Remove(filepath.Join(first.Path, "public", "index.html")); err != nil {
		t.Fatal(err)
	}
	refuse := func(string) error { return errors.New("made again") }
	if again, made, err := r.ExampleProject(neverBegan, refuse); err != nil || made || again.Path != first.Path {
		t.Errorf("a changed page answered %+v %v %v", again, made, err)
	}
	writeTestFile(t, filepath.Join(first.Path, "compose.yaml"), "services: {}")
	began := func(dir string) bool { return dir == first.Path }
	if again, made, err := r.ExampleProject(began, refuse); err != nil || made || again.Path != first.Path || treeOf(t, first.Path) != "compose.yaml" {
		t.Errorf("a changed compose file answered %+v %v %v", again, made, err)
	}
}

func TestATakenNameIsRefusedAndStaysAsItIs(t *testing.T) {
	elsewhere, _, err := NewRepository(t.TempDir(), nil).ExampleProject(neverBegan, asItIs)
	if err != nil {
		t.Fatal(err)
	}
	for what, take := range map[string]func(at string) error{
		"project":         func(at string) error { writeTestFile(t, filepath.Join(at, "compose.yaml"), "services: {}"); return nil },
		"empty directory": func(at string) error { return os.Mkdir(at, 0o755) },
		"file":            func(at string) error { return os.WriteFile(at, []byte("kept"), 0o644) },
		"link":            func(at string) error { return os.Symlink(elsewhere.Path, at) },
	} {
		root := t.TempDir()
		r := NewRepository(root, nil)
		if err := take(filepath.Join(root, "party-page")); err != nil {
			t.Fatal(err)
		}
		before := treeOf(t, root)
		_, note := r.HasExample(neverBegan)
		_, made, tap := r.ExampleProject(neverBegan, asItIs)
		if !errors.Is(note, ErrExampleTaken) || !errors.Is(tap, ErrExampleTaken) || made {
			t.Errorf("a %s answered %v, then %v %v", what, note, made, tap)
		}
		entries, err := os.ReadDir(root)
		if after := treeOf(t, root); after != before || err != nil || len(entries) != 1 {
			t.Errorf("a %s moved the root from %q to %q, %v %v", what, before, after, entries, err)
		}
	}
}

func TestExampleProjectMadeTwiceAtOnceIsOne(t *testing.T) {
	r := NewRepository(t.TempDir(), nil)
	other, otherMade := Project{}, false
	p, made, err := r.ExampleProject(neverBegan, func(string) (err error) {
		other, otherMade, err = r.ExampleProject(neverBegan, asItIs)
		return err
	})
	if err != nil || made || !otherMade || p.Path != other.Path {
		t.Fatalf("the slower call answered %+v %v %v beside %+v %v", p, made, err, other, otherMade)
	}
	if projects := listByName(t, r); len(projects) != 1 {
		t.Errorf("the root holds %d projects", len(projects))
	}
}
