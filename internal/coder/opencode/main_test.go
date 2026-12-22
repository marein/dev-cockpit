package opencode

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/clirun"
)

// TestMain lets the test binary stand in as the guard DiesWithParent starts
// where the kernel has no parent death signal, and as `opencode serve` for
// tests that boot a server where no opencode is installed.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == clirun.GuardCommand[0] {
		os.Exit(clirun.Guard())
	}
	if os.Getenv("OPENCODE_FAKE_SERVE") == "1" {
		standInServe()
	}
	os.Exit(m.Run())
}

// standInServe names its address and stands like `opencode serve --stdio`,
// without leaving when its stdin ends, so the tests see what ends a server
// that hangs. With OPENCODE_FAKE_CALLS it writes every call into that file,
// answers it, and hangs on the first task. With OPENCODE_FAKE_MIGRATES it
// carries that store over on the second question for the migration.
func standInServe() {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}
	fmt.Printf("{\"url\":\"http://%s\"}\n", l.Addr())
	handler := http.NotFoundHandler()
	if path := os.Getenv("OPENCODE_FAKE_CALLS"); path != "" {
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { answerRecorded(w, r, path) })
	}
	if store := os.Getenv("OPENCODE_FAKE_MIGRATES"); store != "" {
		asked := 0
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if asked++; asked == 1 {
				fmt.Fprint(w, `{"status":"required"}`)
				return
			}
			if err := execStore(store, carryOver("")...); err != nil {
				fmt.Fprintf(w, `{"status":"error","error":%q}`, err)
				return
			}
			fmt.Fprint(w, `{"status":"completed"}`)
		})
	}
	_ = http.Serve(l, handler)
	os.Exit(1)
}

func answerRecorded(w http.ResponseWriter, r *http.Request, path string) {
	before, _ := os.ReadFile(path)
	_ = os.WriteFile(path, append(before, r.Method+" "+r.URL.Path+"\n"...), 0o600)
	switch {
	case r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	case strings.HasSuffix(r.URL.Path, "/prompt") && !strings.Contains(string(before), "/prompt"):
		<-r.Context().Done()
	default:
		fmt.Fprintf(w, `{"data":{"id":"ses_%d"}}`, os.Getpid())
	}
}

// standInOpencode puts the test binary in place of opencode on the PATH.
func standInOpencode(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\nOPENCODE_FAKE_SERVE=1 exec %q \"$@\"\n", os.Args[0])
	if err := os.WriteFile(filepath.Join(dir, "opencode"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}
