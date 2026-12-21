// The settings file's and the wiki folder's locks where there is no flock
// (not unix): none.

//go:build !unix

package store

import (
	"errors"
	"os"
)

// LockFile: no lock where there is no flock; the settings commands then
// rely on their check that the file didn't change meanwhile alone.
func LockFile(path string) (unlock func(), err error) { return func() {}, nil }

// LockFileNow: an error where there is no flock: what holds only under
// the lock never runs unlocked.
func LockFileNow(path string) (unlock func(), err error) { return nil, errors.ErrUnsupported }

// lockFileSaid: LockFile, none, never waiting.
func lockFileSaid(path string, shared, wait bool, held func()) (unlock func(), err error) {
	return func() {}, nil
}

// lockHeld: no lock is held where there is none.
func lockHeld(path string) bool { return false }

// LockFolder: no instance lock where there is no flock (an error, which
// the start logs and goes on without it).
func LockFolder(dir string) (*os.File, error) { return nil, errors.ErrUnsupported }
