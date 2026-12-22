package opencode

import (
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
)

const secondCockpitID = "22222222-2222-4333-8444-555555555555"

func execAll(t *testing.T, path string, statements ...string) {
	t.Helper()
	if err := execStore(path, statements...); err != nil {
		t.Fatal(err)
	}
}

func execStore(path string, statements ...string) error {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(2000)")
	if err != nil {
		return err
	}
	defer db.Close()
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			return fmt.Errorf("%s: %w", statement, err)
		}
	}
	return nil
}

// upgradedTables are what opencode 2 adds to the store of opencode 1 before it
// carries a session over.
var upgradedTables = []string{
	`CREATE TABLE IF NOT EXISTS session_v2 (id TEXT PRIMARY KEY, title TEXT, directory TEXT, time_updated INTEGER,
		metadata TEXT, parent_id TEXT, time_archived INTEGER, fork_session_id TEXT, model TEXT)`,
	`CREATE TABLE IF NOT EXISTS kv (key TEXT PRIMARY KEY, value TEXT)`,
}

// carryOver moves the sessions of opencode 1 whose id is at or above the
// cursor, all of them and to the end where it is empty.
func carryOver(cursor string) []string {
	where, phase := "", `{"phase":"completed"}`
	if cursor != "" {
		where, phase = " WHERE id >= '"+cursor+"'", `{"phase":"sessions","cursor":"`+cursor+`"}`
	}
	return append(append([]string{}, upgradedTables...),
		`INSERT OR IGNORE INTO session_v2 (id, title, directory, time_updated, metadata, parent_id, time_archived)
			SELECT id, title, directory, time_updated, metadata, parent_id, time_archived FROM session`+where,
		`INSERT OR REPLACE INTO kv VALUES ('`+migrationKey+`', '`+phase+`')`)
}

// firstStore is a store of opencode 1 with two conversations of the cockpit,
// ses_b the older and ses_a the newer one, as ids fall with time, and two
// sessions no list shows.
func firstStore(t *testing.T) (*sessionRepository, string) {
	t.Helper()
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	root := filepath.Join(data, "opencode")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	path, dir := filepath.Join(root, dbFileName), t.TempDir()
	execAll(t, path,
		`CREATE TABLE session (id TEXT PRIMARY KEY, title TEXT, directory TEXT, time_updated INTEGER,
			metadata TEXT, parent_id TEXT, time_archived INTEGER)`,
		`CREATE TABLE message (id TEXT PRIMARY KEY, session_id TEXT, time_created INTEGER, data TEXT)`,
		`CREATE TABLE part (id TEXT PRIMARY KEY, message_id TEXT, data TEXT)`,
		`INSERT INTO session VALUES
			('ses_b','older','`+dir+`',1,'{"`+metadataKey+`":"`+secondCockpitID+`"}',NULL,NULL),
			('ses_a','newer','`+dir+`',2,'{"`+metadataKey+`":"`+cockpitID+`"}',NULL,NULL),
			('ses_c','child','`+dir+`',2,NULL,'ses_b',NULL),
			('ses_d','archived','`+dir+`',2,NULL,NULL,5)`)
	return &sessionRepository{dataRoot: root, query: databaseQuery(path), migrate: migrateStore}, path
}

func listed(r *sessionRepository) string {
	var ids []string
	for _, s := range r.listStored() {
		id := s.nativeID
		if s.waiting {
			id += " waits"
		}
		ids = append(ids, id)
	}
	return strings.Join(ids, ", ")
}

// Every session is there exactly once at every point of the migration, and one
// deleted after it was carried over does not come back.
func TestTheListHoldsTheSessionsThatStillWait(t *testing.T) {
	r, path := firstStore(t)
	for _, step := range []struct {
		name string
		do   []string
		want string
	}{
		{"a store opencode 2 never opened", nil, "ses_a waits, ses_b waits"},
		{"no session carried over yet", upgradedTables, "ses_a waits, ses_b waits"},
		{"a session carried over", carryOver("ses_b"), "ses_a waits, ses_b"},
		{"that session deleted", []string{`DELETE FROM session_v2 WHERE id = 'ses_b'`}, "ses_a waits"},
		{"all carried over", carryOver(""), "ses_a, ses_b"},
		{"one deleted at the end", []string{`DELETE FROM session_v2 WHERE id = 'ses_a'`}, "ses_b"},
	} {
		execAll(t, path, step.do...)
		r.invalidate()
		if got := listed(r); got != step.want {
			t.Fatalf("%s: %q, want %q", step.name, got, step.want)
		}
	}
}

