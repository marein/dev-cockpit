package antigravity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/clirun"
)

func TestACompactionRunsTheHelperOnAgysOwnID(t *testing.T) {
	r, root := testRunner(t)
	var _ assistant.Compactor = r
	if _, err := r.sessions.assistant.minted(cockpitID, agyID); err != nil {
		t.Fatal(err)
	}
	writeTranscript(t, root, agyID, userDate, answerDate)

	cmd, err := r.CompactCommand(assistant.TurnRequest{SessionID: cockpitID, Resume: true, Model: "gemini-4-hydrogen-low", Prompt: "ignored"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"antigravity", "session-compact", "--model=gemini-4-hydrogen-low", "--", agyID}
	if cmd.Name != clirun.Executable() || !slices.Equal(cmd.Args, want) {
		t.Fatalf("command = %s %v, want %v", cmd.Name, cmd.Args, want)
	}
	cmd, err = r.CompactCommand(assistant.TurnRequest{SessionID: cockpitID, Resume: true})
	if err != nil || !slices.Equal(cmd.Args, []string{"antigravity", "session-compact", "--", agyID}) {
		t.Fatalf("without a model: %v, %v", cmd.Args, err)
	}
	if _, err := r.CompactCommand(assistant.TurnRequest{SessionID: cockpitID}); err == nil {
		t.Fatal("a session to create is no compaction")
	}
	if _, err := r.CompactCommand(assistant.TurnRequest{SessionID: "--last", Resume: true}); err == nil {
		t.Fatal("an id agy never mints is refused")
	}
	r.signedOut = func() bool { return true }
	if _, err := r.CompactCommand(assistant.TurnRequest{SessionID: cockpitID, Resume: true}); !errors.Is(err, assistant.ErrNotLoggedIn) {
		t.Fatalf("signed out = %v", err)
	}
}

func TestCompactingSpeaksTheACPProtocol(t *testing.T) {
	answer := func(lines ...string) io.Reader { return strings.NewReader(strings.Join(lines, "\n") + "\n") }
	commands := func(session string, names ...string) string {
		list := make([]map[string]string, len(names))
		for i, name := range names {
			list[i] = map[string]string{"name": name}
		}
		b, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"method":  "session/update",
			"params": map[string]any{
				"sessionId": session,
				"update": map[string]any{
					"sessionUpdate":     "available_commands_update",
					"availableCommands": list,
				},
			},
		})
		return string(b)
	}

	var sent bytes.Buffer
	err := compactOver(&sent, answer(
		`{"jsonrpc":"2.0","id":0,"result":{"protocolVersion":1}}`,
		`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"`+agyID+`","update":{"sessionUpdate":"user_message_chunk"}}}`,
		`{"jsonrpc":"2.0","id":1,"result":{"sessionId":"`+agyID+`"}}`,
		commands(firstID, "plan"),
		commands(agyID, "goal", "compact"),
		`{"jsonrpc":"2.0","id":2,"result":{}}`,
		`{"jsonrpc":"2.0","id":3,"result":{"stopReason":"end_turn"}}`,
	), nil, agyID, "/tmp/ws", "gemini-4-hydrogen-low", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var requests []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(sent.String()), "\n") {
		var req map[string]any
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			t.Fatalf("request is not one JSON line: %q", line)
		}
		requests = append(requests, req)
	}
	if len(requests) != 4 || requests[0]["method"] != "initialize" || requests[1]["method"] != "session/load" || requests[2]["method"] != "session/set_model" || requests[3]["method"] != "session/prompt" {
		t.Fatalf("requests = %v", requests)
	}
	loadParams := requests[1]["params"].(map[string]any)
	if loadParams["sessionId"] != agyID || loadParams["cwd"] != "/tmp/ws" {
		t.Fatalf("load params = %v", loadParams)
	}
	modelParams := requests[2]["params"].(map[string]any)
	if modelParams["sessionId"] != agyID || modelParams["modelId"] != "gemini-4-hydrogen-low" {
		t.Fatalf("set_model params = %v", modelParams)
	}
	promptParams := requests[3]["params"].(map[string]any)
	items := promptParams["prompt"].([]any)
	firstPrompt := items[0].(map[string]any)
	if promptParams["sessionId"] != agyID || len(items) != 1 || firstPrompt["type"] != "text" || firstPrompt["text"] != "/compact" {
		t.Fatalf("prompt params = %v", promptParams)
	}

	sent.Reset()
	err = compactOver(&sent, answer(
		`{"jsonrpc":"2.0","id":0,"result":{"protocolVersion":1}}`,
		commands(agyID, "compact"),
		`{"jsonrpc":"2.0","id":1,"result":{"sessionId":"`+agyID+`"}}`,
		`{"jsonrpc":"2.0","id":2,"result":{"stopReason":"end_turn"}}`,
	), nil, agyID, "/tmp/ws", "", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sent.String(), "session/set_model") {
		t.Fatalf("without a model set_model should not be sent: %s", sent.String())
	}

	sent.Reset()
	err = compactOver(&sent, answer(
		`{"jsonrpc":"2.0","id":0,"result":{"protocolVersion":1}}`,
		`{"jsonrpc":"2.0","id":1,"result":{"sessionId":"`+agyID+`"}}`,
		commands(agyID, "goal", "plan"),
	), nil, agyID, "/tmp/ws", "gemini-4-hydrogen-low", time.Second)
	if err == nil || err.Error() != "agy did not advertise /compact." {
		t.Fatalf("missing compact command: %v", err)
	}
	if strings.Contains(sent.String(), "session/prompt") || strings.Contains(sent.String(), "session/set_model") {
		t.Fatalf("must not send prompt without compact command: %s", sent.String())
	}

	sent.Reset()
	err = compactOver(&sent, answer(
		`{"jsonrpc":"2.0","id":0,"result":{"protocolVersion":1}}`,
		`{"jsonrpc":"2.0","id":1,"result":{"sessionId":"`+agyID+`"}}`,
		commands(agyID, "compact"),
		`{"jsonrpc":"2.0","id":2,"error":{"code":-32602,"message":"Unknown model ID: no-such-model"}}`,
	), nil, agyID, "/tmp/ws", "no-such-model", time.Second)
	if err == nil || err.Error() != "Unknown model ID: no-such-model" {
		t.Fatalf("set_model error: %v", err)
	}
	if strings.Contains(sent.String(), "session/prompt") {
		t.Fatalf("must not send prompt after set_model error: %s", sent.String())
	}

	for name, tc := range map[string]struct {
		lines []string
		want  string
	}{
		"load auth error": {
			[]string{`{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"Authentication required"}}`},
			"Authentication required",
		},
		"eof before commands": {
			[]string{`{"jsonrpc":"2.0","id":1,"result":{"sessionId":"` + agyID + `"}}`},
			errACPEnded.Error(),
		},
		"prompt error": {
			[]string{
				`{"jsonrpc":"2.0","id":1,"result":{"sessionId":"` + agyID + `"}}`,
				commands(agyID, "compact"),
				`{"jsonrpc":"2.0","id":2,"error":{"code":-32000,"message":"Compaction failed: the summary was too long."}}`,
			},
			"Compaction failed: the summary was too long.",
		},
		"cancelled": {
			[]string{
				`{"jsonrpc":"2.0","id":1,"result":{"sessionId":"` + agyID + `"}}`,
				commands(agyID, "compact"),
				`{"jsonrpc":"2.0","id":2,"result":{"stopReason":"cancelled"}}`,
			},
			"agy cancelled the compaction.",
		},
		"refusal stop reason": {
			[]string{
				`{"jsonrpc":"2.0","id":1,"result":{"sessionId":"` + agyID + `"}}`,
				commands(agyID, "compact"),
				`{"jsonrpc":"2.0","id":2,"result":{"stopReason":"refusal"}}`,
			},
			"agy ended the compaction with refusal.",
		},
		"empty stop reason": {
			[]string{
				`{"jsonrpc":"2.0","id":1,"result":{"sessionId":"` + agyID + `"}}`,
				commands(agyID, "compact"),
				`{"jsonrpc":"2.0","id":2,"result":{}}`,
			},
			"agy ended the compaction without finishing the turn.",
		},
		"eof before prompt ends": {
			[]string{
				`{"jsonrpc":"2.0","id":1,"result":{"sessionId":"` + agyID + `"}}`,
				commands(agyID, "compact"),
			},
			errACPEnded.Error(),
		},
	} {
		lines := append([]string{`{"jsonrpc":"2.0","id":0,"result":{"protocolVersion":1}}`}, tc.lines...)
		if err := compactOver(io.Discard, answer(lines...), nil, agyID, "/tmp/ws", "", time.Second); err == nil || err.Error() != tc.want {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}

	pr, pw := io.Pipe()
	go func() {
		_, _ = io.WriteString(pw, `{"jsonrpc":"2.0","id":0,"result":{"protocolVersion":1}}`+"\n")
		_, _ = io.WriteString(pw, `{"jsonrpc":"2.0","id":1,"result":{"sessionId":"`+agyID+`"}}`+"\n")
	}()
	err = compactOver(io.Discard, pr, func() { _ = pw.Close() }, agyID, "/tmp/ws", "", 30*time.Millisecond)
	if err == nil || err.Error() != "agy did not advertise /compact." {
		t.Fatalf("commands wait timeout = %v", err)
	}
}

