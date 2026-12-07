//go:build unix

package atomicfile

import "syscall"

// syncAll: every file's written bytes to disk (sync(2)).
func syncAll() { syscall.Sync() }
