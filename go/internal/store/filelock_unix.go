// The settings file's lock (flock), so the settings commands run one at a
// time.

//go:build unix

package store

import (
	"os"
	"syscall"
)

// LockFile takes an exclusive lock on path (made if missing), held until
// unlock: the settings commands, one at a time (commands.go).
func LockFile(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}
