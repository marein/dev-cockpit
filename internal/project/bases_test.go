package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A pick is kept by project and branch, a detached HEAD under "", read once
// for every project, and an empty base takes it away. It lives in the state
// directory, so a second store on the same directory, the next start, reads
// it, and a deleted project takes its picks along.
func TestBasesKeepAPickPerProjectAndBranch(t *testing.T) {
	state := t.TempDir()
	root := t.TempDir()
	repo := NewRepository(root, nil).UseBases(NewBases(state))
	app := Project{Name: "app", Path: filepath.Join(root, "app"), Root: root}
	if err := os.Mkdir(app.Path, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, pick := range [][2]string{{"feature", "develop"}, {"", "v1"}, {"other", "main"}} {
		if err := repo.PickBase(app, pick[0], pick[1]); err != nil {
			t.Fatalf("pick %v: %v", pick, err)
		}
	}
	if err := repo.PickBase(Project{Name: "blog"}, "feature", "origin/main"); err != nil {
		t.Fatal(err)
	}
	if err := repo.PickBase(app, "other", ""); err != nil {
		t.Fatal(err)
	}
	again := NewRepository(root, nil).UseBases(NewBases(state)).PickedBases()
	if fmt.Sprint(again) != "map[app:map[:v1 feature:develop] blog:map[feature:origin/main]]" {
		t.Fatalf("the picks after a new start: %v", again)
	}
	if err := repo.Remove(app); err != nil {
		t.Fatal(err)
	}
	if got := repo.PickedBases(); fmt.Sprint(got) != "map[blog:map[feature:origin/main]]" {
		t.Fatalf("a deleted project's picks stay: %v", got)
	}
	if err := repo.PickBase(Project{Name: "blog"}, "feature", ""); err != nil || len(repo.PickedBases()) != 0 {
		t.Fatalf("the last pick taken away leaves no project: %v %v", err, repo.PickedBases())
	}
}

// A base longer than a name of git is refused and stored nowhere, and a
// project keeps the picks of at most maxBasePicks branches, the oldest going
// first.
func TestBasesAreBounded(t *testing.T) {
	bases := NewBases(t.TempDir())
	if err := bases.set("app", "feature", strings.Repeat("a", maxBaseBytes+1)); !errors.Is(err, ErrBaseTooLong) {
		t.Fatalf("a pasted text as a base: %v", err)
	}
	if got := bases.all(); len(got) != 0 {
		t.Fatalf("the refused base was stored: %v", got)
	}
	for i := 0; i <= maxBasePicks; i++ {
		if err := bases.set("app", fmt.Sprintf("b%03d", i), "main"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	got := bases.all()["app"]
	if _, kept := got["b000"]; kept || len(got) != maxBasePicks || got[fmt.Sprintf("b%03d", maxBasePicks)] != "main" {
		t.Fatalf("%d picks, the oldest kept %v", len(got), kept)
	}
}

// Without a store no branch has a pick and none can be set.
func TestARepositoryWithoutBasesPicksNothing(t *testing.T) {
	repo := NewRepository(t.TempDir(), nil)
	if repo.PickBase(Project{Name: "app"}, "feature", "main") == nil || repo.PickedBases() != nil {
		t.Fatal("a repository without a store took a pick")
	}
}
