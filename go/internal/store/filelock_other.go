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
// Open to the doors for who writes a file under its lock.
//
//zone:door
func LockFile(path string) (unlock func(), err error) { return func() {}, nil }

// LockFileNow: an error where there is no flock: what holds only under
// the lock never runs unlocked.
// Open to the doors for adopt.
//
//zone:door
func LockFileNow(path string) (unlock func(), err error) { return nil, errors.ErrUnsupported }

// lockFile: LockFile, none, never waiting.
func lockFile(path string, shared, wait bool) (unlock func(), err error) {
	return func() {}, nil
}

// LockFolder: no instance lock where there is no flock (an error, which
// the start logs and goes on without it).
// Open to the doors for main and an import, which take the folder.
//
//zone:door
func LockFolder(dir string) (*os.File, error) { return nil, errors.ErrUnsupported }
