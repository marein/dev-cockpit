package opencode

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/clirun"
)

func compactOf(events []assistant.Event) *assistant.CompactReport {
	for _, ev := range events {
		if ev.Kind == assistant.EventCompact {
			return ev.Compact
		}
	}
	return nil
}

// A compaction is no turn of opencode: it runs the cockpit's own helper on
// opencode's id of the session, behind the end of options, and never creates
// a session. It names the model a turn would, with the effort as its variant,
// and refuses a level the model lacks.
func TestACompactionRunsTheHelperOnTheNativeSession(t *testing.T) {
	r := testRunner(t)
	r.variants = func(model string) ([]string, bool, error) { return []string{"low", "high"}, true, nil }
	if _, ok := any(r).(assistant.EffortCompacting); ok {
		t.Fatal("opencode compacts at the chat's level, as every runner does that does not say otherwise")
	}
	for _, tc := range []struct {
		model, effort string
		flags         []string
	}{
		{"", "", nil},
		{"opencode/big-pickle", "", []string{"--model=opencode/big-pickle"}},
		{"opencode/big-pickle", "high", []string{"--model=opencode/big-pickle#high"}},
	} {
		cmd, err := r.CompactCommand(assistant.TurnRequest{SessionID: cockpitID, Resume: true, Workdir: t.TempDir(), Prompt: "ignored", Model: tc.model, Effort: tc.effort})
		if err != nil {
			t.Fatalf("command: %v", err)
		}
		want := append(append(append([]string{}, CompactHelper...), tc.flags...), "--", nativeID)
		if cmd.Name != clirun.Executable() || !slices.Equal(cmd.Args, want) {
			t.Fatalf("the compaction runs as %s %v, want %v", cmd.Name, cmd.Args, want)
		}
	}
	if _, err := r.CompactCommand(assistant.TurnRequest{SessionID: cockpitID, Resume: true, Workdir: t.TempDir(), Model: "opencode/big-pickle", Effort: "max"}); err == nil {
		t.Fatal("a level the model lacks has to be refused")
	}
	if _, err := r.CompactCommand(assistant.TurnRequest{SessionID: cockpitID, Workdir: t.TempDir()}); err == nil {
		t.Fatal("a session that does not exist has to be refused, never created")
	}
}

// A session an earlier turn left at a variant compacts at none once the pick
// is cleared, like the next turn would.
func TestAClearedPickCompactsWithoutTheVariantLeft(t *testing.T) {
	r := testRunner(t)
	plain := r.sessions.query
	r.sessions.query = func(sql string) ([]byte, error) {
		if strings.Contains(sql, "AS variant") {
			return []byte(`[{"provider":"opencode","model":"big-pickle","variant":"high"}]`), nil
		}
		return plain(sql)
	}
	cmd, err := r.CompactCommand(assistant.TurnRequest{SessionID: cockpitID, Resume: true, Workdir: t.TempDir()})
	if err != nil || !slices.Contains(cmd.Args, "--model=opencode/big-pickle") {
		t.Fatalf("the compaction runs as %v, %v", cmd.Args, err)
	}
}

// The server of a compaction is bound to loopback and gets its password
// through its environment, never on its command line.
func TestTheServerListensOnLoopbackBehindItsPassword(t *testing.T) {
	cmd := serveCommand(t.TempDir(), "secret-pass")
	argv := strings.Join(cmd.Args, " ")
	if argv != "opencode serve --stdio --hostname 127.0.0.1 --port 0" {
		t.Fatalf("the server runs as %s", argv)
	}
	if !slices.Contains(cmd.Env, "OPENCODE_PASSWORD=secret-pass") {
		t.Fatal("the password is not in the server's environment")
	}
}

// fakeServe is a server behind the password that answers a compaction the way
// opencode 2.6.4 does: the request comes back at once, the message stands in
// the session once it began, and wait returns when the session is idle. Every
// reading of the message takes the next of states, the last one stays, and an
// empty one is a message that is not there yet. It notes every call and stop.
type fakeServe struct {
	t      *testing.T
	states []string
	// refuse answers the request itself, wait runs in place of the wait.
	refuse http.HandlerFunc
	wait   http.HandlerFunc
	model  map[string]modelRef
	calls  []string
	stops  int
}

const compactionID = "msg_compaction"

