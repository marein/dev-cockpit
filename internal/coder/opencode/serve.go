package opencode

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/marein/dev-cockpit/internal/clirun"
)

// serveBoot is how long a throwaway server may take to answer at all.
const serveBoot = 20 * time.Second

// serveSettle is how long a server that answers may take to load its
// plugins, the bound opencode's own CLI waits under.
const serveSettle = 5 * time.Second

// serveCall bounds one short call of a server.
const serveCall = 5 * time.Second

// deletePatience bounds the delete of one session, a long one has thousands
// of rows.
const deletePatience = 30 * time.Second

// serveAnswerBytes bounds what is read of one answer of the server. A list of
// 515 models is half a megabyte (2.6.4).
const serveAnswerBytes = 16 << 20

// serveLoad has one server at a time load a directory. A server that finds the
// host out of inotify instances can hang for good while it loads, which no TERM
// ends (2.6.4), and each takes some of its own. Several at once load fine while
// instances are free.
var serveLoad sync.Mutex

// throwawayServe is one short lived private `opencode serve`, the only
// surface for what neither the TUI nor `opencode run` can do, and never the
// background service opencode's other commands share. It runs in the working
// directory of the session it serves, bound to loopback and locked with a one
// time password, because an unsecured port, however briefly, is an open API
// to everything the account can do. The password lives in this process and
// the server's environment alone.
type throwawayServe struct {
	base     string
	password string
	client   *http.Client
	// end stops the server process, see stopProcess.
	end func()
}

// serveCommand is the server process, started the way opencode starts the
// one behind its own --standalone: --stdio has it print its address once it
// listens and exit when its stdin ends. An empty workdir is the cockpit's own.
func serveCommand(workdir, password string) *exec.Cmd {
	cmd := exec.Command("opencode", "serve", "--stdio", "--hostname", "127.0.0.1", "--port", "0")
	cmd.Dir = workdir
	cmd.Env = append(os.Environ(), "OPENCODE_PASSWORD="+password)
	return cmd
}

// startServe boots a server in workdir once the store is carried over, see
// migrate.go. A migration that fails costs the sessions it did not reach alone.
func startServe(workdir string) (*throwawayServe, error) {
	if err := migrateStore(); err != nil {
		log.Printf("opencode: the sessions of version 1 could not be carried over: %v", err)
	}
	return bootServe(workdir)
}

// bootServe boots a server in workdir and waits until it listens. The caller
// stops it, a server that never listened is stopped here. It dies with the
// process that starts it, the compaction helper or the cockpit: a starter that
// is killed or restarted never reaches its deferred stop, and a server left
// behind keeps an open port and finishes a compaction the thread calls failed.
func bootServe(workdir string) (*throwawayServe, error) {
	password, err := oneTimePassword()
	if err != nil {
		return nil, err
	}
	cmd := serveCommand(workdir, password)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	release := clirun.DiesWithParent(cmd)
	if err := cmd.Start(); err != nil {
		release()
		return nil, err
	}
	end := func() {
		_ = stdin.Close()
		stopProcess(cmd)
		release()
	}
	base, err := awaitAddress(stdout, serveBoot)
	if err != nil {
		end()
		return nil, fmt.Errorf("the opencode server did not start: %w", err)
	}
	return &throwawayServe{base: base, password: password, client: &http.Client{}, end: end}, nil
}

func (s *throwawayServe) stop() {
	if s.end != nil {
		s.end()
	}
}

// awaitAddress reads the address off the server's first line and keeps
// draining its output after it, so the server never blocks on a full pipe.
func awaitAddress(stdout io.Reader, patience time.Duration) (string, error) {
	first := make(chan []byte, 1)
	go func() {
		out := bufio.NewReader(stdout)
		line, _ := out.ReadSlice('\n')
		first <- bytes.Clone(line)
		_, _ = io.Copy(io.Discard, out)
	}()
	select {
	case line := <-first:
		var ready struct {
			URL string `json:"url"`
		}
		if json.Unmarshal(line, &ready) != nil || !strings.HasPrefix(ready.URL, "http://127.0.0.1:") {
			return "", errors.New("it named no address")
		}
		return ready.URL, nil
	case <-time.After(patience):
		return "", errors.New("it did not answer in time")
	}
}

// settle waits until the server has loaded its plugins, the way opencode's
// own `models` does. Its model list is empty before that.
func (s *throwawayServe) settle(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, serveSettle)
	defer cancel()
	for {
		var plugins []json.RawMessage
		if err := s.get(ctx, "/api/plugin", &plugins); err != nil {
			return err
		}
		if len(plugins) > 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("the opencode server loaded no plugins")
		case <-time.After(25 * time.Millisecond):
		}
	}
}

// get reads the data of one API answer into out.
func (s *throwawayServe) get(ctx context.Context, path string, out any) error {
	status, answer, err := s.call(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return apiRefusal(status, answer)
	}
	return readData(answer, out)
}

// readData opens the {"data": ...} every API answer is wrapped in.
func readData(answer []byte, out any) error {
	var wrapped struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(answer, &wrapped); err != nil {
		return err
	}
	return json.Unmarshal(wrapped.Data, out)
}

// apiRefusal is a refused call in opencode's own words, and by its status where
// it gave none.
func apiRefusal(status int, answer []byte) error {
	var refusal struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(answer, &refusal) == nil && strings.TrimSpace(refusal.Message) != "" {
		return errors.New(refusal.Message)
	}
	return fmt.Errorf("opencode answered %d", status)
}

// noAnswer words a call that failed on the way. The client's own error names
// the loopback address, which says nothing to the user.
type noAnswer struct{ cause error }

func (e noAnswer) Error() string {
	if errors.Is(e.cause, context.DeadlineExceeded) {
		return "the opencode server did not answer in time"
	}
	return "the opencode server did not answer"
}

func (e noAnswer) Unwrap() error { return e.cause }

// call sends one request, with a JSON body when payload is set, and answers
// the status and the start of the body.
func (s *throwawayServe) call(ctx context.Context, method, path string, payload any) (int, []byte, error) {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.base+path, body)
	if err != nil {
		return 0, nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.SetBasicAuth("opencode", s.password)
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, nil, noAnswer{err}
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, serveAnswerBytes))
	if err != nil {
		return 0, nil, noAnswer{err}
	}
	return resp.StatusCode, answer, nil
}

// removeSession deletes one session with its messages and its child sessions.
func removeSession(nativeID string) error {
	s, err := startServe("")
	if err != nil {
		return err
	}
	defer s.stop()
	return deleteSession(s, nativeID)
}

func deleteSession(s *throwawayServe, nativeID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), deletePatience)
	defer cancel()
	status, answer, err := s.call(ctx, http.MethodDelete, "/api/session/"+nativeID, nil)
	if err != nil {
		return err
	}
	if status != http.StatusNoContent {
		return apiRefusal(status, answer)
	}
	return nil
}

// stopProcess ends the throwaway server politely and then firmly: a TERM
// first, so the process closes its database like any other exit, and a KILL
// only when it does not go.
func stopProcess(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
}

func oneTimePassword() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}
