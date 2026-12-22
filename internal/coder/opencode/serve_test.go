package opencode

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestADeleteNamesTheSessionAndQuotesARefusal(t *testing.T) {
	s := apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && r.URL.Path == "/api/session/ses_there" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"_tag":"SessionNotFoundError","message":"Session not found: ses_gone"}`)
	})
	if err := deleteSession(s, "ses_there"); err != nil {
		t.Fatal(err)
	}
	if err := deleteSession(s, "ses_gone"); err == nil || err.Error() != "Session not found: ses_gone" {
		t.Fatalf("want opencode's words, got %v", err)
	}
}

// A call that fails on the way names no address and stays a timeout for the
// caller that tries another server.
func TestACallWithoutAnAnswerNamesNoAddress(t *testing.T) {
	s := apiServer(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, _, err := s.call(ctx, http.MethodGet, "/api/config", nil)
	if err == nil || err.Error() != "the opencode server did not answer in time" || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a hung server reads %v", err)
	}
	s.base = "http://127.0.0.1:1"
	if _, _, err := s.call(context.Background(), http.MethodGet, "/api/model", nil); err == nil || err.Error() != "the opencode server did not answer" {
		t.Fatalf("a server that is gone reads %v", err)
	}
}

// The password goes to the address the server names, so only a loopback one
// counts, and a server that says nothing is given up on.
func TestTheServerNamesALoopbackAddressInTime(t *testing.T) {
	if base, err := awaitAddress(strings.NewReader("{\"url\":\"http://127.0.0.1:4242\"}\nmore\n"), time.Second); err != nil || base != "http://127.0.0.1:4242" {
		t.Fatalf("read %q, %v", base, err)
	}
	for _, line := range []string{"", "error: no\n", "{\"url\":\"http://example.test:80\"}\n"} {
		if base, err := awaitAddress(strings.NewReader(line), time.Second); err == nil {
			t.Fatalf("%q was taken as %q", line, base)
		}
	}
	silent, w := io.Pipe()
	defer w.Close()
	if _, err := awaitAddress(silent, 20*time.Millisecond); err == nil {
		t.Fatal("a silent server was waited for without an end")
	}
}
