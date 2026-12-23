package assistant

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitingFile(t *testing.T, svc *Service, link, id, name, body string) string {
	t.Helper()
	dir, err := svc.LinkUploadDir(link, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func stands(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

const linkOne, linkTwo = "link-one", "link-two"

// A guest's file waits outside the workspace until its message goes out. Then
// it lies beside the other uploads, replaces none of them, and the prompt
// names it there.
func TestAGuestsFilesMoveIntoTheWorkspaceWithTheirMessage(t *testing.T) {
	runner := &fakeRunner{events: []Event{{Kind: EventDelta, Text: "ok"}}}
	svc, _, _ := newTestService(t, runner)
	created, _ := svc.create("claude")
	uploads, _ := svc.UploadDir(created.ID)
	if err := os.MkdirAll(uploads, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uploads, "shot.png"), []byte("the owner's"), 0o600); err != nil {
		t.Fatal(err)
	}
	waits := waitingFile(t, svc, linkOne, created.ID, "shot.png", "the guest's")
	if rel, err := filepath.Rel(svc.store.WorkspaceDir(created.ID), waits); err != nil || !strings.HasPrefix(rel, "..") {
		t.Fatalf("the file waits in the workspace, at %s", rel)
	}
	if _, err := svc.SendFromLink(created.ID, "", []string{"shot.png", "shot.png"}, nil, throughLink(linkOne)); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, svc, created.ID)
	inst, _ := svc.Get(created.ID)
	carried := inst.Messages[0].Attachments
	placed := filepath.Join(uploads, "shot-2.png")
	if len(carried) != 1 || carried[0].Path != placed || carried[0].Name != "shot-2.png" || carried[0].Media != "image" || carried[0].Size != int64(len("the guest's")) {
		t.Fatalf("the message carries %+v", carried)
	}
	if body, _ := os.ReadFile(placed); string(body) != "the guest's" || stands(waits) {
		t.Fatalf("the file holds %q, still waiting: %v", body, stands(waits))
	}
	if body, _ := os.ReadFile(filepath.Join(uploads, "shot.png")); string(body) != "the owner's" {
		t.Fatalf("the owner's file holds %q", body)
	}
	if prompt := promptOf(inst.Messages[0]); !strings.Contains(prompt, "- "+placed+"\n") {
		t.Fatalf("the prompt does not name the file: %s", prompt)
	}
}

// A guest names only what waits for their own link, and a refused message
// leaves its files waiting and nothing in the workspace.
func TestAGuestNamesOnlyTheFilesOfTheirLink(t *testing.T) {
	svc, _, _ := newTestService(t, &fakeRunner{})
	created, _ := svc.create("claude")
	other, _ := svc.create("claude")
	uploads, _ := svc.UploadDir(created.ID)
	if err := os.MkdirAll(uploads, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uploads, "owners.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	mine := waitingFile(t, svc, linkOne, created.ID, "mine.txt", "x")
	theirs := waitingFile(t, svc, linkTwo, created.ID, "theirs.txt", "x")
	elsewhere := waitingFile(t, svc, linkOne, other.ID, "elsewhere.txt", "x")
	for _, name := range []string{"owners.txt", "theirs.txt", "elsewhere.txt", "../" + linkTwo + "/theirs.txt", theirs, "../../workspace/user-upload/owners.txt", "..", ""} {
		_, err := svc.SendFromLink(created.ID, "hi", []string{"mine.txt", name}, nil, throughLink(linkOne))
		if err == nil || !strings.HasSuffix(err.Error(), "is no longer available. Remove it or attach it again.") {
			t.Fatalf("naming %q answered %v", name, err)
		}
	}
	if _, err := svc.SendFromLink(created.ID, strings.Repeat("x", MaxPromptBytes+1), []string{"mine.txt"}, nil, throughLink(linkOne)); err == nil {
		t.Fatal("a message too long went out")
	}
	left, _ := os.ReadDir(uploads)
	inst, _ := svc.Get(created.ID)
	if len(left) != 1 || len(inst.Messages) != 0 || !stands(mine) || !stands(theirs) || !stands(elsewhere) {
		t.Fatalf("a refusal left %d uploads, %d messages, waiting: %v %v %v", len(left), len(inst.Messages), stands(mine), stands(theirs), stands(elsewhere))
	}
}

// A guest's file nobody sent goes with the grace of the owner's, its link's
// folder after it.
func TestReapUploadsTakesWhatAGuestNeverSent(t *testing.T) {
	svc, _, _ := newTestService(t, &fakeRunner{})
	created, _ := svc.create("claude")
	gone := waitingFile(t, svc, linkOne, created.ID, "old.txt", "x")
	aged := waitingFile(t, svc, linkTwo, created.ID, "old.txt", "x")
	fresh := waitingFile(t, svc, linkTwo, created.ID, "fresh.txt", "x")
	old := time.Now().Add(-2 * time.Hour)
	for _, path := range []string{gone, aged, filepath.Dir(gone)} {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	svc.ReapUploads(time.Hour)
	if stands(gone) || stands(aged) || !stands(fresh) || stands(filepath.Dir(gone)) {
		t.Fatalf("standing: old %v and %v, fresh %v, the empty folder %v", stands(gone), stands(aged), stands(fresh), stands(filepath.Dir(gone)))
	}
}
