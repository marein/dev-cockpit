package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/share"
)

// longSharedThread gives the first assistant of sa a thread of 130 messages,
// m000 to m129: m005 links a file of its workspace, a project's path and an
// address of the cockpit, m120 shows a picture. The other assistant holds o1.
func longSharedThread(t *testing.T, sa *sharedAssistant) {
	t.Helper()
	root, err := sa.s.projects.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}
	writeShot(t, filepath.Join(sa.s.workspace.Dir(sa.id), assistant.FilesDirName, "shot.png"), 640, 400)
	store := assistant.NewStore(sa.s.cfg.StateDir)
	inst, _ := store.Load(sa.id)
	inst.Messages = nil
	for i := range 130 {
		m := assistant.Message{ID: fmt.Sprintf("m%03d", i), Role: assistant.RoleUser, State: assistant.StateComplete, CreatedAt: time.Now(), Content: fmt.Sprintf("message %d", i)}
		switch i {
		case 5:
			m.Role, m.Content = assistant.RoleAssistant, "Old: [the proof](assistant-files/proof.txt), see "+filepath.Join(root, "shop", "README.md")+" and [the settings](/settings)."
		case 120:
			m.Role, m.Content = assistant.RoleAssistant, "Now: ![the shot](assistant-files/shot.png)"
		}
		inst.Messages = append(inst.Messages, m)
	}
	store.Save(inst)
	other, _ := store.Load(sa.other)
	other.Messages = []assistant.Message{{ID: "o1", Role: assistant.RoleUser, State: assistant.StateComplete, CreatedAt: time.Now(), Content: "theirs"}}
	store.Save(other)
}

// A guest's long thread opens on its window between the owner's lines, all
// under the link's address, and pages through batches of the owner's shape:
// the window from a message named on, the 50 before the one named, the 50
// after one, the 50 from one on, the last 50, and with since everything from
// an older message on, no message for a since that is not before it, another
// assistant's message among them. Every batch
// renders the way the guest's page does, its files and paths leading inside
// the share, its pictures loading lazily, and nothing of the owner's
// addresses.
func TestAGuestPagesBackThroughALongThreadLikeTheOwner(t *testing.T) {
	sa := newSharedAssistant(t)
	longSharedThread(t, sa)
	link := sa.link(t, []string{"shop"}, sa.id)
	base := link + "/assistants/" + sa.id
	ids := func(html string) []string {
		var out []string
		for _, m := range batchMessage.FindAllStringSubmatch(html, -1) {
			out = append(out, m[1])
		}
		return out
	}
	span := func(from, to int) []string {
		var out []string
		for i := from; i < to; i++ {
			out = append(out, fmt.Sprintf("m%03d", i))
		}
		return out
	}
	page := sa.guest(base).Body.String()
	for _, want := range []string{
		`pull-from="m110"`, `data-assistant-earlier data-assistant-earlier-url="` + base + `/messages?before=m110"`, "invisible\" data-assistant-earlier-hint", "Loading earlier messages", `<noscript><a href="` + base + `?from=m060#message-m109"`, "Show 110 earlier messages",
		`data-assistant-later data-assistant-later-url="` + base + `/messages?after=m129" data-assistant-later-count="0" hidden>`,
		`<img src="` + base + `/media/assistant-files/shot.png" alt="the shot" class="dc-assistant-media" width="640" height="400" style="--dc-media-ratio:640/400" loading="lazy" decoding="async">`,
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("the guest's page lacks %s", want)
		}
	}
	if got := ids(page); !reflect.DeepEqual(got, span(110, 130)) {
		t.Fatalf("the guest's page holds %v", got)
	}
	if got := ids(sa.guest(base + "?from=m050").Body.String()); !reflect.DeepEqual(got, span(50, 130)) {
		t.Fatalf("the guest's page from m050 holds %v", got)
	}
	for _, tc := range []struct {
		query string
		ids   []string
		line  string
	}{
		{"before=m110", span(60, 110), `data-assistant-earlier-url="` + base + `/messages?before=m060"`},
		{"before=m030", span(0, 30), `data-assistant-earlier-url="` + base + `/messages?before=m000" data-assistant-earlier-count="0" hidden>`},
		{"after=m009", span(10, 60), `data-assistant-later-url="` + base + `/messages?after=m059" data-assistant-later-count="70">`},
		{"after=m100", span(101, 130), `data-assistant-later-url="` + base + `/messages?after=m129" data-assistant-later-count="0" hidden>`},
		{"after=m129", nil, `data-assistant-later-url="` + base + `/messages?after=m129" data-assistant-later-count="0" hidden>`},
		{"from=m020", span(20, 70), `<noscript><a href="` + base + `?from=m070"`},
		{"from=nope", nil, `data-assistant-earlier-count="0" hidden>`},
		{"from=o1", nil, `data-assistant-earlier-count="0" hidden>`},
		{"", span(80, 130), `data-assistant-earlier-url="` + base + `/messages?before=m080" data-assistant-earlier-count="80">`},
		{"before=m110&since=m005", span(5, 110), `Show 5 earlier messages`},
		{"before=m110&since=nope", nil, `Show 110 earlier messages`},
		{"before=m110&since=m120", nil, `Show 110 earlier messages`},
		{"before=m110&since=o1", nil, `Show 110 earlier messages`},
	} {
		rec := sa.guest(base + "/messages?" + tc.query)
		html := rec.Body.String()
		if rec.Code != http.StatusOK || !reflect.DeepEqual(ids(html), tc.ids) {
			t.Fatalf("%s: %d, messages %v", tc.query, rec.Code, ids(html))
		}
		if !strings.Contains(html, tc.line) {
			t.Fatalf("%s: want the line around the batch %q: %s", tc.query, tc.line, html)
		}
	}
	old := sa.guest(base + "/messages?before=m010").Body.String()
	for _, want := range []string{`href="` + base + `/media/assistant-files/proof.txt"`, `href="` + link + `/projects/shop/editor?file=README.md`, "the settings."} {
		if !strings.Contains(old, want) {
			t.Fatalf("the guest's batch lacks %s: %s", want, old)
		}
	}
	for _, never := range []string{"/audio", "data-assistant-retry", "data-assistant-discard", "data-assistant-speak"} {
		if strings.Contains(old, never) {
			t.Fatalf("the guest's batch carries %s: %s", never, old)
		}
	}
	for _, address := range rootAddress.FindAllStringSubmatch(old, -1) {
		if !strings.HasPrefix(address[1], link+"/") {
			t.Fatalf("the guest's batch leads to %s outside the share", address[1])
		}
	}
}

