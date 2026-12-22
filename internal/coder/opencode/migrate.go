package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
)

// opencode 2 carries the sessions of opencode 1 over in the background of any
// server, the oldest first, and goes on where the last server stopped (2.6.4).
// Until it is through, a session it did not reach is missing from session_v2,
// and one started under its id comes up empty. Two servers at it at once
// can write a session a second time and drop what was said in it since. So
// nothing of the cockpit starts an opencode process before one server carried
// everything over, and a session that still waits counts as there.
// TODO(v2.0.0): drop it, a released cockpit made its sessions with opencode 1.

// migrationKey is the row of the kv table that holds how far opencode came:
// the phase, completed at the end, and the last session carried over.
const migrationKey = "migration.v1-v2"

// migrationStall is how long the migration may stand still before it is given
// up on. It has no bound as a whole, a store of 3,000 sessions takes ten
// seconds. A var so a test does not wait it out.
var migrationStall = 2 * time.Minute

const storeTablesQuery = `SELECT name FROM sqlite_master WHERE type = 'table' AND name IN ('session','session_v2','kv')`

const migrationQuery = `SELECT json_extract(value,'$.phase') AS phase FROM kv WHERE key = '` + migrationKey + `'`

// waitingQuery lists the sessions of opencode 1 like listQuery does its own.
const waitingQuery = `SELECT s.id AS id, s.title AS title, s.directory AS directory, s.time_updated AS time_updated,` +
	` json_extract(s.metadata,'$.` + metadataKey + `') AS cockpit, 1 AS waiting` +
	` FROM session s WHERE s.parent_id IS NULL AND s.time_archived IS NULL`

// waitingBehindQuery leaves out what was carried over. The place of the
// migration decides that too, a session deleted since is not in session_v2
// either. Ids fall with time, so what waits is below it.
const waitingBehindQuery = waitingQuery +
	` AND NOT EXISTS (SELECT 1 FROM session_v2 v WHERE v.id = s.id)` +
	` AND coalesce(s.id < (SELECT json_extract(value,'$.cursor') FROM kv WHERE key = '` + migrationKey + `'), 1)`

// storeState is which session tables stand and whether sessions of opencode 1
// wait to be carried over.
type storeState struct {
	current bool
	waiting bool
}

func readStoreState(query func(sql string) ([]byte, error)) (storeState, error) {
	var tables []struct {
		Name string `json:"name"`
	}
	if err := queryRows(query, storeTablesQuery, &tables); err != nil {
		return storeState{}, err
	}
	var state storeState
	kv := false
	for _, table := range tables {
		switch table.Name {
		case "session":
			state.waiting = true
		case "session_v2":
			state.current = true
		case "kv":
			kv = true
		}
	}
	if !state.waiting || !kv {
		return state, nil
	}
	var phases []struct {
		Phase string `json:"phase"`
	}
	if err := queryRows(query, migrationQuery, &phases); err != nil {
		return storeState{}, err
	}
	state.waiting = len(phases) == 0 || phases[0].Phase != "completed"
	return state, nil
}

func queryRows(query func(sql string) ([]byte, error), sql string, rows any) error {
	out, err := query(sql)
	if err != nil {
		return err
	}
	return json.Unmarshal(out, rows)
}

// sessionsQuery lists every session of the store, empty for a store without
// a table to read.
func (s storeState) sessionsQuery() string {
	switch {
	case s.current && s.waiting:
		return "SELECT * FROM (" + listQuery + ") UNION ALL " + waitingBehindQuery
	case s.waiting:
		return waitingQuery
	case s.current:
		return listQuery
	}
	return ""
}

var migrating sync.Mutex

// migrateStore has opencode carry the sessions of opencode 1 over and returns
// once it is through, at once where none waits.
func migrateStore() error {
	migrating.Lock()
	defer migrating.Unlock()
	sessions := &sessionRepository{dataRoot: dataDir()}
	if _, ok := sessions.dbStamp(); !ok {
		return nil
	}
	state, err := readStoreState(databaseQuery(filepath.Join(sessions.dataRoot, dbFileName)))
	if err != nil || !state.waiting {
		return err
	}
	s, err := bootServe("")
	if err != nil {
		return err
	}
	defer s.stop()
	started := time.Now()
	if err := s.awaitMigration(); err != nil {
		return err
	}
	log.Printf("opencode: the sessions of version 1 were carried over in %s", time.Since(started).Round(time.Millisecond))
	return nil
}

// awaitMigration waits as long as the migration moves. A server that is busy
// with a long session answers late, only one that is gone or reports an error
// ends the wait before the stall does.
func (s *throwawayServe) awaitMigration() error {
	last, moved := "", time.Now()
	for time.Since(moved) < migrationStall {
		answer, err := s.migrationStatus()
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		if err == nil {
			var status struct {
				Status string `json:"status"`
				Error  string `json:"error"`
			}
			if err := json.Unmarshal(answer, &status); err != nil {
				return err
			}
			switch status.Status {
			case "completed":
				return nil
			case "error":
				return errors.New(strings.TrimSpace(status.Error))
			}
			if string(answer) != last {
				last, moved = string(answer), time.Now()
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("the migration stood still for %s", migrationStall)
}

// migrationStatus is the one answer without the {"data": ...} around it.
func (s *throwawayServe) migrationStatus() ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), serveCall)
	defer cancel()
	status, answer, err := s.call(ctx, http.MethodGet, "/api/experimental/migration/v1", nil)
	if err == nil && status != http.StatusOK {
		err = apiRefusal(status, answer)
	}
	return answer, err
}

// settled answers the session for a caller about to run opencode on it, once
// the store is carried over. A store that could not be read and a session that
// still waits are errors: opencode would go on under the id in an empty one.
// A migration that failed is none for any other session.
func (r *sessionRepository) settled(sessionID string) (storedSession, bool, error) {
	var failure error
	if r.migrate != nil {
		if failure = r.migrate(); failure != nil {
			log.Printf("opencode: the sessions of version 1 could not be carried over: %v", failure)
		}
	}
	stored, err := r.stored()
	if err != nil {
		log.Printf("opencode: the sessions could not be read: %v", err)
		return storedSession{}, false, errors.New("OpenCode's sessions could not be read. Try again.")
	}
	for _, s := range stored {
		if s.SessionID != sessionID && s.nativeID != sessionID {
			continue
		}
		if s.waiting {
			reason := ""
			if failure != nil {
				reason = failure.Error()
			}
			return storedSession{}, false, assistant.Quote(errors.New("OpenCode could not carry this session over from version 1."), reason)
		}
		return s, true, nil
	}
	return storedSession{}, false, nil
}
