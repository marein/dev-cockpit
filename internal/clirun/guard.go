//go:build unix

package clirun

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// GuardCommand is the argv of the guard behind the binary. Its names stand in
// the command line of a running guard, so they never change.
var GuardCommand = []string{"child-guard"}

// Guard is the body of GuardCommand, see startGuard: a byte on stdin is
// the release, the end of stdin is the starter's end. A guard that does not
// lead its process group was not started by startGuard and kills nothing.
func Guard() int {
	if syscall.Getpgrp() != os.Getpid() {
		return 2
	}
	if n, _ := os.Stdin.Read(make([]byte, 1)); n == 0 {
		_ = syscall.Kill(0, syscall.SIGKILL)
	}
	return 0
}

// startGuard starts a guard of this binary and puts cmd into its process
// group, which the guard kills once its stdin ends. Only the starter holds the
// other end, in, so it ends with the starter however that ends.
func startGuard(cmd *exec.Cmd) (guard *exec.Cmd, in *os.File, err error) {
	self := Executable()
	if self == "" {
		return nil, nil, errors.New("the running binary has no path")
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	defer r.Close()
	guard = exec.Command(self, GuardCommand...)
	guard.Stdin = r
	guard.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := guard.Start(); err != nil {
		_ = w.Close()
		return nil, nil, err
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	cmd.SysProcAttr.Pgid = guard.Process.Pid
	return guard, w, nil
}

// contain puts cmd into the group of a guard, so the group ends as a whole:
// with the context of cmd, with end, and with this process. A parent death
// signal would reach cmd alone and leave what it started.
func contain(cmd *exec.Cmd) (end func(), err error) {
	guard, in, err := startGuard(cmd)
	if err != nil {
		return nil, err
	}
	kill := func() error {
		err := syscall.Kill(-guard.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	cmd.Cancel = kill
	return func() {
		// The guard is waited for last: until then its number names this
		// group and no other.
		_ = kill()
		_ = in.Close()
		_ = guard.Wait()
	}, nil
}
