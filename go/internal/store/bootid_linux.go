// Which boot of the machine this is, on Linux.

package store

import "os"

// bootID: the running boot's id, another after each start of the machine
// (in a container its host's).
func bootID() (string, error) {
	b, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return string(b), err
}
