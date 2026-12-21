// How openPlain refuses a symlink, on a system that has O_NOFOLLOW.

//go:build unix

package adopt

import "syscall"

// noFollow: openPlain's flag that fails the open of a symlink (ELOOP)
// rather than follow it out of the folder.
const noFollow = syscall.O_NOFOLLOW
