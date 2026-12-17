package project

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/marein/dev-cockpit/internal/statefile"
)

const maxRawTagInputs = maxTags * 4

var (
	ErrTagNotFound       = errors.New("tag not found")
	ErrTagExists         = errors.New("tag already exists")
	ErrTagMergeRequired  = errors.New("tag merge required")
	ErrTagMergeSelf      = errors.New("tag merge self")
	errTagNameRequired   = errors.New("A tag needs a name.")
	errTagEditEmpty      = errors.New("Give a new name, a new color, or both.")
	errTagMergeSourceReq = errors.New("Name at least one source tag to merge.")
	errTagMergeTargetReq = errors.New("Name the target tag to merge into.")
)

type TagMergeResult struct {
	Sources  []TagState
	Into     TagState
	Affected []string
}

type tagOpError struct {
	kind error
	msg  string
}

func (e tagOpError) Error() string { return e.msg }
func (e tagOpError) Unwrap() error { return e.kind }

// ValidateTagNames checks a list of tag names against the current tag store
// before a caller creates anything on disk. Existing tags match case
// insensitively without rechecking old spellings, new names follow
// checkTagName, and distinct names cannot exceed maxTags.
func (r *Repository) ValidateTagNames(raw []string) ([]string, error) {
	if r.tags == nil {
		return nil, errTagsUnsaved
	}
	names, err := cleanTagNames(raw, maxTags)
	if err != nil {
		return nil, err
	}
	return r.tags.validateNames(names)
}

// ReplaceProjectTags sets a main project's tags by name, creating unknown tags
// with the next free color and reusing existing tags case insensitively.
func (r *Repository) ReplaceProjectTags(p Project, raw []string) ([]Tag, error) {
	if err := TagsRefused(p); err != nil {
		return nil, err
	}
	if r.tags == nil {
		return nil, errTagsUnsaved
	}
	names, err := cleanTagNames(raw, maxTags)
	if err != nil {
		return nil, err
	}
	return r.tags.replaceNames(p.Name, names)
}

// UpdateProjectTags removes matching tags from a main project and adds or
// creates the given tags in one atomic write, leaving all other tags intact.
func (r *Repository) UpdateProjectTags(p Project, rawAdd, rawRemove []string) ([]Tag, error) {
	if err := TagsRefused(p); err != nil {
		return nil, err
	}
	if r.tags == nil {
		return nil, errTagsUnsaved
	}
	add, err := cleanTagNames(rawAdd, maxTags)
	if err != nil {
		return nil, err
	}
	remove, err := cleanTagNames(rawRemove, maxRawTagInputs)
	if err != nil {
		return nil, err
	}
	return r.tags.updateNames(p.Name, add, remove)
}

// CreateTag creates a standalone tag with an optional palette color, taking
// the next free hue when color is empty, and refuses duplicates in any case.
func (r *Repository) CreateTag(rawName, rawColor string) (Tag, error) {
	if r.tags == nil {
		return Tag{}, errTagsUnsaved
	}
	name := strings.TrimSpace(rawName)
	if name == "" {
		return Tag{}, errTagNameRequired
	}
	if err := checkTagName(name); err != nil {
		return Tag{}, err
	}
	color := strings.TrimSpace(rawColor)
	if color != "" {
		if err := checkColor(color); err != nil {
			return Tag{}, err
		}
	}
	return r.tags.create(name, color)
}

// EditTag renames or recolors an existing tag matched case insensitively.
// Case only renames of the same tag are allowed, while renaming onto another
// existing tag is refused with ErrTagMergeRequired so edits never merge.
func (r *Repository) EditTag(rawTarget string, rawName, rawColor *string) (Tag, Tag, bool, error) {
	if r.tags == nil {
		return Tag{}, Tag{}, false, errTagsUnsaved
	}
	target := strings.TrimSpace(rawTarget)
	if target == "" {
		return Tag{}, Tag{}, false, errTagNameRequired
	}
	if rawName == nil && rawColor == nil {
		return Tag{}, Tag{}, false, errTagEditEmpty
	}
	var namePtr, colorPtr *string
	if rawName != nil {
		name := strings.TrimSpace(*rawName)
		if name == "" {
			return Tag{}, Tag{}, false, errTagNameRequired
		}
		namePtr = &name
	}
	if rawColor != nil {
		color := strings.TrimSpace(*rawColor)
		if err := checkColor(color); err != nil {
			return Tag{}, Tag{}, false, err
		}
		colorPtr = &color
	}
	return r.tags.edit(target, namePtr, colorPtr)
}

func (r *Repository) FindTagState(rawName string) (TagState, error) {
	if r.tags == nil {
		return TagState{}, errTagsUnread
	}
	name := strings.TrimSpace(rawName)
	if name == "" {
		return TagState{}, errTagNameRequired
	}
	states, err := r.TagStates()
	if err != nil {
		return TagState{}, err
	}
	key := tagKey(name)
	for _, state := range states {
		if tagKey(state.Name) == key {
			return state, nil
		}
	}
	return TagState{}, tagOpError{kind: ErrTagNotFound, msg: fmt.Sprintf("No tag named %s exists.", quoted(name))}
}