func TestCompactChecksTranscriptAndCheckpoint(t *testing.T) {
	_, root, _ := testRepository(t)
	checkpoint := `{"step_index":6,"source":"SYSTEM","type":"CHECKPOINT","status":"DONE","content":"# Summary"}`
	canceledCheckpoint := `{"step_index":7,"source":"SYSTEM","type":"CHECKPOINT","status":"CANCELED","content":""}`
	appendStep := func(line string) {
		t.Helper()
		path, err := transcriptPath(root, agyID)
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		if _, err := f.WriteString(line + "\n"); err != nil {
			t.Fatal(err)
		}
	}

	talked := 0
	writeCP := true
	c := compactor{
		root:      root,
		workdir:   "/tmp/ws",
		signedOut: func() bool { return false },
		talk: func(ctx context.Context, workdir string, talk func(w io.Writer, r io.Reader, stop func()) error) error {
			talked++
			if writeCP {
				appendStep(checkpoint)
			}
			return nil
		},
	}

	writeTranscript(t, root, agyID, userDate)
	if rec := compact(context.Background(), c, agyID, ""); rec.Outcome != compactNothing || rec.Error != "" || talked != 0 {
		t.Fatalf("without an answer: %+v talked=%d", rec, talked)
	}

	writeTranscript(t, root, agyID, userDate, answerDate)
	if rec := compact(context.Background(), c, agyID, ""); rec.Outcome != compactApplied || rec.Error != "" || talked != 1 {
		t.Fatalf("after an answer: %+v talked=%d", rec, talked)
	}

	if rec := compact(context.Background(), c, agyID, ""); rec.Outcome != compactNothing || rec.Error != "" || talked != 1 {
		t.Fatalf("right after checkpoint: %+v talked=%d", rec, talked)
	}

	appendStep(answerDate)
	writeCP = false
	if rec := compact(context.Background(), c, agyID, ""); rec.Outcome != "" || rec.Error != "agy wrote no checkpoint for the compaction." {
		t.Fatalf("missing checkpoint: %+v", rec)
	}

	appendStep(canceledCheckpoint)
	if rec := compact(context.Background(), c, agyID, ""); rec.Outcome != "" || rec.Error != "agy wrote no checkpoint for the compaction." {
		t.Fatalf("canceled checkpoint should not count: %+v", rec)
	}

	c.signedOut = func() bool { return true }
	beforeTalked := talked
	if rec := compact(context.Background(), c, agyID, ""); rec.Outcome != "" || !assistant.LooksLikeLogin(rec.Error) || talked != beforeTalked {
		t.Fatalf("signed out: %+v talked=%d", rec, talked)
	}
	c.signedOut = func() bool { return false }

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if rec := compact(ctx, c, agyID, ""); rec.Outcome != "" || rec.Error != "It took longer than 15 minutes." {
		t.Fatalf("timeout: %+v", rec)
	}

	if rec := compact(context.Background(), c, firstID, ""); rec.Outcome != "" || !strings.Contains(rec.Error, "could not be read") {
		t.Fatalf("missing transcript: %+v", rec)
	}
	if rec := compact(context.Background(), c, "--last", ""); rec.Outcome != "" || rec.Error == "" {
		t.Fatalf("invalid id: %+v", rec)
	}
}

