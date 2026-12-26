//go:build unix

package clirun

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func script(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "script")
	if err := SaveScript(path, content); err != nil {
		t.Fatal(err)
	}
	return path
}

func gone(pid int) bool {
	// A killed process nobody waited for yet still answers signals.
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) || err == nil && strings.Contains(string(stat), ") Z ")
}

func waitPID(t *testing.T, path string) int {
	t.Helper()
	for range 500 {
		data, _ := os.ReadFile(path)
		if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
			return pid
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no pid in %s", path)
	return 0
}

func waitGone(t *testing.T, pid int) {
	t.Helper()
	for range 500 {
		if gone(pid) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	t.Fatalf("process %d still runs", pid)
}

func TestNormalizeScript(t *testing.T) {
	for in, want := range map[string]string{"#!/bin/sh\r\necho a": "#!/bin/sh\necho a\n", " \r\n": ""} {
		if got, err := NormalizeScript(in); got != want || err != nil {
			t.Errorf("%q reads as %q, %v", in, got, err)
		}
	}
	if _, err := NormalizeScript("echo a"); !errors.Is(err, ErrNoInterpreter) {
		t.Errorf("a script without an interpreter answered %v", err)
	}
}

func TestAScriptReadsItsInputAndSplitsItsOutput(t *testing.T) {
	for _, contained := range []bool{false, true} {
		out, errs := &Head{Max: 100}, &Tail{Max: 100}
		err := RunScript(context.Background(), Script{
			Path: script(t, "#!/bin/sh\ncat\npwd\necho \"$MARK\"\necho warn >&2\n"), Dir: "/", Env: append(os.Environ(), "MARK=here"),
			Stdin: strings.NewReader("in\n"), Stdout: out, Stderr: errs, Timeout: time.Minute, Contained: contained,
		})
		if err != nil || out.String() != "in\n/\nhere\n" || errs.String() != "warn\n" {
			t.Errorf("contained %v: %q, %q, %v", contained, out.String(), errs.String(), err)
		}
	}
}

func TestAContainedScriptEndsWithWhatItStarted(t *testing.T) {
	dir := t.TempDir()
	child := filepath.Join(dir, "child")
	background := "#!/bin/sh\nsleep 300 >/dev/null 2>&1 &\necho $! > " + child + "\n"

	if err := RunScript(context.Background(), Script{Path: script(t, background), Dir: dir, Timeout: time.Minute, Contained: true}); err != nil {
		t.Fatalf("the script failed: %v", err)
	}
	waitGone(t, waitPID(t, child))

	_ = os.Remove(child)
	var slow TimeoutError
	if err := RunScript(context.Background(), Script{Path: script(t, background+"wait\n"), Dir: dir, Timeout: 500 * time.Millisecond, Contained: true}); !errors.As(err, &slow) {
		t.Fatalf("a script past its time answered %v", err)
	}
	waitGone(t, waitPID(t, child))

	_ = os.Remove(child)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- RunScript(ctx, Script{Path: script(t, background+"wait\n"), Dir: dir, Timeout: time.Minute, Contained: true})
	}()
	pid := waitPID(t, child)
	cancel()
	if err := <-done; err == nil {
		t.Fatal("a stopped script went through")
	}
	waitGone(t, pid)
}

// TestContainedStarter is not a test of its own: run as a child of the test
// below, it runs a contained script until it is killed.
func TestContainedStarter(t *testing.T) {
	path := os.Getenv("CLIRUN_CONTAINED")
	if path == "" {
		t.Skip("only runs as the starter of TestAContainedScriptEndsWithItsStarter")
	}
	_ = RunScript(context.Background(), Script{Path: path, Dir: filepath.Dir(path), Timeout: time.Minute, Contained: true})
}

// A starter killed outright reaches no deferred stop: the guard ends the
// script and what it started.
func TestAContainedScriptEndsWithItsStarter(t *testing.T) {
	dir := t.TempDir()
	child, self := filepath.Join(dir, "child"), filepath.Join(dir, "self")
	starter := exec.Command(os.Args[0], "-test.run=^TestContainedStarter$")
	starter.Env = append(os.Environ(), "CLIRUN_CONTAINED="+script(t, "#!/bin/sh\necho $$ > "+self+"\nsleep 300 &\necho $! > "+child+"\nwait\n"))
	if err := starter.Start(); err != nil {
		t.Fatal(err)
	}
	pids := []int{waitPID(t, self), waitPID(t, child)}
	_ = starter.Process.Kill()
	_ = starter.Wait()
	for _, pid := range pids {
		waitGone(t, pid)
	}
}

func TestTailKeepsTheEndAndHeadTheStart(t *testing.T) {
	tail, head := &Tail{Max: 4}, &Head{Max: 4}
	for _, part := range []string{"abc", "defg"} {
		tail.Write([]byte(part))
		if n, err := head.Write([]byte(part)); n != len(part) || err != nil {
			t.Fatalf("head took %d of %q, %v", n, part, err)
		}
	}
	if tail.String() != "…defg" || head.String() != "abcd…" {
		t.Fatalf("kept %q and %q", tail.String(), head.String())
	}
}