func (r *Repository) DeleteTag(rawName string) (TagState, error) {
	if r.tags == nil {
		return TagState{}, errTagsUnsaved
	}
	name := strings.TrimSpace(rawName)
	if name == "" {
		return TagState{}, errTagNameRequired
	}
	mains := r.mainProjectNames()
	return r.tags.deleteByName(name, mains)
}

func (r *Repository) PlanTagMerge(rawSources []string, rawInto string) (TagMergeResult, error) {
	if r.tags == nil {
		return TagMergeResult{}, errTagsUnread
	}
	sources, into, err := cleanMergeArgs(rawSources, rawInto)
	if err != nil {
		return TagMergeResult{}, err
	}
	mains := r.mainProjectNames()
	return r.tags.planMerge(sources, into, mains)
}

func (r *Repository) MergeTags(rawSources []string, rawInto string) (TagMergeResult, error) {
	if r.tags == nil {
		return TagMergeResult{}, errTagsUnsaved
	}
	sources, into, err := cleanMergeArgs(rawSources, rawInto)
	if err != nil {
		return TagMergeResult{}, err
	}
	mains := r.mainProjectNames()
	return r.tags.mergeByName(sources, into, mains)
}

func (r *Repository) mainProjectNames() map[string]bool {
	mains := map[string]bool{}
	for _, p := range r.List() {
		if !p.GitWorktree {
			mains[p.Name] = true
		}
	}
	return mains
}

func cleanMergeArgs(rawSources []string, rawInto string) ([]string, string, error) {
	if len(rawSources) == 0 {
		return nil, "", errTagMergeSourceReq
	}
	sources, err := cleanTagNames(rawSources, maxTags)
	if err != nil {
		return nil, "", err
	}
	if len(sources) == 0 {
		return nil, "", errTagMergeSourceReq
	}
	into := strings.TrimSpace(rawInto)
	if into == "" {
		return nil, "", errTagMergeTargetReq
	}
	return sources, into, nil
}