func TestTheHelpersRecordIsTheCompactionsReport(t *testing.T) {
	r, _ := testRunner(t)
	if _, err := r.sessions.assistant.minted(cockpitID, agyID); err != nil {
		t.Fatal(err)
	}
	for payload, want := range map[string]*assistant.CompactReport{
		`"outcome":"applied"`: {Outcome: assistant.CompactApplied},
		`"outcome":"nothing"`: {Outcome: assistant.CompactNothing},
		`"error":"Compaction failed: the summary was too long."`: {Reason: "Compaction failed: the summary was too long."},
		`"error":"It took longer than 15 minutes."`:              {Reason: "It took longer than 15 minutes."},
	} {
		line := `{"event":"compaction","conversation_id":"` + agyID + `",` + payload + `}`
		events, err := parse(t, r, cockpitID, line)
		if err != nil {
			t.Fatalf("%s: err = %v", payload, err)
		}
		if len(events) != 1 || events[0].Kind != assistant.EventCompact || *events[0].Compact != *want {
			t.Fatalf("%s: events = %+v", payload, events)
		}
	}

	_, err := parse(t, r, cockpitID, `{"event":"compaction","conversation_id":"`+agyID+`","error":"Unknown model ID: no-such-model"}`)
	var ref *assistant.Refusal
	if !errors.As(err, &ref) || ref.Kind != assistant.RefusalUnknownModel || ref.Model != "no-such-model" {
		t.Fatalf("unknown model error = %v", err)
	}

	for _, msg := range []string{"Authentication required", assistant.ErrNotLoggedIn.Error()} {
		line, _ := json.Marshal(compactionRecord{Event: compactRecordEvent, ConversationID: agyID, Error: msg})
		if _, err := parse(t, r, cockpitID, string(line)); !errors.Is(err, assistant.ErrNotLoggedIn) {
			t.Fatalf("login error %q = %v", msg, err)
		}
	}

	if _, err := parse(t, r, cockpitID, `{"event":"compaction","conversation_id":"`+firstID+`","outcome":"applied"}`); err == nil || !strings.Contains(err.Error(), "different conversation") {
		t.Fatalf("wrong conversation = %v", err)
	}
}

