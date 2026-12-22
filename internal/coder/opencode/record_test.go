package opencode

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

// record writes a session the way opencode 2.6.4 stores one, in its tables
// and row shapes, into a database the reader opens itself.
type record struct {
	t    *testing.T
	root string
	db   *sql.DB
	seq  int
}

const recordSession = "ses_aaa"

// recordStart is the time of the first message, every next one is a second
// later.
const recordStart = 1700000000000

func newRecord(t *testing.T) *record {
	t.Helper()
	root := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(root, dbFileName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	r := &record{t: t, root: root, db: db}
	r.exec(`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, title TEXT, directory TEXT, time_updated INTEGER, metadata TEXT,
		parent_id TEXT, fork_session_id TEXT, time_archived INTEGER, time_busy INTEGER, time_idle INTEGER, model TEXT)`)
	r.exec(`CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, seq INTEGER, time_created INTEGER, data TEXT)`)
	r.exec(`CREATE TABLE session_part (message_id TEXT, session_id TEXT, ordinal INTEGER, type TEXT, data TEXT, PRIMARY KEY (message_id, ordinal))`)
	r.exec(`INSERT INTO session_v2 (id, directory, time_updated) VALUES (?,?,1)`, recordSession, root)
	return r
}

func (r *record) exec(statement string, args ...any) {
	r.t.Helper()
	if _, err := r.db.Exec(statement, args...); err != nil {
		r.t.Fatal(err)
	}
}

// add writes one message with its parts and answers its id. The ids fall
// while the messages go on, so a reading in the order of the ids fails.
func (r *record) add(kind, data string, parts ...string) string {
	r.t.Helper()
	id := fmt.Sprintf("msg_%03d", 999-r.seq)
	r.exec(`INSERT INTO session_message VALUES (?,?,?,?,?,?)`, id, recordSession, kind, r.seq, recordStart+1000*r.seq, data)
	for i := len(parts) - 1; i >= 0; i-- {
		r.exec(`INSERT INTO session_part VALUES (?,?,?,json_extract(?,'$.type'),?)`, id, recordSession, i, parts[i], parts[i])
	}
	r.seq++
	return id
}

func (r *record) user(text string) string {
	r.t.Helper()
	return r.add("user", fmt.Sprintf(`{"text":%q,"files":[]}`, text))
}

func (r *record) step(finish string, parts ...string) string {
	r.t.Helper()
	return r.add("assistant", fmt.Sprintf(`{"time":{"completed":1},"content":[],"finish":%q}`, finish), parts...)
}

// openStep is a step still being written.
func (r *record) openStep(parts ...string) string {
	r.t.Helper()
	return r.add("assistant", `{"time":{"created":1},"content":[]}`, parts...)
}

func (r *record) idle(outcome string) {
	r.t.Helper()
	r.add("idle", fmt.Sprintf(`{"outcome":%q}`, outcome))
}

func (r *record) repository() *sessionRepository {
	return &sessionRepository{dataRoot: r.root, query: databaseQuery(filepath.Join(r.root, dbFileName))}
}

func textPart(text string) string { return fmt.Sprintf(`{"type":"text","text":%q}`, text) }

func toolPart(name, input string) string { return toolPartIn("completed", name, input) }

func toolPartIn(status, name, input string) string {
	return fmt.Sprintf(`{"type":"tool","id":"call_1","name":%q,"state":{"status":%q,"input":%s,"content":[{"type":"text","text":"SECRETOUTPUT"}]}}`, name, status, input)
}
