// A git call's processes where there are no process groups (not unix).

//go:build !unix

package gitrepo

import "os/exec"

// stopTogether: nothing more where there are no process groups; stopping
// cmd kills git alone (exec.CommandContext's default).
func stopTogether(cmd *exec.Cmd) {}
