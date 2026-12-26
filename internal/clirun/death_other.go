//go:build !linux || nopdeathsig

package clirun

import "os/exec"

// DiesWithParent has no parent death signal here, so a guard of this binary
// stands in: the process joins the guard's process group, see startGuard. The
// process stays the starter's own child, its signals, output and exit code
// untouched. Call release once the process was waited for.
func DiesWithParent(cmd *exec.Cmd) (release func()) {
	guard, in, err := startGuard(cmd)
	if err != nil {
		return func() {}
	}
	go func() {
		_ = guard.Wait()
		_ = in.Close()
	}()
	return func() { _, _ = in.Write([]byte{0}) }
}
