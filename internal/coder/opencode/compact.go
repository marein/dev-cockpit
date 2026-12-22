package opencode

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/clirun"
)

// No turn compacts an opencode session (verified on 2.6.4): `/compact` as the
// message of `opencode run` reaches the model as words. A server does, on
// `POST /api/session/{id}/compact`, which answers at once and runs the summary
// on the session's own model and variant. So a compaction runs CompactHelper, a
// command of the cockpit's own binary, detached like a turn: it boots a
// throwaway server, asks it, waits for the end, stops it and writes one record
// of how it went, which the runner's parser reads like any turn's output. A
// restart or an update of the cockpit leaves it running and picks its record
// up.
//
// A compaction that failed, was stopped or was killed with its server costs
// the next turn nothing: opencode passes over it and answers (2.6.4).

// CompactHelper is the argv of that command behind the binary. Its names stand
// in the command line of a running compaction, so they never change.
var CompactHelper = []string{"opencode", "session-compact"}

// compactPatience bounds one compaction. A short session takes seconds, a
// long one a minute or more; a server that has not ended it by then hangs,
// and is stopped.
const compactPatience = 15 * time.Minute

// compactStart is how long after the request an idle server may still show no
// end of the compaction. A var so a test does not wait it out.
var compactStart = 20 * time.Second

// compactRecordType is the type of the record the helper writes, and the
// outcomes it names.
const (
	compactRecordType = "compaction"
	compactApplied    = "applied"
	compactNothing    = "nothing"
)

type compactionRecord struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionID"`
	Outcome   string `json:"outcome,omitempty"`
	Error     string `json:"error,omitempty"`
}

// CompactCommand runs CompactHelper on opencode's own id of the session, never
// one it would have to create, at the model and the effort a turn would run on.
func (r *runner) CompactCommand(req assistant.TurnRequest) (assistant.Command, error) {
	if !req.Resume {
		return assistant.Command{}, errors.New("The conversation session does not exist.")
	}
	stored, ok, err := r.sessions.settled(req.SessionID)
	if err != nil {
		return assistant.Command{}, err
	}
	if !ok {
		return assistant.Command{}, errors.New("The conversation session does not exist.")
	}
	native, err := validSessionID(stored.nativeID)
	if err != nil {
		return assistant.Command{}, err
	}
	if err := variantEfforts(r.variants).CheckTurn(req.Model, req.Effort); err != nil {
		return assistant.Command{}, err
	}
	self := clirun.Executable()
	if self == "" {
		return assistant.Command{}, errors.New("The cockpit could not find its own binary.")
	}
	args := append([]string{}, CompactHelper...)
	if model := r.turnModel(req, native); model != "" {
		args = append(args, "--model="+model)
	}
	args = append(args, "--", native)
	return assistant.Command{Name: self, Args: args}, nil
}

// CompactSession is the body of CompactHelper: it compacts one session through
// a throwaway server in the directory it runs in, the session's own, and
// writes how it went as one record on out. The model is opencode's own form,
// provider/model#variant, empty to stay on the session's. It answers the exit
// code, zero whenever the record went out.
func CompactSession(sessionID, model string, out io.Writer) int {
	workdir, err := os.Getwd()
	rec := compactionRecord{Type: compactRecordType, SessionID: sessionID}
	if err != nil {
		rec.Error = err.Error()
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), compactPatience)
		rec = compact(ctx, compactor{
			query: databaseQuery(filepath.Join(dataDir(), dbFileName)),
			start: func() (*throwawayServe, error) { return startServe(workdir) },
		}, sessionID, model)
		cancel()
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return 1
	}
	if _, err := fmt.Fprintf(out, "%s\n", line); err != nil {
		return 1
	}
	return 0
}

type compactor struct {
	query func(sql string) ([]byte, error)
	start func() (*throwawayServe, error)
}

// answeredQuery finds one answer of a session. A turn that failed before the
// model said anything leaves an assistant message too, with an error and
// without a part, and that is no answer. A session of opencode 1 keeps its
// parts in the message.
const answeredQuery = `SELECT m.id AS answer FROM session_message m WHERE m.session_id = '%s' AND m.type = 'assistant'` +
	` AND (json_extract(m.data,'$.error') IS NULL` +
	` OR json_array_length(m.data,'$.content') > 0` +
	` OR EXISTS (SELECT 1 FROM session_part p WHERE p.message_id = m.id)) LIMIT 1`