// The first message after the upgrade reaches the session the conversation
// has, however early it comes: the turn waits until the store is carried over.
func TestATurnWaitsForItsSessionOfOpencode1(t *testing.T) {
	standInOpencode(t)
	r, path := firstStore(t)
	t.Setenv("OPENCODE_FAKE_MIGRATES", path)
	execAll(t, path, carryOver("ses_b")...)
	run := &runner{sessions: r, create: func(newSession) (string, error) {
		t.Fatal("an empty session was created for a conversation that has one")
		return "", nil
	}}
	if !run.SessionExists(cockpitID) {
		t.Fatal("a session that waits counts as there")
	}
	cmd, err := run.Command(assistant.TurnRequest{SessionID: cockpitID, Workdir: t.TempDir(), Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(cmd.Args, " "), "--session ses_a ") {
		t.Fatalf("the turn runs on another session: %v", cmd.Args)
	}
	if state, err := readStoreState(r.query); err != nil || state.waiting {
		t.Fatalf("the turn did not wait for the end: %+v, %v", state, err)
	}
}

// Every other server carries the store over first, so a short lived one never
// cuts the migration off.
func TestAServerStartsBehindTheMigration(t *testing.T) {
	standInOpencode(t)
	r, path := firstStore(t)
	t.Setenv("OPENCODE_FAKE_MIGRATES", path)
	s, err := startServe("")
	if err != nil {
		t.Fatal(err)
	}
	s.stop()
	if got := listed(r); got != "ses_a, ses_b" {
		t.Fatalf("the store holds %q", got)
	}
}

// A migration that fails refuses the sessions it did not reach, never answers
// in an empty one, and leaves the others and new ones alone.
func TestAFailedMigrationRefusesOnlyWhatWaits(t *testing.T) {
	r, path := firstStore(t)
	execAll(t, path, carryOver("ses_b")...)
	r.migrate = func() error { return io.ErrUnexpectedEOF }
	created := 0
	run := &runner{sessions: r, create: func(newSession) (string, error) { created++; return "ses_new", nil }}
	turn := func(id string) error {
		_, err := run.Command(assistant.TurnRequest{SessionID: id, Workdir: t.TempDir(), Prompt: "hello"})
		return err
	}
	const want = "OpenCode could not carry this session over from version 1. The coder said: unexpected EOF"
	if err := turn(cockpitID); err == nil || err.Error() != want || created != 0 {
		t.Fatalf("a waiting session: %v, %d created", err, created)
	}
	if err := (runtime{sessions: r}).PrepareResume("ses_a"); err == nil || err.Error() != want {
		t.Fatalf("a resume of a waiting session: %v", err)
	}
	if err := turn(secondCockpitID); err != nil || created != 0 {
		t.Fatalf("a carried over session: %v, %d created", err, created)
	}
	if err := turn("99999999-2222-4333-8444-555555555555"); err != nil || created != 1 {
		t.Fatalf("a new conversation: %v, %d created", err, created)
	}
}

// A store that could not be read says nothing about the session, so no turn
// starts a new one on it.
func TestAStoreThatCannotBeReadCreatesNoSession(t *testing.T) {
	r, _ := firstStore(t)
	r.migrate = nil
	r.query = func(string) ([]byte, error) { return nil, io.ErrUnexpectedEOF }
	run := &runner{sessions: r, create: func(newSession) (string, error) {
		t.Fatal("a session was created")
		return "", nil
	}}
	if _, err := run.Command(assistant.TurnRequest{SessionID: cockpitID, Workdir: t.TempDir(), Prompt: "hello"}); err == nil {
		t.Fatal("want the turn refused")
	}
}

var _ coder.ResumePreparer = runtime{}

// The wait has no bound while the migration moves, an error or a standstill
// ends it.
func TestTheWaitEndsWithTheMigration(t *testing.T) {
	stall := migrationStall
	t.Cleanup(func() { migrationStall = stall })
	migrationStall = 200 * time.Millisecond
	running := func(n int) string {
		return fmt.Sprintf(`{"status":"running","progress":{"label":"Migrating sessions","numerator":%d,"denominator":9}}`, n)
	}
	for name, c := range map[string]struct {
		answer func(n int) string
		want   string
	}{
		"longer than a standstill": {func(n int) string {
			if n < 9 {
				return running(n)
			}
			return `{"status":"completed"}`
		}, ""},
		"an error":     {func(int) string { return `{"status":"error","error":"disk I/O error\n"}` }, "disk I/O error"},
		"a standstill": {func(int) string { return running(1) }, "the migration stood still for 200ms"},
	} {
		n := 0
		s := apiServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/experimental/migration/v1" {
				t.Errorf("asked %s", r.URL.Path)
			}
			_, _ = io.WriteString(w, c.answer(n))
			n++
		})
		got := ""
		if err := s.awaitMigration(); err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
