// syncAll (behind WriteDurable and SyncAll) on unix: every file's written bytes to disk with sync(2).

//go:build unix

package atomicfile

import "syscall"

// syncAll: every file's written bytes to disk (sync(2)).
func syncAll() { syscall.Sync() }