// compact has a server compact the session. A session without an answer holds
// nothing to compact, and no server starts for it. The server is stopped before
// this returns, whatever happened, which also ends a compaction that took too
// long.
func compact(ctx context.Context, c compactor, sessionID, model string) compactionRecord {
	rec := compactionRecord{Type: compactRecordType, SessionID: sessionID}
	native, err := validSessionID(sessionID)
	if err != nil {
		rec.Error = err.Error()
		return rec
	}
	pick, err := parseModel(model)
	if err != nil {
		rec.Error = err.Error()
		return rec
	}
	var answers []struct{}
	if err := queryRows(c.query, fmt.Sprintf(answeredQuery, native), &answers); err != nil {
		rec.Error = "opencode's store could not be read: " + err.Error()
		return rec
	}
	if len(answers) == 0 {
		rec.Outcome = compactNothing
		return rec
	}
	s, err := c.start()
	if err != nil {
		rec.Error = err.Error()
		return rec
	}
	defer s.stop()
	rec.Outcome, err = s.compact(ctx, native, pick)
	switch {
	case ctx.Err() != nil:
		rec.Outcome, rec.Error = "", fmt.Sprintf("It took longer than %d minutes.", int(compactPatience.Minutes()))
	case err != nil:
		rec.Error = err.Error()
	}
	return rec
}

// compactionMessage is a compaction as the session lists it. It stands there
// under the id the request was answered with once the server begins it.
type compactionMessage struct {
	Status string `json:"status"`
	Error  struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// compact asks for the compaction and waits for its end. A compaction waits in
// the session's inbox until the directory is loaded, and one stopped there
// would run ahead of the next message, so the directory loads first.
func (s *throwawayServe) compact(ctx context.Context, native string, pick *modelRef) (string, error) {
	if err := s.settle(ctx); err != nil {
		log.Printf("opencode compaction: %v, asking anyway", err)
	}
	session := "/session/" + native
	if pick != nil {
		if _, err := s.post(ctx, "/api"+session+"/model", map[string]any{"model": pick}, http.StatusNoContent); err != nil {
			return "", err
		}
	}
	answer, err := s.post(ctx, "/api"+session+"/compact", map[string]any{}, http.StatusOK)
	if err != nil {
		return "", err
	}
	var asked struct {
		ID string `json:"id"`
	}
	if readData(answer, &asked) != nil {
		return "", errors.New("opencode did not confirm the compaction.")
	}
	id, err := validSessionID(asked.ID)
	if err != nil {
		return "", errors.New("opencode did not confirm the compaction.")
	}
	for began := time.Now(); ; {
		if _, err := s.post(ctx, "/api/experimental"+session+"/wait", nil, http.StatusNoContent); err != nil {
			return "", err
		}
		message, err := s.compactionMessage(ctx, "/api"+session+"/message/"+id)
		if err != nil {
			return "", err
		}
		switch message.Status {
		case "completed":
			return compactApplied, nil
		case "failed":
			if message.Error.Type == "compaction.unavailable" {
				return compactNothing, nil
			}
			return "", errors.New(cmp.Or(strings.TrimSpace(message.Error.Message), message.Error.Type, "opencode wrote no summary."))
		}
		if time.Since(began) > compactStart {
			return "", errors.New("opencode did not run the compaction.")
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// compactionMessage reads the compaction, without a status while it waits.
func (s *throwawayServe) compactionMessage(ctx context.Context, path string) (compactionMessage, error) {
	var message compactionMessage
	status, answer, err := s.call(ctx, http.MethodGet, path, nil)
	switch {
	case err != nil:
		return message, errServerGone
	case status == http.StatusNotFound:
		return message, nil
	case status != http.StatusOK:
		return message, apiRefusal(status, answer)
	}
	return message, readData(answer, &message)
}

// errServerGone stands for the client's own error, which names nothing but
// the address of a server that is gone.
var errServerGone = errors.New("The opencode server ended before the compaction did.")

func (s *throwawayServe) post(ctx context.Context, path string, payload any, want int) ([]byte, error) {
	status, answer, err := s.call(ctx, http.MethodPost, path, payload)
	if err != nil {
		return nil, errServerGone
	}
	if status != want {
		return nil, apiRefusal(status, answer)
	}
	return answer, nil
}

// readCompaction turns the helper's record into the report of the compaction.
func (p *parser) readCompaction(line []byte) {
	var rec compactionRecord
	if err := json.Unmarshal(line, &rec); err != nil {
		p.skipUnreadable(line, err)
		return
	}
	p.compacted = true
	report := &assistant.CompactReport{Reason: rec.Error}
	switch rec.Outcome {
	case compactApplied:
		report.Outcome = assistant.CompactApplied
	case compactNothing:
		report.Outcome = assistant.CompactNothing
	}
	p.events <- assistant.Event{Kind: assistant.EventCompact, Compact: report}
}
