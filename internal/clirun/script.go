package clirun

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// ErrNoInterpreter refuses a script the kernel could not run directly.
var ErrNoInterpreter = errors.New("the first line has to name the interpreter, like #!/bin/bash")

// scriptWaitDelay bounds the wait for pipes a child of the script still
// holds once the script itself is gone.
const scriptWaitDelay = 2 * time.Second

// NormalizeScript answers content the way SaveScript stores it, with LF line
// endings and a final newline, empty for content without any text, or why it
// is refused.
func NormalizeScript(content string) (string, error) {
	content = strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\r", "\n")
	if strings.TrimSpace(content) == "" {
		return "", nil
	}
	if !strings.HasPrefix(content, "#!") {
		return "", ErrNoInterpreter
	}
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return content, nil
}

// SaveScript writes content to path, executable by the owner alone.
func SaveScript(path, content string) error {
	// A process forked while the file is open for writing inherits that
	// descriptor, and the kernel refuses to run a file somebody may write.
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(content)
	if err == nil {
		err = tmp.Chmod(0o700)
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Script is one run of a script file: where it runs, its whole environment,
// what it reads and where its output goes. One writer for both keeps stdout
// and stderr in the order they were written. Contained keeps the run from
// leaving anything behind: what it started ends with it, and all of it ends
// with this process.
type Script struct {
	Path      string
	Dir       string
	Env       []string
	Stdin     io.Reader
	Stdout    io.Writer
	Stderr    io.Writer
	Timeout   time.Duration
	Contained bool
}

// TimeoutError says a script was stopped because it ran too long.
type TimeoutError struct{ After time.Duration }

func (e TimeoutError) Error() string { return fmt.Sprintf("stopped after %s", e.After) }

// RunScript executes a script without a shell in front, its first line picks
// the interpreter. It answers nil once the script exited 0. The end of ctx
// and the timeout end the script with everything it started.
func RunScript(ctx context.Context, s Script) error {
	ctx, cancel := context.WithTimeout(ctx, s.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.Path)
	cmd.Dir = s.Dir
	cmd.Env = s.Env
	cmd.Stdin = s.Stdin
	cmd.Stdout = s.Stdout
	cmd.Stderr = s.Stderr
	cmd.WaitDelay = scriptWaitDelay
	if s.Contained {
		end, err := contain(cmd)
		if err != nil {
			return err
		}
		defer end()
	} else {
		KillsWholeGroup(cmd)
	}
	err := cmd.Run()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return TimeoutError{After: s.Timeout}
	case errors.Is(err, exec.ErrWaitDelay):
		return nil
	}
	return err
}

// Tail keeps the last Max bytes written to it.
type Tail struct {
	Max  int
	buf  []byte
	lost bool
}

func (t *Tail) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - t.Max; over > 0 {
		t.buf = append(t.buf[:0], t.buf[over:]...)
		t.lost = true
	}
	return len(p), nil
}

func (t *Tail) String() string {
	if t.lost {
		return "…" + string(t.buf)
	}
	return string(t.buf)
}

// Head keeps the first Max bytes written to it.
type Head struct {
	Max  int
	buf  []byte
	lost bool
}

func (h *Head) Write(p []byte) (int, error) {
	room := min(h.Max-len(h.buf), len(p))
	h.buf = append(h.buf, p[:room]...)
	h.lost = h.lost || room < len(p)
	return len(p), nil
}

func (h *Head) String() string {
	if h.lost {
		return string(h.buf) + "…"
	}
	return string(h.buf)
}
