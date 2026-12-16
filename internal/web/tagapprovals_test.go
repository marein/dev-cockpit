package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/approval"
	"github.com/marein/dev-cockpit/internal/askpass"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/localapi"
	"github.com/marein/dev-cockpit/internal/project"
)

type tagApprovalFixture struct {
	*composeFixture
	events <-chan eventbus.Event
}

func newTagApprovalFixture(t *testing.T) *tagApprovalFixture {
	t.Helper()
	f := newComposeFixture(t)
	root := filepath.Dir(f.dir)
	if err := os.MkdirAll(filepath.Join(root, "blog"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.s.projects = project.NewRepository(root, nil).UseTags(project.NewTags(f.stateDir))
	f.router.POST(settingsTagsPath, f.s.handleSettingsProjectsTagsSave)
	f.router.POST(settingsTagsEditPath, f.s.handleTagEdit)
	f.router.POST(settingsTagsDeletePath, f.s.handleDeletes(f.s.tagDeleteKind(), "tag", nil))
	f.router.POST(settingsTagsMergePath, f.s.handleTagMerge)
	events, cancel := f.s.bus.Subscribe()
	t.Cleanup(cancel)
	approvalsLetGo(t, f.stateDir)
	return &tagApprovalFixture{composeFixture: f, events: events}
}

func (f *tagApprovalFixture) postJSONLocal(path, as, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), localCallKey, true))
	if as != "" {
		req.Header.Set(localapi.AssistantHeader, as)
	}
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec
}

