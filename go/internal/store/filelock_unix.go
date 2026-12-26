// The settings file's lock (flock), so the settings commands run one at a
// time; and the wiki folder's (LockFolder), so one Zonewiki runs on it.

//go:build unix

package store

import (
	"errors"
	"os"
	"syscall"
)

// LockFile takes an exclusive lock on path (made if missing), held until
// unlock: the settings commands, one at a time (commands.go).
// Open to the doors for who writes a file under its lock.
//
//zone:door
func LockFile(path string) (unlock func(), err error) { return lockFile(path, false, true) }

// LockFileNow: LockFile without waiting: ErrLockTaken where another
// holds the lock (another process, or another open of path in this one).
// Open to the doors for adopt.
//
//zone:door
func LockFileNow(path string) (unlock func(), err error) {
	return lockFile(path, false, false)
}

// lockFile: LockFile, shared where shared (beside other shared holders,
// never beside an exclusive one); ErrLockTaken where another holds it so
// that it must wait and not wait.
func lockFile(path string, shared, wait bool) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	how := syscall.LOCK_EX
	if shared {
		how = syscall.LOCK_SH
	}
	err = syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB)
	switch {
	case errors.Is(err, syscall.EWOULDBLOCK) && !wait:
		err = ErrLockTaken
	case errors.Is(err, syscall.EWOULDBLOCK):
		err = syscall.Flock(int(f.Fd()), how)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}

// LockFolder takes the instance lock of the wiki's folder dir: the folder
// itself opened (read only, closed in every process started from here, so
// a git left running after a kill holds none) and locked exclusively
// without waiting; no file is made. The open folder holds it until it is
// closed, or the process ends however it ends. ErrFolderTaken when another
// holds it (a Zonewiki running on the folder, an import into it); another
// error where it can't be had (a file system without locks).
// Open to the doors for main and an import, which take the folder.
//
//zone:door
func LockFolder(dir string) (*os.File, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrFolderTaken
		}
		return nil, err
	}
	return f, nil
}