func (f *fakeServe) start() (*throwawayServe, error) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "opencode" || pass != "one-time" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/plugin" {
			_, _ = io.WriteString(w, `{"data":[{"id":"models"}]}`)
			return
		}
		call := r.Method + " " + strings.Replace(r.URL.Path, "/session/"+nativeID, "/S", 1)
		f.calls = append(f.calls, call)
		switch call {
		case "POST /api/S/model":
			_ = json.NewDecoder(r.Body).Decode(&f.model)
			w.WriteHeader(http.StatusNoContent)
		case "POST /api/S/compact":
			if f.refuse != nil {
				f.refuse(w, r)
				return
			}
			_, _ = io.WriteString(w, `{"data":{"id":"`+compactionID+`","type":"compaction","delivery":"steer"}}`)
		case "POST /api/experimental/S/wait":
			if f.wait != nil {
				f.wait(w, r)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case "GET /api/S/message/" + compactionID:
			state := f.states[0]
			if len(f.states) > 1 {
				f.states = f.states[1:]
			}
			if state == "" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = io.WriteString(w, `{"data":`+state+`}`)
		default:
			// What opencode answers on a path it does not know.
			_, _ = io.WriteString(w, "<!doctype html>")
		}
	}))
	f.t.Cleanup(srv.Close)
	return &throwawayServe{base: srv.URL, password: "one-time", client: srv.Client(), end: func() { f.stops++ }}, nil
}

const (
	compactionRunning = `{"type":"compaction","status":"running","summary":""}`
	compactionDone    = `{"type":"compaction","status":"completed","summary":"## Objective"}`
)

func compactionFailed(kind, message string) string {
	return fmt.Sprintf(`{"type":"compaction","status":"failed","error":{"type":%q,"message":%q}}`, kind, message)
}

// compactWith compacts a session that holds one answer.
func compactWith(ctx context.Context, f *fakeServe, model string) compactionRecord {
	r := newRecord(f.t)
	r.step("stop", textPart("an answer"))
	return compactRecord(ctx, f, r, model)
}

func compactRecord(ctx context.Context, f *fakeServe, r *record, model string) compactionRecord {
	query := r.repository().query
	return compact(ctx, compactor{
		query: func(sql string) ([]byte, error) { return query(strings.ReplaceAll(sql, nativeID, recordSession)) },
		start: f.start,
	}, nativeID, model)
}

// The end of a compaction is read off its message, which may not stand yet or
// still run when a wait returns, and the server is stopped after it.
func TestACompactionEndsWithItsMessage(t *testing.T) {
	f := &fakeServe{t: t, states: []string{"", compactionRunning, compactionDone}}
	rec := compactWith(t.Context(), f, "")
	if rec.Outcome != compactApplied || rec.Error != "" || rec.SessionID != nativeID || f.stops != 1 {
		t.Fatalf("want the compaction applied, got %+v with %d stops", rec, f.stops)
	}
	round := []string{"POST /api/experimental/S/wait", "GET /api/S/message/" + compactionID}
	if want := slices.Concat([]string{"POST /api/S/compact"}, round, round, round); !slices.Equal(f.calls, want) {
		t.Fatalf("the server was asked %v, want %v", f.calls, want)
	}
}

// The model and its variant are the session's before it compacts.
func TestACompactionMovesTheSessionToThePickedModel(t *testing.T) {
	f := &fakeServe{t: t, states: []string{compactionDone}}
	if rec := compactWith(t.Context(), f, "opencode/big-pickle#high"); rec.Outcome != compactApplied {
		t.Fatalf("want the compaction applied, got %+v", rec)
	}
	if want := (modelRef{ProviderID: "opencode", ID: "big-pickle", Variant: "high"}); f.model["model"] != want || f.calls[0] != "POST /api/S/model" || f.calls[1] != "POST /api/S/compact" {
		t.Fatalf("the session was moved to %+v by %v", f.model, f.calls)
	}
}

// A session without an answer holds nothing to compact, and no server starts
// for it: an empty one, and one whose only turn failed before the model said
// anything. An answer that was stopped halfway, one before a failed turn and
// one opencode carried over from version 1 are answers.
func TestASessionWithoutAnAnswerHasNothingToCompact(t *testing.T) {
	const failed = `{"content":[],"finish":"error","error":{"type":"aborted","message":"Step interrupted"}}`
	for name, tc := range map[string]struct {
		write func(r *record)
		want  string
	}{
		"empty":        {func(*record) {}, compactNothing},
		"failed":       {func(r *record) { r.user("hi"); r.add("assistant", failed); r.idle("failed") }, compactNothing},
		"stopped":      {func(r *record) { r.user("hi"); r.add("assistant", failed, textPart("half an")) }, compactApplied},
		"failed later": {func(r *record) { r.step("stop", textPart("yes")); r.add("assistant", failed) }, compactApplied},
		"carried over": {func(r *record) {
			r.add("assistant", `{"content":[{"type":"text","text":"half"}],"error":{"type":"aborted","message":"Aborted"}}`)
		}, compactApplied},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRecord(t)
			tc.write(r)
			f := &fakeServe{t: t, states: []string{compactionDone}}
			rec := compactRecord(t.Context(), f, r, "")
			if rec.Outcome != tc.want || rec.Error != "" || (f.stops == 0) != (tc.want == compactNothing) {
				t.Fatalf("got %+v and %d stops", rec, f.stops)
			}
		})
	}
}

