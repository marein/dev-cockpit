package antigravity

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/coder"
)

const (
	firstID    = "11111111-2222-4333-8444-555555555555"
	secondID   = "22222222-3333-4444-8555-666666666666"
	childID    = "33333333-4444-4555-8666-777777777777"
	cachedID   = "44444444-5555-4666-8777-888888888888"
	unknownID  = "55555555-6666-4777-8888-999999999999"
	goneDirID  = "66666666-7777-4888-8999-aaaaaaaaaaaa"
	untitledID = "77777777-8888-4999-8aaa-bbbbbbbbbbbb"
)

// summariesSchema is the table agy 1.5.30 created on its first start.
const summariesSchema = "CREATE TABLE `conversation_summaries` (`conversation_id` text,`title` text NOT NULL DEFAULT \"\",`preview` text NOT NULL DEFAULT \"\",`step_count` integer NOT NULL DEFAULT 0,`last_modified_time` datetime NOT NULL,`workspace_uris` text NOT NULL,`status` text NOT NULL DEFAULT \"\",`source` text NOT NULL DEFAULT \"\",`project_id` text NOT NULL DEFAULT \"\",`agent_name` text NOT NULL DEFAULT \"\",`parent_conversation_id` text NOT NULL DEFAULT \"\",`nesting_depth` integer NOT NULL DEFAULT 0,`battle_id` text NOT NULL DEFAULT \"\",`winning_conversation_id` text NOT NULL DEFAULT \"\",`not_fully_idle` numeric NOT NULL DEFAULT false,`killed` numeric NOT NULL DEFAULT false,`last_user_input_time` datetime NOT NULL,`last_user_input_step_index` integer NOT NULL DEFAULT -1,`app_data_dir` text NOT NULL DEFAULT \"\",`raw_summary` blob,`group_id` text NOT NULL DEFAULT \"\",PRIMARY KEY (`conversation_id`))"

type summaryFixture struct {
	id, title, preview, workspaces, parent, status string
	pending                                        bool
}

func testRepository(t *testing.T) (*sessionRepository, string, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "antigravity-cli")
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, conversationsDir), 0o755); err != nil {
		t.Fatal(err)
	}
	return newSessionRepository(root, nil), root, project
}

