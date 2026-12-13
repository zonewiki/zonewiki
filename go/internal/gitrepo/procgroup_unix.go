// A git call's processes stopped together (stopTogether), on unix.

//go:build unix

package gitrepo

import (
	"os/exec"
	"syscall"
)

// stopTogether: cmd runs in a process group of its own, and stopping it
// (its context ended, or Stream has what it wanted) kills the whole group:
// git's own children too. Killed alone, a repack's pack-objects ran on and
// finished a .tmp- pack that git reads as one, which a later prune-packed
// made the only copy of loose objects and removeStaleTemps took away.
func stopTogether(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