// opencode has nothing to compact right after a compaction and says so in an
// error of its own.
func TestACompactionRightAfterAnotherHasNothingToCompact(t *testing.T) {
	f := &fakeServe{t: t, states: []string{compactionFailed("compaction.unavailable", "Nothing to compact yet")}}
	if rec := compactWith(t.Context(), f, ""); rec.Outcome != compactNothing || rec.Error != "" || f.stops != 1 {
		t.Fatalf("want nothing to compact, got %+v and %d stops", rec, f.stops)
	}
}

// A compaction that did not go through says why, in opencode's words where it
// has some, and its server is stopped.
func TestAFailedCompactionSaysWhy(t *testing.T) {
	patience := compactStart
	compactStart = 100 * time.Millisecond
	t.Cleanup(func() { compactStart = patience })
	for name, tc := range map[string]struct {
		serve fakeServe
		want  string
	}{
		"the model": {fakeServe{states: []string{compactionFailed("provider.invalid-request", "The key is wrong.")}}, "The key is wrong."},
		"no words":  {fakeServe{states: []string{compactionFailed("provider.unknown", "")}}, "provider.unknown"},
		"refused": {fakeServe{refuse: func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"_tag":"SessionNotFoundError","message":"Session not found: ses_x"}`)
		}}, "Session not found: ses_x"},
		"a web page":  {fakeServe{refuse: func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<!doctype html>") }}, "opencode did not confirm the compaction."},
		"never begun": {fakeServe{states: []string{""}}, "opencode did not run the compaction."},
		"gone":        {fakeServe{wait: func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }}, "The opencode server ended before the compaction did."},
	} {
		t.Run(name, func(t *testing.T) {
			f := tc.serve
			f.t = t
			if rec := compactWith(t.Context(), &f, ""); rec.Outcome != "" || rec.Error != tc.want || f.stops != 1 {
				t.Fatalf("got %+v with %d stops, want %q", rec, f.stops, tc.want)
			}
		})
	}

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	hung := &fakeServe{t: t, wait: func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }}
	if rec := compactWith(ctx, hung, ""); rec.Outcome != "" || rec.Error != "It took longer than 15 minutes." || hung.stops != 1 {
		t.Fatalf("a hung compaction reads %+v with %d stops", rec, hung.stops)
	}
}

// The helper's record is the report the compaction ends with. It reports no
// context: the newest answer in the store is from before the compaction.
func TestTheCompactionRecordIsItsReport(t *testing.T) {
	for _, tc := range []struct {
		rec     compactionRecord
		outcome string
		reason  string
	}{
		{compactionRecord{Outcome: compactApplied}, assistant.CompactApplied, ""},
		{compactionRecord{Outcome: compactNothing}, assistant.CompactNothing, ""},
		{compactionRecord{Error: "BadRequest: Missing key"}, "", "BadRequest: Missing key"},
	} {
		tc.rec.Type, tc.rec.SessionID = compactRecordType, nativeID
		line, err := json.Marshal(tc.rec)
		if err != nil {
			t.Fatal(err)
		}
		r := usageRunner(t, []map[string]any{{"provider": "opencode", "model": "big-pickle", "tokens": 24396}})
		events := runTurn(t, r, string(line))
		report := compactOf(events)
		if report == nil || report.Outcome != tc.outcome || report.Reason != tc.reason {
			t.Fatalf("%s reads %+v in %+v", line, report, events)
		}
		for _, ev := range events {
			if ev.Kind == assistant.EventUsage || ev.Kind == assistant.EventError {
				t.Fatalf("%s sent %+v", line, ev)
			}
		}
	}
}

// The summary a compaction writes is the newest message, and what it took in
// is the conversation it summarized: the reading and the model of the
// compaction come from the answer before it.
func TestTheSummaryIsNoReading(t *testing.T) {
	r := newRecord(t)
	r.add("assistant", `{"model":{"id":"older","providerID":"opencode"},"tokens":{"input":5,"cache":{"read":0,"write":0}}}`)
	r.add("assistant", `{"model":{"id":"big-pickle","providerID":"opencode","variant":"default"},"finish":"stop","tokens":{"input":20000,"output":40,"cache":{"read":4396,"write":0}}}`)
	r.idle("succeeded")
	r.add("compaction", `{"status":"completed","model":{"id":"big-pickle","providerID":"opencode"},"summary":"So far."}`)
	out, err := r.repository().query(fmt.Sprintf(usageQuery, recordSession))
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Tokens   int    `json:"tokens"`
	}
	if err := json.Unmarshal(out, &rows); err != nil || len(rows) != 1 || rows[0].Tokens != 24396 || rows[0].Provider != "opencode" || rows[0].Model != "big-pickle" {
		t.Fatalf("the reading is %s", out)
	}
}
