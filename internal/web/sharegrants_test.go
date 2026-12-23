package web

import (
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/share"
)

// A hand built form grants on its own what the dialog would let it, no more:
// New link and Edit refuse a switch of the other kind, a project's permission
// on an assistant and an assistant's on a project, a switch naming an entry
// left out or one of another link grants nothing, and a save changes its own
// link alone.
func TestAHandBuiltFormGrantsOnlyWhatItsEntriesMay(t *testing.T) {
	sa := newSharedAssistant(t)
	lookup := func(token string) share.Share {
		t.Helper()
		sh, err := sa.s.shares.Lookup(token)
		if err != nil {
			t.Fatal(err)
		}
		return sh
	}
	grants := func(sh share.Share, kind share.Kind, target string) []share.Permission {
		r, _ := sh.Resource(kind, target)
		return r.Permissions
	}
	made := func(form url.Values) share.Share {
		t.Helper()
		form.Set("amount", "1")
		form.Set("unit", "hours")
		rec := sa.post(settingsSharingNewPath, form)
		token := shownToken(rec.Body.String())
		if rec.Code != http.StatusOK || token == "" {
			t.Fatalf("making %v answered %d", form, rec.Code)
		}
		return lookup(token)
	}
	for name, form := range map[string]url.Values{
		"Comment on an assistant":               {"grant:comments": {sa.id}},
		"Write on a project":                    {"grant:write": {"shop"}},
		"Write on a project beside a right one": {"grant:write": {sa.id, "shop"}},
	} {
		form["name"], form["project"], form["assistant"] = []string{"Anna"}, []string{"shop"}, []string{sa.id}
		form["amount"], form["unit"] = []string{"1"}, []string{"hours"}
		if got := refusal(t, sa.post(settingsSharingNewPath+"?modal=1", form)); got != errShareGrant.Error() || len(sa.s.shares.List()) != 0 {
			t.Fatalf("%s reads %q and made %+v", name, got, sa.s.shares.List())
		}
	}
	both := made(url.Values{"name": {"Emil"}, "project": {"shop"}, "assistant": {sa.id, sa.other}, "grant:comments": {"shop"}, "grant:write": {sa.other}})
	if !slices.Equal(grants(both, share.KindProject, "shop"), []share.Permission{share.Comments}) || len(grants(both, share.KindAssistant, sa.id)) != 0 ||
		!slices.Equal(grants(both, share.KindAssistant, sa.other), []share.Permission{share.Write}) {
		t.Fatalf("each switch on its kind made %+v", both.Resources)
	}
	leftOut := made(url.Values{"name": {"Bert"}, "project": {"shop"}, "grant:comments": {"blog"}, "grant:write": {sa.id}})
	if len(leftOut.Resources) != 1 || len(grants(leftOut, share.KindProject, "shop")) != 0 {
		t.Fatalf("a switch naming a project left out made %+v", leftOut.Resources)
	}

	mine, mineToken, err := sa.s.shares.Create("Carla", []share.Resource{{Kind: share.KindProject, Target: "shop"}, {Kind: share.KindAssistant, Target: sa.id}}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	_, otherToken, err := sa.s.shares.Create("Dora", []share.Resource{{Kind: share.KindProject, Target: "blog", Permissions: []share.Permission{share.Comments}}}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	save := func(form url.Values) {
		t.Helper()
		form.Set("form", "save")
		if rec := sa.post(shareEditPath(mine.ID)+"?modal=1", form); rec.Code != http.StatusOK {
			t.Fatalf("saving %v answered %d %s", form, rec.Code, rec.Body.String())
		}
	}
	for name, form := range map[string]url.Values{
		"Comment on an assistant it shows": {"resource": {"assistant:" + sa.id}, "grant:comments": {sa.id}},
		"Comment on an assistant it adds":  {"assistant": {sa.other}, "grant:comments": {sa.other}},
		"Write on a project it shows":      {"resource": {"project:shop"}, "grant:write": {"shop"}},
		"Write on a project it adds":       {"project": {"blog"}, "grant:write": {"blog"}},
	} {
		form.Set("form", "save")
		if got := refusal(t, sa.post(shareEditPath(mine.ID)+"?modal=1", form)); got != errShareGrant.Error() || !reflect.DeepEqual(lookup(mineToken), mine) {
			t.Fatalf("saving %s reads %q and made %+v", name, got, lookup(mineToken))
		}
	}
	save(url.Values{"resource": {"assistant:" + sa.id, "project:blog"}, "grant:comments": {"blog"}, "drop": {"project:blog"}})
	got, other := lookup(mineToken), lookup(otherToken)
	if !slices.Equal(got.Targets(share.KindProject), []string{"shop"}) || len(grants(got, share.KindAssistant, sa.id)) != 0 || len(grants(got, share.KindProject, "shop")) != 0 {
		t.Fatalf("a save naming the assistant and another link's project made %+v", got.Resources)
	}
	if !slices.Equal(other.Targets(share.KindProject), []string{"blog"}) || !slices.Equal(grants(other, share.KindProject, "blog"), []share.Permission{share.Comments}) {
		t.Fatalf("a save of one link changed another to %+v", other.Resources)
	}
	save(url.Values{"resource": {"project:shop", "assistant:" + sa.id}, "project": {"blog"}, "assistant": {sa.other}, "grant:comments": {"blog"}, "grant:write": {sa.id}})
	got, other = lookup(mineToken), lookup(otherToken)
	if !slices.Equal(grants(got, share.KindProject, "blog"), []share.Permission{share.Comments}) || len(grants(got, share.KindProject, "shop")) != 0 || len(grants(got, share.KindAssistant, sa.other)) != 0 ||
		!slices.Equal(grants(got, share.KindAssistant, sa.id), []share.Permission{share.Write}) {
		t.Fatalf("the Add granted %+v", got.Resources)
	}
	if len(other.Resources) != 1 || !slices.Equal(grants(other, share.KindProject, "blog"), []share.Permission{share.Comments}) {
		t.Fatalf("the Add changed another link to %+v", other.Resources)
	}
}
