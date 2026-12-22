package opencode

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// probeDB builds a database the shape the queries expect, through the same
// driver, so the tests hold against what the reader really decodes.
func probeDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), dbFileName)
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	statements := []string{
		`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, title TEXT, directory TEXT, time_updated INTEGER,
			metadata TEXT, parent_id TEXT, time_archived INTEGER, fork_session_id TEXT)`,
		`INSERT INTO session_v2 VALUES
			('ses_aaa',NULL,'/work/a',1787674753933,NULL,NULL,NULL,NULL),
			('ses_bbb','chat','/work/b',1787675851208,'{"devCockpitSessionID":"11111111-2222-4333-8444-555555555555"}',NULL,NULL,NULL),
			('ses_kid','child','/work/a',1,NULL,'ses_aaa',NULL,NULL),
			('ses_old','archived','/work/a',1,NULL,NULL,5,NULL),
			('ses_fork','chat (fork #1)','/work/b',1,'{"devCockpitSessionID":"11111111-2222-4333-8444-555555555555"}',NULL,NULL,'ses_bbb')`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// The reader answers JSON row objects keyed by column name,
// TEXT as strings (never the driver's raw bytes), INTEGER as numbers and
// NULL as null, so the row decoders read it unchanged.
func TestDatabaseQueryAnswersTheColumnShape(t *testing.T) {
	query := databaseQuery(probeDB(t))
	out, err := query(listQuery)
	if err != nil {
		t.Fatalf("query failed: %v", err)
	}
	var rows []sessionRow
	if err := json.Unmarshal(out, &rows); err != nil {
		t.Fatalf("answer does not decode: %v\n%s", err, out)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %v, want the root sessions that are not archived", rows)
	}
	if rows[0].ID != "ses_bbb" || rows[0].Cockpit != "11111111-2222-4333-8444-555555555555" {
		t.Fatalf("newest row = %+v, want the mapped conversation first", rows[0])
	}
	if rows[1].ID != "ses_aaa" || rows[1].Cockpit != "" || rows[1].TimeUpdated != 1787674753933 {
		t.Fatalf("row = %+v", rows[1])
	}
	if rows[2].ID != "ses_fork" || rows[2].Cockpit != "" {
		t.Fatalf("row = %+v, want the fork without the cockpit id it copied", rows[2])
	}
	if named := parseRows(rows)[1]; named.Name != "coder-ses_aaa" {
		t.Fatalf("name = %q, want a session without a title listed as unnamed", named.Name)
	}
}

// The path is a read and nothing else: the connection pins read only, so a
// write is refused and can never touch opencode's store.
func TestDatabaseQueryCannotWrite(t *testing.T) {
	query := databaseQuery(probeDB(t))
	if _, err := query(`DELETE FROM session_v2`); err == nil {
		t.Fatal("a write has to be refused on the read-only path")
	}
	out, err := query(`SELECT count(*) AS n FROM session_v2`)
	if err != nil {
		t.Fatalf("count failed: %v", err)
	}
	if !strings.Contains(string(out), `"n":5`) {
		t.Fatalf("rows went missing: %s", out)
	}
}

// A missing database is an error, never a freshly created file: the caller's
// gate treats it as an empty store, and nothing on this path may leave a
// database behind that opencode did not make.
func TestDatabaseQueryRefusesAMissingDatabase(t *testing.T) {
	dir := t.TempDir()
	query := databaseQuery(filepath.Join(dir, dbFileName))
	if _, err := query(listQuery); err == nil {
		t.Fatal("a missing database has to answer an error")
	}
	if _, err := filepath.Glob(filepath.Join(dir, "*")); err != nil {
		t.Fatal(err)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(matches) != 0 {
		t.Fatalf("the read path left files behind: %v", matches)
	}
}
