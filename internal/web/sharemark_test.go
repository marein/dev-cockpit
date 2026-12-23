package web

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/share"
)

// An assistant a standing link opens, read only or not, is marked on the
// owner's row and in the owner's head, no other one is, and the marks go with
// the link. No guest ever reads one.
func TestTheOwnerSeesWhichAssistantIsShared(t *testing.T) {
	sa := newSharedAssistant(t)
	const row, head = "data-assistant-share-mark", `href="/settings/sharing" aria-label="Open Sharing"`
	marks := func(when string, shared, other bool) {
		t.Helper()
		for id, want := range map[string]bool{sa.id: shared, sa.other: other} {
			page, fragment := sa.get("/assistants/"+id), sa.get("/assistants/"+id+"/share-mark")
			if strings.Contains(page, head) != want || strings.Contains(fragment, head) != want {
				t.Fatalf("%s the head of %s is marked %v", when, id, !want)
			}
			_, line, _ := strings.Cut(sa.get("/ctx/assistants?path=/assistants"), `data-assistant-instance="`+id+`"`)
			line, _, _ = strings.Cut(line, "</a>")
			if strings.Contains(line, row) != want {
				t.Fatalf("%s the row of %s is marked %v", when, id, !want)
			}
		}
	}
	marks("before a link", false, false)
	read, token, err := sa.s.shares.Create("Anna", []share.Resource{{Kind: share.KindAssistant, Target: sa.id}, {Kind: share.KindProject, Target: "shop"}}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	marks("under a read only link", true, false)
	write, _, err := sa.s.shares.Create("Bert", []share.Resource{{Kind: share.KindAssistant, Target: sa.other, Permissions: []share.Permission{share.Write}}}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	marks("under two links", true, true)
	base := sharePathPrefix + token
	for _, path := range []string{base + "/assistants/" + sa.id, base + "/ctx/assistants?path=/assistants/" + sa.id} {
		if rec := sa.guest(path); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "<dc-share-mark") || strings.Contains(rec.Body.String(), row) || strings.Contains(rec.Body.String(), head) {
			t.Fatalf("a guest reads the mark on %s (%d)", path, rec.Code)
		}
	}
	sa.notFound(t, "the head's mark", base+"/assistants/"+sa.id+"/share-mark")
	if err := sa.s.shares.Apply(read.ID, share.Change{Remove: []share.Resource{{Kind: share.KindAssistant, Target: sa.id}}}); err != nil {
		t.Fatal(err)
	}
	if err := sa.s.shares.Revoke(write.ID); err != nil {
		t.Fatal(err)
	}
	marks("after the links went", false, false)
}
