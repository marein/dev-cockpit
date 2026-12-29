package shell

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/tmux"
)

// A page may ask for the shells while another groups them. Its list is older
// than the change by the time tmux answered, so nobody after it reads it.
func TestAListReadBeforeAChangeIsNotKept(t *testing.T) {
	dir := t.TempDir()
	panes, asked, answer := filepath.Join(dir, "panes"), filepath.Join(dir, "asked"), filepath.Join(dir, "answer")
	script := "#!/bin/sh\nout=$(cat " + panes + ")\nif [ ! -e " + asked + " ]; then touch " + asked + "; until [ -e " + answer + " ]; do sleep 0.01; done; fi\nprintf '%s\\n' \"$out\"\n"
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pane := func(group string) string {
		return strings.Join([]string{"one", "7", "1700000000", "0", "0", "shell", "/", "", "", "", "", group, "", "", "", "", ""}, "\t")
	}
	s := NewShells(config.Config{SnapshotCacheTTL: time.Hour}, tmux.New(), nil, nil)

	write(panes, pane(""))
	early := make(chan []Shell, 1)
	go func() { early <- s.List() }()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, err := os.Stat(asked); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("tmux was never asked")
		}
	}
	write(panes, pane("split"))
	s.Invalidate()
	write(answer, "")
	if list := <-early; len(list) != 1 || list[0].TabGroup != "" {
		t.Fatalf("the early list is %+v", list)
	}
	if list := s.List(); len(list) != 1 || list[0].TabGroup != "split" {
		t.Fatalf("the list after the change is %+v", list)
	}
	write(panes, "")
	if list := s.List(); len(list) != 1 {
		t.Fatalf("a list nothing changed under was not kept: %+v", list)
	}
}
