// Which boot of the machine this is, on macOS.

package store

import "syscall"

// bootID: the running boot's id, another after each start of the machine.
func bootID() (string, error) { return syscall.Sysctl("kern.bootsessionuuid") }
