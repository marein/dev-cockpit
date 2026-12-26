//go:build !unix

package clirun

import "os/exec"

// KillsWholeGroup has no process groups to work with here; the context keeps
// killing the one process and a wait delay keeps bounding the pipe wait.
func KillsWholeGroup(cmd *exec.Cmd) {}

// contain has no process groups to work with here either.
func contain(cmd *exec.Cmd) (end func(), err error) { return func() {}, nil }