func TestOverACPSurfacesStderrWhenProcessExitsEarly(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf 'Error: not signed in\\n' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "agy"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	err := overACP(context.Background(), dir, func(w io.Writer, r io.Reader, stop func()) error {
		return compactOver(w, r, stop, agyID, dir, "", time.Second)
	})
	if err == nil || err.Error() != "Error: not signed in" {
		t.Fatalf("early exit err = %v", err)
	}
}

type failAfterWriter struct {
	allow int
	err   error
}

func (f *failAfterWriter) Write(p []byte) (int, error) {
	if f.allow > 0 {
		f.allow--
		return len(p), nil
	}
	return 0, f.err
}

type writeSpy struct {
	w   io.Writer
	err error
}

func (s *writeSpy) Write(p []byte) (int, error) {
	n, err := s.w.Write(p)
	s.err = err
	return n, err
}

func TestCompactOverMapsWriteErrorsToACPEnded(t *testing.T) {
	initReply := `{"jsonrpc":"2.0","id":0,"result":{"protocolVersion":1}}` + "\n"
	for name, tc := range map[string]struct {
		allow int
		reply string
		err   error
	}{
		"epipe on initialize":         {allow: 0, err: syscall.EPIPE},
		"closed pipe on initialize":   {allow: 0, err: io.ErrClosedPipe},
		"epipe on session load":       {allow: 1, reply: initReply, err: syscall.EPIPE},
		"closed pipe on session load": {allow: 1, reply: initReply, err: io.ErrClosedPipe},
	} {
		err := compactOver(&failAfterWriter{allow: tc.allow, err: tc.err}, strings.NewReader(tc.reply), nil, agyID, "/tmp/ws", "", time.Second)
		if !errors.Is(err, errACPEnded) {
			t.Errorf("%s: err = %v, want %v", name, err, errACPEnded)
		}
	}
}