func (f *tagApprovalFixture) seedTags(t *testing.T) (project.Tag, project.Tag, project.Tag) {
	t.Helper()
	api, err := f.s.projects.CreateTag("api", "blue")
	if err != nil {
		t.Fatal(err)
	}
	webTag, err := f.s.projects.CreateTag("web", "orange")
	if err != nil {
		t.Fatal(err)
	}
	orphan, err := f.s.projects.CreateTag("orphan", "teal")
	if err != nil {
		t.Fatal(err)
	}
	shop, err := f.s.projects.FindByName("shop")
	if err != nil {
		t.Fatal(err)
	}
	blog, err := f.s.projects.FindByName("blog")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.projects.ReplaceProjectTags(shop, []string{"api", "web"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.projects.ReplaceProjectTags(blog, []string{"api"}); err != nil {
		t.Fatal(err)
	}
	drainEvents(f.events)
	return api, webTag, orphan
}

func TestTagDeleteSingleAndMultiApproval(t *testing.T) {
	f := newTagApprovalFixture(t)
	f.seedTags(t)

	// Single delete with case-variant duplicate deduplicates to 1 target and waits for approval.
	rec := f.post(t, settingsTagsDeletePath, url.Values{"tag": {"API", "api"}}, true, f.owner)
	answer := decodeJSON(t, rec)
	if rec.Code != http.StatusOK || answer["pending"] != true || answer["what"] != "Delete tag api" {
		t.Fatalf("single project-tag-delete answered %d %v", rec.Code, answer)
	}
	q := f.waitQuestion(t)
	wantDetails := []askpass.Detail{
		{As: askpass.AsWarning, Value: tagDeleteWarning},
		{Label: "Tag", Value: "api"},
		{Label: "Color", Value: "blue"},
		{Label: "Projects", Value: "blog, shop"},
	}
	if q.Icon != "trash" || q.Tone != "danger" || q.Action != "Delete tag api" || !reflect.DeepEqual(q.Details, wantDetails) {
		t.Fatalf("single question reads %+v", q)
	}

	// Deny keeps the tag and writes a declined note.
	f.decide(t, q, false, false)
	note := f.waitApprovalNotes(t, f.owner, 1)[0]
	if note.Note.Verdict != approval.Declined || note.Note.Headline != "Declined: Delete tag api" {
		t.Fatalf("denied note reads %+v\n%s", note.Note, note.Content)
	}
	if _, err := f.s.projects.FindTagState("api"); err != nil {
		t.Fatalf("denied delete removed api: %v", err)
	}

	// Multi-target delete asks ONE question listing each tag with color and projects.
	rec = f.post(t, settingsTagsDeletePath, url.Values{"tag": {"api", "orphan"}}, true, f.owner)
	answer = decodeJSON(t, rec)
	if rec.Code != http.StatusOK || answer["pending"] != true || answer["what"] != "Delete 2 tags" {
		t.Fatalf("multi project-tag-delete answered %d %v", rec.Code, answer)
	}
	q = f.waitQuestion(t)
	wantMulti := []askpass.Detail{
		{As: askpass.AsWarning, Value: tagDeleteWarning},
		{Label: "Tags", As: askpass.AsItem, Icon: "tag", Value: "api", ID: "blue", Place: "blog, shop"},
		{Label: "Tags", As: askpass.AsItem, Icon: "tag", Value: "orphan", ID: "teal", Place: ""},
	}
	if !reflect.DeepEqual(q.Details, wantMulti) {
		t.Fatalf("multi question details = %+v", q.Details)
	}

	// Approve deletes both, publishes projects event, writes one thread note.
	f.decide(t, q, true, false)
	note = f.waitApprovalNotes(t, f.owner, 2)[1]
	if note.Note.Verdict != approval.Done || note.Note.Headline != "Approved: Delete 2 tags" ||
		!strings.Contains(note.Content, "Tag api (blue) is deleted and removed from blog, shop.") ||
		!strings.Contains(note.Content, "Tag orphan (teal) is deleted.") {
		t.Fatalf("approved multi note reads %+v\n%s", note.Note, note.Content)
	}
	if evs := drainEvents(f.events); !slices.Contains(evs, "projects") {
		t.Fatalf("approved tag delete published no projects event: %v", evs)
	}
	states, err := f.s.projects.TagStates()
	if err != nil || len(states) != 1 || states[0].Name != "web" {
		t.Fatalf("remaining tags = %+v, %v", states, err)
	}
}

func TestTagDeleteReResolvesAtApproveTime(t *testing.T) {
	f := newTagApprovalFixture(t)
	f.seedTags(t)

	rec := f.post(t, settingsTagsDeletePath, url.Values{"tag": {"api", "orphan"}}, true, f.owner)
	if rec.Code != http.StatusOK {
		t.Fatalf("project-tag-delete answered %d %s", rec.Code, rec.Body.String())
	}
	q := f.waitQuestion(t)

	// Rename api to api-renamed before approval runs; re-resolution by name must NOT delete api-renamed.
	renamed := "api-renamed"
	if _, _, _, err := f.s.projects.EditTag("api", &renamed, nil); err != nil {
		t.Fatal(err)
	}

	f.decide(t, q, true, false)
	note := f.waitApprovalNotes(t, f.owner, 1)[0]
	if note.Note.Verdict != approval.Failed ||
		!strings.Contains(note.Content, "Could not delete tag api: the tag no longer exists.") ||
		!strings.Contains(note.Content, "Tag orphan (teal) is deleted.") {
		t.Fatalf("re-resolve note reads %+v\n%s", note.Note, note.Content)
	}
	if _, err := f.s.projects.FindTagState("api-renamed"); err != nil {
		t.Fatalf("renamed tag was deleted despite name mismatch: %v", err)
	}
	if _, err := f.s.projects.FindTagState("orphan"); err == nil {
		t.Fatal("orphan survived partial multi-delete")
	}
}

func TestTagDeleteSwitchOffAndDontAskAgain(t *testing.T) {
	f := newTagApprovalFixture(t)
	f.seedTags(t)

	// Missing or invalid assistant on local socket is refused.
	for _, id := range []string{"", "gone"} {
		rec := f.post(t, settingsTagsDeletePath, url.Values{"tag": {"api"}}, true, id)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("local delete as %q answered %d", id, rec.Code)
		}
	}

	// Approve with remember turns Tag delete approval off without affecting Tag merge approval.
	rec := f.post(t, settingsTagsDeletePath, url.Values{"tag": {"orphan"}}, true, f.owner)
	if rec.Code != http.StatusOK {
		t.Fatalf("project-tag-delete answered %d", rec.Code)
	}
	f.decide(t, f.waitQuestion(t), true, true)
	f.waitApprovalNotes(t, f.owner, 1)
	if ApprovalAsks(f.s.settings, approvalTagDelete) {
		t.Fatal("remember did not turn off Tag delete approval")
	}
	if !ApprovalAsks(f.s.settings, approvalTagMerge) {
		t.Fatal("Tag delete remember turned off Tag merge approval")
	}

	// Next delete runs immediately.
	drainEvents(f.events)
	rec = f.post(t, settingsTagsDeletePath, url.Values{"tag": {"web"}}, true, f.owner)
	answer := decodeJSON(t, rec)
	if rec.Code != http.StatusOK || answer["pending"] == true || len(f.broker.Questions()) != 0 {
		t.Fatalf("immediate delete answered %d %v", rec.Code, answer)
	}
	if !slices.Contains(drainEvents(f.events), "projects") {
		t.Fatal("immediate delete published no projects event")
	}
	if _, err := f.s.projects.FindTagState("web"); err == nil {
		t.Fatal("web was not deleted immediately")
	}
}

func TestTagMergeApprovalReResolutionAndSwitchOff(t *testing.T) {
	f := newTagApprovalFixture(t)
	f.seedTags(t)

	// Missing or unknown assistant on local socket is refused.
	for _, id := range []string{"", "gone"} {
		rec := f.postJSONLocal(settingsTagsMergePath, id, `{"from":["web"],"into":"api"}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("local merge as %q answered %d", id, rec.Code)
		}
	}

	// Invalid merges refused before asking approval.
	for _, body := range []string{
		`{"from":["api"],"into":"API"}`,
		`{"from":["missing"],"into":"api"}`,
		`{"from":["web"],"into":"missing"}`,
		`{"from":[],"into":"api"}`,
		`{bad`,
	} {
		rec := f.postJSONLocal(settingsTagsMergePath, f.owner, body)
		if rec.Code < 400 || rec.Code >= 500 {
			t.Fatalf("invalid merge %s answered %d %s", body, rec.Code, rec.Body.String())
		}
	}
	if len(f.broker.Questions()) != 0 {
		t.Fatal("refused merges opened approval questions")
	}

	// Multi-source merge asks approval with target name/color, affected projects, and source tag items.
	rec := f.postJSONLocal(settingsTagsMergePath, f.owner, `{"from":["web","orphan"],"into":"api"}`)
	answer := decodeJSON(t, rec)
	if rec.Code != http.StatusOK || answer["pending"] != true || answer["what"] != "Merge 2 tags into api" {
		t.Fatalf("merge answered %d %v", rec.Code, answer)
	}
	// Duplicate waiting merge in any order is refused with 409.
	dup := f.postJSONLocal(settingsTagsMergePath, f.owner, `{"from":["orphan","web"],"into":"API"}`)
	if dup.Code != http.StatusConflict {
		t.Fatalf("duplicate merge answered %d %s", dup.Code, dup.Body.String())
	}

	q := f.waitQuestion(t)
	wantMulti := []askpass.Detail{
		{As: askpass.AsWarning, Value: "Every project carrying a source tag gets the target tag, and the source tags are removed. This cannot be undone."},
		{Label: "Into", Value: "api (blue)"},
		{Label: "Projects", Value: "shop"},
		{Label: "Merge", As: askpass.AsItem, Icon: "tag", Value: "web", ID: "orange", Place: "shop"},
		{Label: "Merge", As: askpass.AsItem, Icon: "tag", Value: "orphan", ID: "teal", Place: ""},
	}
	if q.Icon != "arrow-merge" || q.Tone != "" || !reflect.DeepEqual(q.Details, wantMulti) {
		t.Fatalf("multi merge question reads %+v", q)
	}

	// Deny keeps all tags intact.
	f.decide(t, q, false, false)
	note := f.waitApprovalNotes(t, f.owner, 1)[0]
	if note.Note.Verdict != approval.Declined || note.Note.Headline != "Declined: Merge 2 tags into api" {
		t.Fatalf("denied merge note reads %+v\n%s", note.Note, note.Content)
	}
	if states, _ := f.s.projects.TagStates(); len(states) != 3 {
		t.Fatalf("denied merge changed tags: %+v", states)
	}

	// Single-source merge re-resolves at approve time: if target is renamed meanwhile, merge fails and changes nothing.
	rec = f.postJSONLocal(settingsTagsMergePath, f.owner, `{"from":["web"],"into":"orphan"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("single merge answered %d", rec.Code)
	}
	q = f.waitQuestion(t)
	wantSingle := []askpass.Detail{
		{As: askpass.AsWarning, Value: "Every project carrying it gets the target tag, and the source tag is removed. This cannot be undone."},
		{Label: "Merge", Value: "web (orange)"},
		{Label: "Into", Value: "orphan (teal)"},
		{Label: "Projects", Value: "shop"},
	}
	if !reflect.DeepEqual(q.Details, wantSingle) {
		t.Fatalf("single merge question details = %+v", q.Details)
	}
	renamed := "orphan-moved"
	if _, _, _, err := f.s.projects.EditTag("orphan", &renamed, nil); err != nil {
		t.Fatal(err)
	}
	f.decide(t, q, true, false)
	note = f.waitApprovalNotes(t, f.owner, 2)[1]
	if note.Note.Verdict != approval.Failed || !strings.Contains(note.Content, `No tag named "orphan" exists.`) {
		t.Fatalf("stale merge note reads %+v\n%s", note.Note, note.Content)
	}
	if _, err := f.s.projects.FindTagState("web"); err != nil {
		t.Fatal("failed merge deleted source tag web")
	}

	// Approve real merge with remember: merges projects, removes source, publishes projects event, turns off switch.
	drainEvents(f.events)
	rec = f.postJSONLocal(settingsTagsMergePath, f.owner, `{"from":["web"],"into":"orphan-moved"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("merge answered %d %s", rec.Code, rec.Body.String())
	}
	f.decide(t, f.waitQuestion(t), true, true)
	note = f.waitApprovalNotes(t, f.owner, 3)[2]
	if note.Note.Verdict != approval.Done || !strings.Contains(note.Content, "Tag web is merged into orphan-moved (teal) on shop.") {
		t.Fatalf("approved merge note reads %+v\n%s", note.Note, note.Content)
	}
	if !slices.Contains(drainEvents(f.events), "projects") {
		t.Fatal("approved merge published no projects event")
	}
	if ApprovalAsks(f.s.settings, approvalTagMerge) {
		t.Fatal("remember did not turn off Tag merge approval")
	}

	// With switch off, next merge runs immediately.
	drainEvents(f.events)
	rec = f.postJSONLocal(settingsTagsMergePath, f.owner, `{"from":["orphan-moved"],"into":"api"}`)
	answer = decodeJSON(t, rec)
	if rec.Code != http.StatusOK || answer["pending"] == true || answer["merged"] != "Tag orphan-moved is merged into api (blue) on shop." {
		t.Fatalf("immediate merge answered %d %v", rec.Code, answer)
	}
	if !slices.Contains(drainEvents(f.events), "projects") {
		t.Fatal("immediate merge published no projects event")
	}
	states, _ := f.s.projects.TagStates()
	if len(states) != 1 || states[0].Name != "api" || !slices.Equal(states[0].Projects, []string{"blog", "shop"}) {
		t.Fatalf("final states = %+v", states)
	}
}

func TestLocalSocketCannotBypassTagDeleteOrMergeApprovals(t *testing.T) {
	f := newTagApprovalFixture(t)
	api, webTag, _ := f.seedTags(t)
	states, err := f.s.projects.TagStates()
	if err != nil {
		t.Fatal(err)
	}
	versions := map[string]string{}
	for _, st := range states {
		versions[st.ID] = st.Version
	}

	// Attempt 1: delete via remove:<id>=1 on POST /settings/projects/tags.
	removeForm := url.Values{
		"tag":                 {api.ID},
		"version:" + api.ID:   {versions[api.ID]},
		"was:" + api.ID:       {api.Name},
		"was-color:" + api.ID: {api.Color},
		"name:" + api.ID:      {api.Name},
		"color:" + api.ID:     {api.Color},
		"remove:" + api.ID:    {"1"},
	}
	rec := f.post(t, settingsTagsPath, removeForm, true, f.owner)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("local remove bypass answered %d %s", rec.Code, rec.Body.String())
	}

	// Attempt 2: merge-rename via POST /settings/projects/tags.
	mergeForm := url.Values{
		"tag":                    {api.ID, webTag.ID},
		"version:" + api.ID:      {versions[api.ID]},
		"was:" + api.ID:          {api.Name},
		"was-color:" + api.ID:    {api.Color},
		"name:" + api.ID:         {api.Name},
		"color:" + api.ID:        {api.Color},
		"version:" + webTag.ID:   {versions[webTag.ID]},
		"was:" + webTag.ID:       {webTag.Name},
		"was-color:" + webTag.ID: {webTag.Color},
		"name:" + webTag.ID:      {api.Name},
		"color:" + webTag.ID:     {webTag.Color},
	}
	rec = f.post(t, settingsTagsPath, mergeForm, true, f.owner)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("local merge-rename bypass answered %d %s", rec.Code, rec.Body.String())
	}

	// Attempt 3: flip approval switches over local socket.
	rec = f.post(t, assistantApprovalsSettingsPath, url.Values{"approval-" + approvalTagDelete: {"0"}, "approval-" + approvalTagMerge: {"0"}}, true, f.owner)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("local approval switch bypass answered %d %s", rec.Code, rec.Body.String())
	}

	// Nothing changed.
	after, _ := f.s.projects.TagStates()
	if len(after) != 3 || !ApprovalAsks(f.s.settings, approvalTagDelete) || !ApprovalAsks(f.s.settings, approvalTagMerge) {
		t.Fatalf("bypass attempts altered state: %+v", after)
	}
}