func writeConversation(t *testing.T, root, id string, at time.Time) string {
	t.Helper()
	path := filepath.Join(root, conversationsDir, id+".db")
	if err := os.WriteFile(path, []byte("SQLite format 3\x00"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeSummaries(t *testing.T, root string, rows ...summaryFixture) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(root, summariesFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS ` + strings.TrimPrefix(summariesSchema, "CREATE TABLE ")); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		_, err := db.Exec("INSERT OR REPLACE INTO conversation_summaries (conversation_id, title, preview, last_modified_time, workspace_uris, parent_conversation_id, last_user_input_time, status, not_fully_idle) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
			row.id, row.title, row.preview, time.Now(), row.workspaces, row.parent, time.Now(), row.status, row.pending)
		if err != nil {
			t.Fatal(err)
		}
	}
}

func uri(path string) string { return `["file://` + path + `"]` }

// The list is agy's conversation files, named and placed by agy's index: a
// title where agy has one, the first prompt where not, the folder of its
// workspace, newest first. A subagent's conversation belongs to its parent
// and is no coder of its own.
func TestTheListReadsTheConversationsAndTheirIndex(t *testing.T) {
	r, root, project := testRepository(t)
	now := time.Now().Truncate(time.Second)
	writeConversation(t, root, firstID, now.Add(-time.Hour))
	writeConversation(t, root, secondID, now)
	writeConversation(t, root, childID, now)
	writeSummaries(t, root,
		summaryFixture{id: firstID, title: "Fix the cache", workspaces: uri(project)},
		summaryFixture{id: secondID, preview: "Explain the whole build\nand then some", workspaces: uri(project)},
		summaryFixture{id: childID, title: "helper", workspaces: uri(project), parent: firstID},
	)
	got := r.List()
	if len(got) != 2 {
		t.Fatalf("sessions = %+v", got)
	}
	if got[0].SessionID != secondID || got[0].Name != "Explain the whole build" || got[0].CWD != coder.NormalizeCWD(project) || !got[0].UpdatedAt.Equal(now.UTC()) {
		t.Fatalf("newest = %+v", got[0])
	}
	if got[1].SessionID != firstID || got[1].Name != "Fix the cache" {
		t.Fatalf("older = %+v", got[1])
	}
}

// A conversation the index has no row for yet takes its workspace from the
// cache agy keeps for `agy -c`. One placed nowhere, one whose folder is gone
// and an index row without a database are no conversation to resume.
func TestAConversationIsListedOnlyWhereItsWorkspaceIsKnown(t *testing.T) {
	r, root, project := testRepository(t)
	gone := filepath.Join(t.TempDir(), "gone")
	writeConversation(t, root, cachedID, time.Now())
	writeConversation(t, root, untitledID, time.Now())
	writeConversation(t, root, goneDirID, time.Now())
	writeSummaries(t, root,
		summaryFixture{id: goneDirID, title: "gone", workspaces: uri(gone)},
		summaryFixture{id: unknownID, title: "no database", workspaces: uri(project)},
	)
	if err := os.MkdirAll(filepath.Join(root, "cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, lastFile), []byte(`{"`+project+`":"`+cachedID+`","/elsewhere":"not-an-id"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got := r.List()
	if len(got) != 1 || got[0].SessionID != cachedID || got[0].CWD != coder.NormalizeCWD(project) || got[0].Name != coder.DisplayName("", cachedID) {
		t.Fatalf("sessions = %+v", got)
	}
}

// workspace_uris is a list of file URIs; a plain path is taken too, while
// anything that is no absolute local path places nothing.
func TestTheWorkspaceIsTheFirstLocalFolder(t *testing.T) {
	cases := map[string]string{
		`["file:///work/a%20b","file:///work/c"]`: "/work/a b",
		`["https://example.com/x","/work/d"]`:     "/work/d",
		`file:///work/e`:                          "/work/e",
		`/work/f`:                                 "/work/f",
		`["file://host/work/g"]`:                  "",
		`["relative/h"]`:                          "",
		``:                                        "",
	}
	for raw, want := range cases {
		if got := firstWorkspace(raw); got != want {
			t.Errorf("firstWorkspace(%q) = %q, want %q", raw, got, want)
		}
	}
}

// Delete goes through agy, which leaves the brain folder behind, so the
// repository takes it away together with the uploads.
func TestDeleteRemovesTheConversationTheBrainAndTheUploads(t *testing.T) {
	r, root, project := testRepository(t)
	db := writeConversation(t, root, firstID, time.Now())
	writeSummaries(t, root, summaryFixture{id: firstID, title: "x", workspaces: uri(project)})
	brain := filepath.Join(root, brainDir, firstID, ".system_generated", "logs")
	if err := os.MkdirAll(brain, 0o755); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(root, brainDir, secondID)
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SaveFile(firstID, "notes.txt", strings.NewReader("hi")); err != nil {
		t.Fatal(err)
	}
	var cleaned []string
	r.remove = func(id string) error {
		cleaned = append(cleaned, id)
		return os.Remove(db)
	}
	if err := r.DeleteSession(firstID); err != nil {
		t.Fatal(err)
	}
	if len(cleaned) != 1 || cleaned[0] != firstID {
		t.Fatalf("cleaned = %v", cleaned)
	}
	for _, path := range []string{filepath.Join(root, brainDir, firstID), filepath.Join(root, uploadsDir, firstID)} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s stayed: %v", path, err)
		}
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("another conversation's brain went along: %v", err)
	}
}

// A session stopped a moment ago still holds its conversation while agy
// exits, and agy's clean skips it: the clean is tried again until agy let go.
func TestADeleteRightAfterAStopWaitsForAgyToLetGo(t *testing.T) {
	r, root, project := testRepository(t)
	db := writeConversation(t, root, firstID, time.Now())
	writeSummaries(t, root, summaryFixture{id: firstID, title: "x", workspaces: uri(project)})
	var slept time.Duration
	r.sleep = func(d time.Duration) { slept += d }
	tries := 0
	r.remove = func(string) error {
		tries++
		if tries < 3 {
			return nil
		}
		return os.Remove(db)
	}
	if err := r.DeleteSession(firstID); err != nil {
		t.Fatal(err)
	}
	if tries != 3 || slept != 2*deletePoll {
		t.Fatalf("tries = %d, slept %v", tries, slept)
	}
}

// A conversation open in another agy is skipped by agy's clean for good. Its
// database still stands, so nothing of it is touched and the delete says why.
func TestADeleteAgyRefusedTouchesNothing(t *testing.T) {
	r, root, _ := testRepository(t)
	writeConversation(t, root, firstID, time.Now())
	brain := filepath.Join(root, brainDir, firstID)
	if err := os.MkdirAll(brain, 0o755); err != nil {
		t.Fatal(err)
	}
	var slept time.Duration
	r.sleep = func(d time.Duration) { slept += d }
	r.remove = func(string) error { return nil }
	if err := r.DeleteSession(firstID); err == nil || !strings.Contains(err.Error(), "open in another agy") {
		t.Fatalf("err = %v", err)
	}
	if slept != deleteSettle {
		t.Fatalf("the delete waited %v for agy", slept)
	}
	r.remove = func(string) error { return errors.New("Error: boom") }
	if err := r.DeleteSession(firstID); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(brain); err != nil {
		t.Fatalf("the brain of a kept conversation went: %v", err)
	}
	if err := r.DeleteSession("../" + firstID); err == nil {
		t.Fatal("an id that is no conversation id was deleted")
	}
}

// Before agy writes the conversation a coder runs under the cockpit's key,
// which keeps no files: they would be lost once agy names its own id.
func TestFilesWaitForTheConversation(t *testing.T) {
	r, root, _ := testRepository(t)
	if files, err := r.ListFiles(firstID); err != nil || len(files) != 0 {
		t.Fatalf("files = %v, %v", files, err)
	}
	if _, err := r.SaveFile(firstID, "a.txt", strings.NewReader("a")); !errors.Is(err, coder.ErrNoSessionFiles) {
		t.Fatalf("save before the conversation: %v", err)
	}
	writeConversation(t, root, firstID, time.Now())
	if _, err := r.SaveFile(firstID, "a.txt", strings.NewReader("a")); err != nil {
		t.Fatal(err)
	}
	files, err := r.ListFiles(firstID)
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %v, %v", files, err)
	}
}

// The session of a process is the conversation whose presence lock it holds
// open, never one it only reads, never a subagent's.
func TestTheSessionOfAProcessIsTheConversationItHoldsOpen(t *testing.T) {
	r, root, project := testRepository(t)
	hold := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
	}
	if id, ok := r.ProcessSession(os.Getpid()); ok {
		t.Fatalf("a process without a conversation answered %q", id)
	}
	hold(filepath.Join(root, conversationsDir, secondID+".db"))
	hold(filepath.Join(project, firstID+".lock"))
	if id, ok := r.ProcessSession(os.Getpid()); ok {
		t.Fatalf("a database or a lock outside agy's presence answered %q", id)
	}
	writeSummaries(t, root, summaryFixture{id: childID, title: "helper", workspaces: uri(project), parent: firstID})
	hold(filepath.Join(root, presenceDir, childID+".lock"))
	if id, ok := r.ProcessSession(os.Getpid()); ok {
		t.Fatalf("a subagent's conversation answered %q", id)
	}
	hold(filepath.Join(root, presenceDir, firstID+".lock"))
	if id, ok := r.ProcessSession(os.Getpid()); !ok || id != firstID {
		t.Fatalf("session = %q, %v, want %s", id, ok, firstID)
	}
	var _ coder.LateSessionRecords = r
}

// /clear closes the conversation's lock and opens the new one's: the process
// is then the new conversation, whatever its pane is named after.
func TestAProcessThatSwitchedIsTheConversationItHoldsNow(t *testing.T) {
	r, root, _ := testRepository(t)
	if err := os.MkdirAll(filepath.Join(root, presenceDir), 0o755); err != nil {
		t.Fatal(err)
	}
	first, err := os.Create(filepath.Join(root, presenceDir, firstID+".lock"))
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := r.ProcessSession(os.Getpid()); !ok || id != firstID {
		t.Fatalf("session = %q, %v, want %s", id, ok, firstID)
	}
	first.Close()
	second, err := os.Create(filepath.Join(root, presenceDir, secondID+".lock"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { second.Close() })
	if id, ok := r.ProcessSession(os.Getpid()); !ok || id != secondID {
		t.Fatalf("session after the switch = %q, %v, want %s", id, ok, secondID)
	}
	var switching coder.SwitchingSessionRecords = r
	if !switching.SwitchesSessions() {
		t.Fatal("agy's sessions do not switch")
	}
}