var rootAddress = regexp.MustCompile(`(?:href|src)="(/[^"]*)"`)

// A guest reaches the files every message of the thread links, the ones of a
// batch it has not loaded yet among them, since every batch is the guest's to
// load, and nothing any message does not link.
func TestAGuestReachesTheFilesOfMessagesBeforeTheWindow(t *testing.T) {
	sa := newSharedAssistant(t)
	longSharedThread(t, sa)
	base := sa.link(t, nil, sa.id) + "/assistants/" + sa.id
	sa.guest(base)
	if rec := sa.guest(base + "/media/assistant-files/proof.txt"); rec.Code != http.StatusOK || rec.Body.String() != "proof" {
		t.Fatalf("a file a message before the window links = %d", rec.Code)
	}
	if rec := sa.guest(base + "/media/assistant-files/shot.png"); rec.Code != http.StatusOK {
		t.Fatalf("a file of the window = %d", rec.Code)
	}
	sa.notFound(t, "a file no message links", base+"/media/assistant-files/secret.txt")
	store := assistant.NewStore(sa.s.cfg.StateDir)
	inst, _ := store.Load(sa.id)
	inst.Messages[5].Content = "Nothing linked anymore."
	store.Save(inst)
	sa.notFound(t, "a file the message no longer links", base+"/media/assistant-files/proof.txt")
}