func cleanTagNames(raw []string, limit int) ([]string, error) {
	if len(raw) > maxRawTagInputs {
		return nil, errTooManyTags
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, value := range raw {
		name := strings.TrimSpace(value)
		if name == "" {
			return nil, errTagNameRequired
		}
		key := tagKey(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, name)
	}
	if len(out) > limit {
		return nil, errTooManyTags
	}
	return out, nil
}

func (t *Tags) validateNames(names []string) ([]string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, err := t.read()
	if err != nil {
		return nil, err
	}
	named := f.byKey()
	for _, name := range names {
		if _, ok := named[tagKey(name)]; !ok {
			if err := checkTagName(name); err != nil {
				return nil, err
			}
		}
	}
	return names, nil
}

func (t *Tags) replaceNames(project string, names []string) ([]Tag, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, err := t.read()
	if err != nil {
		return nil, err
	}
	named := f.byKey()
	ids := make([]string, 0, len(names))
	for _, name := range names {
		key := tagKey(name)
		id, ok := named[key]
		if !ok {
			if err := checkTagName(name); err != nil {
				return nil, err
			}
			id = statefile.NewID()
			f.Tags[id] = tagEntry{Name: name}
			named[key] = id
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) > maxTags {
		return nil, errTooManyTags
	}
	delete(f.Projects, project)
	if len(ids) > 0 {
		f.Projects[project] = ids
	}
	f.settle()
	if err := t.write(f); err != nil {
		return nil, err
	}
	return f.projectTags(project), nil
}

func (t *Tags) updateNames(project string, add, remove []string) ([]Tag, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, err := t.read()
	if err != nil {
		return nil, err
	}
	drop := map[string]bool{}
	for _, name := range remove {
		drop[tagKey(name)] = true
	}
	ids := make([]string, 0, len(f.Projects[project])+len(add))
	for _, id := range f.Projects[project] {
		if !drop[tagKey(f.Tags[id].Name)] {
			ids = append(ids, id)
		}
	}
	named := f.byKey()
	for _, name := range add {
		key := tagKey(name)
		id, ok := named[key]
		if !ok {
			if err := checkTagName(name); err != nil {
				return nil, err
			}
			id = statefile.NewID()
			f.Tags[id] = tagEntry{Name: name}
			named[key] = id
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) > maxTags {
		return nil, errTooManyTags
	}
	delete(f.Projects, project)
	if len(ids) > 0 {
		f.Projects[project] = ids
	}
	f.settle()
	if err := t.write(f); err != nil {
		return nil, err
	}
	return f.projectTags(project), nil
}

func (t *Tags) create(name, color string) (Tag, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, err := t.read()
	if err != nil {
		return Tag{}, err
	}
	if id, ok := f.byKey()[tagKey(name)]; ok {
		return Tag{}, tagOpError{kind: ErrTagExists, msg: fmt.Sprintf("A tag named %s already exists.", quoted(f.Tags[id].Name))}
	}
	id := statefile.NewID()
	f.Tags[id] = tagEntry{Name: name, Color: color}
	f.settle()
	if err := t.write(f); err != nil {
		return Tag{}, err
	}
	return f.tag(id), nil
}

func (t *Tags) edit(target string, namePtr, colorPtr *string) (Tag, Tag, bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, err := t.read()
	if err != nil {
		return Tag{}, Tag{}, false, err
	}
	named := f.byKey()
	id, ok := named[tagKey(target)]
	if !ok {
		return Tag{}, Tag{}, false, tagOpError{kind: ErrTagNotFound, msg: fmt.Sprintf("No tag named %s exists.", quoted(target))}
	}
	before := f.tag(id)
	next := f.Tags[id]
	if namePtr != nil {
		newName := *namePtr
		if otherID, exists := named[tagKey(newName)]; exists && otherID != id {
			return Tag{}, Tag{}, false, tagOpError{kind: ErrTagMergeRequired, msg: fmt.Sprintf("A tag named %s already exists, use `project-tag-merge` to merge tags.", quoted(f.Tags[otherID].Name))}
		}
		if newName != before.Name {
			if err := checkTagName(newName); err != nil {
				return Tag{}, Tag{}, false, err
			}
		}
		next.Name = newName
	}
	if colorPtr != nil {
		next.Color = *colorPtr
	}
	if next == f.Tags[id] {
		return before, before, false, nil
	}
	f.Tags[id] = next
	f.settle()
	if err := t.write(f); err != nil {
		return Tag{}, Tag{}, false, err
	}
	return before, f.tag(id), true, nil
}

func (f *tagFile) projectTags(project string) []Tag {
	ids := f.Projects[project]
	out := make([]Tag, 0, len(ids))
	for _, id := range ids {
		out = append(out, f.tag(id))
	}
	return out
}

func (t *Tags) deleteByName(name string, mains map[string]bool) (TagState, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, err := t.read()
	if err != nil {
		return TagState{}, err
	}
	id, ok := f.byKey()[tagKey(name)]
	if !ok {
		return TagState{}, tagOpError{kind: ErrTagNotFound, msg: fmt.Sprintf("No tag named %s exists.", quoted(name))}
	}
	carriers := f.carriers()
	projects := filterProjects(carriers[id], mains)
	deleted := TagState{Tag: f.tag(id), Projects: projects}
	f.dropTag(id)
	f.settle()
	if err := t.write(f); err != nil {
		return TagState{}, err
	}
	return deleted, nil
}

func (t *Tags) planMerge(sources []string, into string, mains map[string]bool) (TagMergeResult, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, err := t.read()
	if err != nil {
		return TagMergeResult{}, err
	}
	result, _, _, err := f.resolveMerge(sources, into, mains)
	return result, err
}

func (t *Tags) mergeByName(sources []string, into string, mains map[string]bool) (TagMergeResult, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, err := t.read()
	if err != nil {
		return TagMergeResult{}, err
	}
	result, srcIDs, intoID, err := f.resolveMerge(sources, into, mains)
	if err != nil {
		return TagMergeResult{}, err
	}
	for _, srcID := range srcIDs {
		f.mergeTag(srcID, intoID)
	}
	f.settle()
	if err := t.write(f); err != nil {
		return TagMergeResult{}, err
	}
	result.Into.Projects = filterProjects(f.carriers()[intoID], mains)
	return result, nil
}

func (f *tagFile) resolveMerge(sources []string, into string, mains map[string]bool) (TagMergeResult, []string, string, error) {
	named := f.byKey()
	intoID, ok := named[tagKey(into)]
	if !ok {
		return TagMergeResult{}, nil, "", tagOpError{kind: ErrTagNotFound, msg: fmt.Sprintf("No tag named %s exists.", quoted(into))}
	}
	carriers := f.carriers()
	srcIDs := make([]string, 0, len(sources))
	srcStates := make([]TagState, 0, len(sources))
	affectedSet := map[string]bool{}
	for _, name := range sources {
		id, ok := named[tagKey(name)]
		if !ok {
			return TagMergeResult{}, nil, "", tagOpError{kind: ErrTagNotFound, msg: fmt.Sprintf("No tag named %s exists.", quoted(name))}
		}
		if id == intoID {
			return TagMergeResult{}, nil, "", tagOpError{kind: ErrTagMergeSelf, msg: fmt.Sprintf("Cannot merge tag %s into itself.", quoted(f.Tags[intoID].Name))}
		}
		projects := filterProjects(carriers[id], mains)
		for _, p := range projects {
			affectedSet[p] = true
		}
		srcIDs = append(srcIDs, id)
		srcStates = append(srcStates, TagState{Tag: f.tag(id), Projects: projects})
	}
	affected := make([]string, 0, len(affectedSet))
	for p := range affectedSet {
		affected = append(affected, p)
	}
	slices.Sort(affected)
	intoState := TagState{Tag: f.tag(intoID), Projects: filterProjects(carriers[intoID], mains)}
	return TagMergeResult{Sources: srcStates, Into: intoState, Affected: affected}, srcIDs, intoID, nil
}

func filterProjects(names []string, mains map[string]bool) []string {
	var out []string
	for _, name := range names {
		if mains[name] {
			out = append(out, name)
		}
	}
	return out
}