func TestOverACPEarlyExitBrokenPipe(t *testing.T) {
	runExited := func(t *testing.T, ctx context.Context, script string, beforeWrite func()) (error, error) {
		t.Helper()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "agy"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir)
		var spy *writeSpy
		err := overACP(ctx, dir, func(w io.Writer, r io.Reader, stop func()) error {
			// Wait for the child to exit so the first write hits a broken pipe.
			_, _ = io.ReadAll(r)
			if beforeWrite != nil {
				beforeWrite()
			}
			spy = &writeSpy{w: w}
			return compactOver(spy, r, stop, agyID, dir, "", time.Second)
		})
		return err, spy.err
	}

	t.Run("surfaces login stderr and parser classifies it", func(t *testing.T) {
		script := "#!/bin/sh\nexec <&-\nprintf 'Error: authentication required\\n' >&2\nexit 1\n"
		acpErr, writeErr := runExited(t, context.Background(), script, nil)
		if !errors.Is(writeErr, syscall.EPIPE) {
			t.Fatalf("write err = %v, want EPIPE", writeErr)
		}
		if acpErr == nil || acpErr.Error() != "Error: authentication required" {
			t.Fatalf("overACP err = %v, want stderr login line", acpErr)
		}
		r, _ := testRunner(t)
		if _, err := r.sessions.assistant.minted(cockpitID, agyID); err != nil {
			t.Fatal(err)
		}
		line, err := json.Marshal(compactionRecord{Event: compactRecordEvent, ConversationID: agyID, Error: acpErr.Error()})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := parse(t, r, cockpitID, string(line)); !errors.Is(err, assistant.ErrNotLoggedIn) {
			t.Fatalf("parser err = %v, want ErrNotLoggedIn", err)
		}
	})

	t.Run("falls back to errACPEnded when stderr is empty", func(t *testing.T) {
		script := "#!/bin/sh\nexec <&-\nexit 1\n"
		acpErr, writeErr := runExited(t, context.Background(), script, nil)
		if !errors.Is(writeErr, syscall.EPIPE) {
			t.Fatalf("write err = %v, want EPIPE", writeErr)
		}
		if !errors.Is(acpErr, errACPEnded) || acpErr.Error() != "agy ended before the compaction did." {
			t.Fatalf("overACP err = %v, want %v", acpErr, errACPEnded)
		}
	})

	t.Run("keeps errACPEnded when context is cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		script := "#!/bin/sh\nexec <&-\nprintf 'Error: authentication required\\n' >&2\nexit 1\n"
		acpErr, writeErr := runExited(t, ctx, script, cancel)
		if !errors.Is(writeErr, syscall.EPIPE) {
			t.Fatalf("write err = %v, want EPIPE", writeErr)
		}
		if !errors.Is(acpErr, errACPEnded) {
			t.Fatalf("overACP err = %v, want %v", acpErr, errACPEnded)
		}
	})
}