// The guest's batches answer under a link that stands and shares the
// assistant, for a message of that assistant alone. Another assistant, its
// message, a link that does not share the assistant, a revoked or an expired
// link, no link and a batch before a message the thread does not hold answer
// like an address that does not exist.
func TestAGuestsBatchesStandUnderItsLinkAlone(t *testing.T) {
	sa := newSharedAssistant(t)
	stateDir := t.TempDir()
	sa.s.shares = share.NewStore(stateDir)
	longSharedThread(t, sa)
	link := sa.link(t, nil, sa.id)
	base := link + "/assistants/" + sa.id
	if rec := sa.guest(base + "/messages?before=m110"); rec.Code != http.StatusOK {
		t.Fatalf("the guest's own batch = %d", rec.Code)
	}
	theirs := sa.link(t, nil, sa.other)
	revoked, revokedToken, err := sa.s.shares.Create("Anna", []share.Resource{{Kind: share.KindAssistant, Target: sa.id}}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := sa.s.shares.Revoke(revoked.ID); err != nil {
		t.Fatal(err)
	}
	expired, expiredToken, err := sa.s.shares.Create("Anna", []share.Resource{{Kind: share.KindAssistant, Target: sa.id}}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	expire(t, filepath.Join(stateDir, "shares"), expired.ID)
	for name, target := range map[string]string{
		"an empty message":            base + "/messages?before=",
		"no message to come after":    base + "/messages?after=nope",
		"after another's message":     base + "/messages?after=o1",
		"a message the thread lacks":  base + "/messages?before=nope",
		"another assistant's message": base + "/messages?before=o1",
		"a since before no message":   base + "/messages?before=nope&since=m005",
		"another assistant's batch":   link + "/assistants/" + sa.other + "/messages?before=o1",
		"an assistant that is no id":  link + "/assistants/nope/messages?before=m110",
		"a link of another assistant": theirs + "/assistants/" + sa.id + "/messages?before=m110",
		"a revoked link":              sharePathPrefix + revokedToken + "/assistants/" + sa.id + "/messages?before=m110",
		"an expired link":             sharePathPrefix + expiredToken + "/assistants/" + sa.id + "/messages?before=m110",
		"a token that is none":        sharePathPrefix + strings.Repeat("A", 43) + "/assistants/" + sa.id + "/messages?before=m110",
		"no link":                     "/assistants/" + sa.id + "/messages?before=m110",
	} {
		sa.notFound(t, name, target)
	}
}

// expire moves the link id names past its expiry in the store under dir.
func expire(t *testing.T, dir, id string) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var sh map[string]any
		if err := json.Unmarshal(raw, &sh); err != nil || sh["id"] != id {
			continue
		}
		sh["expiresAt"] = time.Now().Add(-time.Minute).UTC()
		raw, _ = json.Marshal(sh)
		if err := os.WriteFile(file, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatalf("no link %s under %s", id, dir)
}

func TestGuestFindsBarePathsBeforeTheWindow(t *testing.T) {
	sa := newSharedAssistant(t)
	longSharedThread(t, sa)
	base := sa.link(t, nil, sa.id) + "/assistants/" + sa.id
	media := base + "/media/"
	store := assistant.NewStore(sa.s.cfg.StateDir)
	inst, _ := store.Load(sa.id)
	root := sa.s.workspace.Dir(sa.id)
	writeFiles(t, root, "CLAUDE.md", "assistant-files/early.txt", "assistant-files/dot.txt", "assistant-files/unmentioned.txt")
	writeShot(t, root+"/early.png", 64, 32)
	writeShot(t, root+"/assistant-files/earlyshot.png", 64, 32)
	inst.Messages[5].Content = "See " + root + "/assistant-files/proof.txt, `" + root + "/early.png`, assistant-files/early.txt, ./assistant-files/dot.txt, `assistant-files/earlyshot.png` and assistant-files/../CLAUDE.md."
	store.Save(inst)
	if page := sa.guest(base).Body.String(); strings.Contains(page, "early.png") || strings.Contains(page, "early.txt") {
		t.Fatal("the old message is in the window")
	}
	for _, name := range []string{"assistant-files/proof.txt", "early.png", "assistant-files/early.txt", "assistant-files/dot.txt", "assistant-files/earlyshot.png"} {
		rec := sa.guest(media + name)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Security-Policy") != "sandbox" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("GET %s = %d %v", name, rec.Code, rec.Header())
		}
	}
	sa.notFound(t, "unmentioned file", media+"assistant-files/unmentioned.txt")
	sa.notFound(t, "traversal path", media+"assistant-files/../CLAUDE.md")
	batch := sa.guest(base + "/messages?before=m010").Body.String()
	for _, want := range []string{
		`<a href="` + media + `assistant-files/early.txt" download>assistant-files/early.txt</a>`,
		`<a href="` + media + `assistant-files/dot.txt" download>./assistant-files/dot.txt</a>`,
		`<code><a href="` + media + `assistant-files/earlyshot.png" target="_blank" rel="noopener">assistant-files/earlyshot.png</a></code>`,
		"assistant-files/../CLAUDE.md",
	} {
		if !strings.Contains(batch, want) {
			t.Errorf("earlier batch lacks %s", want)
		}
	}
	if strings.Contains(batch, ">assistant-files/../CLAUDE.md</a>") {
		t.Error("traversal path was linked in earlier batch")
	}
	inst.Messages[5].Content = "See " + root + "/early.png"
	store.Save(inst)
	for _, name := range []string{"assistant-files/proof.txt", "assistant-files/early.txt", "assistant-files/dot.txt", "assistant-files/earlyshot.png"} {
		sa.notFound(t, "edited message "+name, media+name)
	}
	inst.Messages = inst.Messages[6:]
	store.Save(inst)
	sa.notFound(t, "removed message", media+"early.png")
}
