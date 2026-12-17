package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func strPtr(s string) *string { return &s }

func TestValidateTagNamesChecksBeforeCreate(t *testing.T) {
	r, _, stateDir := tagsRepo(t)
	if err := os.WriteFile(filepath.Join(stateDir, "project-tags.json"), []byte(`{"tags":{"o1":{"name":"Caf\u00e9","color":"red"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := r.ValidateTagNames([]string{" api ", "API", "CAF\u00c9"})
	if err != nil {
		t.Fatalf("valid names refused: %v", err)
	}
	if !slices.Equal(got, []string{"api", "CAF\u00c9"}) {
		t.Fatalf("validated %q", got)
	}

	many := make([]string, maxTags+1)
	for i := range many {
		many[i] = fmt.Sprintf("t%02d", i)
	}
	for _, bad := range [][]string{
		{""},
		{"   "},
		{"api", "bad name"},
		{"bell\x07"},
		{strings.Repeat("x", maxTagRunes+1)},
		many,
	} {
		if _, err := r.ValidateTagNames(bad); err == nil {
			t.Fatalf("ValidateTagNames accepted %q", bad)
		}
	}
}

func TestReplaceAndUpdateProjectTags(t *testing.T) {
	r, _, stateDir := tagsRepo(t)
	main := findProject(t, r, "main")
	feature := findProject(t, r, "feature")

	if _, err := r.ReplaceProjectTags(feature, []string{"api"}); err == nil || !strings.Contains(err.Error(), `"main"`) {
		t.Fatalf("worktree replace answered %v", err)
	}
	if _, err := r.UpdateProjectTags(feature, []string{"api"}, nil); err == nil || !strings.Contains(err.Error(), `"main"`) {
		t.Fatalf("worktree update answered %v", err)
	}

	got, err := r.ReplaceProjectTags(main, []string{"web", "api", "API"})
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	if !slices.Equal(tagNames(got), []string{"api", "web"}) {
		t.Fatalf("replaced tags = %v", got)
	}
	if got[0].Color != freshColors[0] || got[1].Color != freshColors[1] {
		t.Fatalf("colors = %q, %q; want %q, %q", got[0].Color, got[1].Color, freshColors[0], freshColors[1])
	}
	api := got[0]

	updated, err := r.UpdateProjectTags(main, []string{"ops", "API"}, []string{"WEB", "absent"})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if !slices.Equal(tagNames(updated), []string{"api", "ops"}) || updated[0] != api {
		t.Fatalf("updated tags = %v, want api (%+v) and ops", updated, api)
	}

	// Removing a tag from a project keeps the tag itself in the store.
	states, err := r.TagStates()
	if err != nil || len(states) != 3 {
		t.Fatalf("states = %+v, %v", states, err)
	}

	before := storedTags(t, stateDir)
	if _, err := r.UpdateProjectTags(main, []string{"good", "bad name"}, nil); err == nil {
		t.Fatal("invalid add was accepted")
	}
	if after := storedTags(t, stateDir); !reflect.DeepEqual(after, before) {
		t.Fatalf("refused update mutated store: %+v", after)
	}

	// Clear via ReplaceProjectTags(nil).
	cleared, err := r.ReplaceProjectTags(main, nil)
	if err != nil || len(cleared) != 0 {
		t.Fatalf("clear = %v, %v", cleared, err)
	}
}

func TestUpdateProjectTagsRespectsMaxTagsAtomically(t *testing.T) {
	r, _, stateDir := tagsRepo(t)
	main := findProject(t, r, "main")
	full := make([]string, maxTags)
	for i := range full {
		full[i] = fmt.Sprintf("t%02d", i)
	}
	if _, err := r.ReplaceProjectTags(main, full); err != nil {
		t.Fatal(err)
	}
	before := storedTags(t, stateDir)
	if _, err := r.UpdateProjectTags(main, []string{"overflow"}, nil); !errors.Is(err, errTooManyTags) {
		t.Fatalf("overflow answered %v", err)
	}
	if after := storedTags(t, stateDir); !reflect.DeepEqual(after, before) {
		t.Fatalf("overflow mutated store: %+v", after)
	}

	// Removing one while adding one stays at maxTags and succeeds.
	got, err := r.UpdateProjectTags(main, []string{"replacement"}, []string{"t00"})
	if err != nil || len(got) != maxTags {
		t.Fatalf("swap at cap = %d, %v", len(got), err)
	}
}

func TestCreateTagUsesNextHueAndRefusesDuplicates(t *testing.T) {
	r, _, _ := tagsRepo(t)
	first, err := r.CreateTag("api", "")
	if err != nil || first.Name != "api" || first.Color != freshColors[0] || first.ID == "" {
		t.Fatalf("first = %+v, %v", first, err)
	}
	second, err := r.CreateTag("web", "teal")
	if err != nil || second.Name != "web" || second.Color != "teal" {
		t.Fatalf("second = %+v, %v", second, err)
	}
	third, err := r.CreateTag("ops", "")
	if err != nil || third.Color != freshColors[1] {
		t.Fatalf("third = %+v, %v (want %q)", third, err, freshColors[1])
	}

	if _, err := r.CreateTag("API", ""); !errors.Is(err, ErrTagExists) {
		t.Fatalf("duplicate answered %v", err)
	}
	if _, err := r.CreateTag("bad name", ""); err == nil {
		t.Fatal("invalid name accepted")
	}
	if _, err := r.CreateTag("good", "neon"); err == nil {
		t.Fatal("invalid color accepted")
	}
	if _, err := r.CreateTag("  ", ""); err == nil {
		t.Fatal("empty name accepted")
	}
}

func TestEditTagRenamesRecolorsAndBlocksMerging(t *testing.T) {
	r, _, stateDir := tagsRepo(t)
	goTag, err := r.CreateTag("go", "blue")
	if err != nil {
		t.Fatal(err)
	}
	golang, err := r.CreateTag("golang", "orange")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReplaceProjectTags(findProject(t, r, "main"), []string{"go", "golang"}); err != nil {
		t.Fatal(err)
	}

	// Case only rename of the same tag works and keeps ID and color.
	before, after, changed, err := r.EditTag("go", strPtr("Go"), nil)
	if err != nil || !changed || before != goTag || after != (Tag{ID: goTag.ID, Name: "Go", Color: "blue"}) {
		t.Fatalf("recase = %+v -> %+v, %v, %v", before, after, changed, err)
	}

	// Recolor only, matched case insensitively.
	before, after, changed, err = r.EditTag("GO", nil, strPtr("teal"))
	if err != nil || !changed || before.Color != "blue" || after != (Tag{ID: goTag.ID, Name: "Go", Color: "teal"}) {
		t.Fatalf("recolor = %+v -> %+v, %v, %v", before, after, changed, err)
	}

	// No op edit reports changed=false.
	_, _, changed, err = r.EditTag("go", strPtr("Go"), strPtr("teal"))
	if err != nil || changed {
		t.Fatalf("noop = changed:%v err:%v", changed, err)
	}

	// Renaming onto another existing tag (in any case) MUST be refused and point to project-tag-merge.
	snap := storedTags(t, stateDir)
	for _, target := range []string{"go", "Go", "GO"} {
		_, _, _, err = r.EditTag("golang", strPtr(target), nil)
		if !errors.Is(err, ErrTagMergeRequired) || !strings.Contains(err.Error(), "project-tag-merge") {
			t.Fatalf("rename onto %q answered %v", target, err)
		}
	}
	if current := storedTags(t, stateDir); !reflect.DeepEqual(current, snap) {
		t.Fatalf("refused merge mutated store: %+v", current)
	}

	// Rename + recolor together works and preserves projects.
	before, after, changed, err = r.EditTag("golang", strPtr("gopher"), strPtr("pink"))
	if err != nil || !changed || before != golang || after != (Tag{ID: golang.ID, Name: "gopher", Color: "pink"}) {
		t.Fatalf("rename+recolor = %+v -> %+v, %v, %v", before, after, changed, err)
	}
	if got := findProject(t, r, "main").Tags; !slices.Equal(got, []Tag{{ID: goTag.ID, Name: "Go", Color: "teal"}, {ID: golang.ID, Name: "gopher", Color: "pink"}}) {
		t.Fatalf("main tags = %+v", got)
	}

	// Missing tag, empty flags, bad name, bad color.
	if _, _, _, err := r.EditTag("missing", strPtr("x"), nil); !errors.Is(err, ErrTagNotFound) {
		t.Fatalf("missing answered %v", err)
	}
	if _, _, _, err := r.EditTag("Go", nil, nil); err == nil {
		t.Fatal("empty edit accepted")
	}
	if _, _, _, err := r.EditTag("Go", strPtr("  "), nil); err == nil {
		t.Fatal("blank name accepted")
	}
	if _, _, _, err := r.EditTag("Go", strPtr("bad name"), nil); err == nil {
		t.Fatal("invalid name accepted")
	}
	if _, _, _, err := r.EditTag("Go", nil, strPtr("nope")); err == nil {
		t.Fatal("invalid color accepted")
	}
}

func TestFindAndDeleteTag(t *testing.T) {
	r, root, _ := tagsRepo(t)
	if err := os.MkdirAll(filepath.Join(root, "alpha"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CreateTag("api", "blue"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CreateTag("orphan", "teal"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReplaceProjectTags(findProject(t, r, "main"), []string{"api"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReplaceProjectTags(findProject(t, r, "alpha"), []string{"api"}); err != nil {
		t.Fatal(err)
	}

	found, err := r.FindTagState("API")
	if err != nil || found.Name != "api" || found.Color != "blue" || !slices.Equal(found.Projects, []string{"alpha", "main"}) {
		t.Fatalf("FindTagState = %+v, %v", found, err)
	}
	if _, err := r.FindTagState("missing"); !errors.Is(err, ErrTagNotFound) {
		t.Fatalf("FindTagState missing = %v", err)
	}

	deleted, err := r.DeleteTag("API")
	if err != nil || deleted.Name != "api" || deleted.Color != "blue" || !slices.Equal(deleted.Projects, []string{"alpha", "main"}) {
		t.Fatalf("DeleteTag = %+v, %v", deleted, err)
	}
	if got := findProject(t, r, "main").Tags; len(got) != 0 {
		t.Fatalf("main still carries deleted tag: %+v", got)
	}
	if got := findProject(t, r, "alpha").Tags; len(got) != 0 {
		t.Fatalf("alpha still carries deleted tag: %+v", got)
	}
	if _, err := r.DeleteTag("api"); !errors.Is(err, ErrTagNotFound) {
		t.Fatalf("second DeleteTag = %v", err)
	}

	orphanDeleted, err := r.DeleteTag("orphan")
	if err != nil || orphanDeleted.Name != "orphan" || len(orphanDeleted.Projects) != 0 {
		t.Fatalf("DeleteTag orphan = %+v, %v", orphanDeleted, err)
	}
}

func TestPlanAndMergeTags(t *testing.T) {
	r, root, stateDir := tagsRepo(t)
	if err := os.MkdirAll(filepath.Join(root, "alpha"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CreateTag("go", "blue"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CreateTag("golang", "orange"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CreateTag("gopher", "pink"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReplaceProjectTags(findProject(t, r, "main"), []string{"go", "golang"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReplaceProjectTags(findProject(t, r, "alpha"), []string{"gopher"}); err != nil {
		t.Fatal(err)
	}

	// Validation refusals mutate nothing.
	snap := storedTags(t, stateDir)
	if _, err := r.PlanTagMerge([]string{"go"}, "GO"); !errors.Is(err, ErrTagMergeSelf) {
		t.Fatalf("self merge answered %v", err)
	}
	if _, err := r.PlanTagMerge([]string{"missing"}, "go"); !errors.Is(err, ErrTagNotFound) {
		t.Fatalf("missing source answered %v", err)
	}
	if _, err := r.PlanTagMerge([]string{"golang"}, "missing"); !errors.Is(err, ErrTagNotFound) {
		t.Fatalf("missing target answered %v", err)
	}
	if _, err := r.PlanTagMerge(nil, "go"); err == nil {
		t.Fatal("empty sources accepted")
	}
	if _, err := r.PlanTagMerge([]string{"golang"}, "  "); err == nil {
		t.Fatal("empty target accepted")
	}

	// Plan deduplicates case-variant sources and mutates nothing.
	plan, err := r.PlanTagMerge([]string{"GOLANG", "golang", "gopher"}, "GO")
	if err != nil {
		t.Fatalf("PlanTagMerge: %v", err)
	}
	if len(plan.Sources) != 2 || plan.Sources[0].Name != "golang" || plan.Sources[1].Name != "gopher" ||
		plan.Into.Name != "go" || plan.Into.Color != "blue" || !slices.Equal(plan.Affected, []string{"alpha", "main"}) {
		t.Fatalf("plan = %+v", plan)
	}
	if after := storedTags(t, stateDir); !reflect.DeepEqual(after, snap) {
		t.Fatalf("PlanTagMerge mutated store: %+v", after)
	}

	// Merge atomically moves projects onto target once, keeps target name and color, drops sources.
	merged, err := r.MergeTags([]string{"GOLANG", "gopher"}, "GO")
	if err != nil {
		t.Fatalf("MergeTags: %v", err)
	}
	if merged.Into.Name != "go" || merged.Into.Color != "blue" || !slices.Equal(merged.Into.Projects, []string{"alpha", "main"}) ||
		!slices.Equal(merged.Affected, []string{"alpha", "main"}) {
		t.Fatalf("merged = %+v", merged)
	}
	states, err := r.TagStates()
	if err != nil || len(states) != 1 || states[0].Name != "go" || states[0].Color != "blue" {
		t.Fatalf("states after merge = %+v, %v", states, err)
	}
	if got := findProject(t, r, "main").Tags; len(got) != 1 || got[0].Name != "go" {
		t.Fatalf("main tags after merge = %+v", got)
	}
	if got := findProject(t, r, "alpha").Tags; len(got) != 1 || got[0].Name != "go" {
		t.Fatalf("alpha tags after merge = %+v", got)
	}
}
