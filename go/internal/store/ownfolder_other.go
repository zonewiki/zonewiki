// Whether a folder is the user's own, where file owners and modes say
// nothing (not unix): always.

//go:build !unix

package store

import "errors"

// OwnFolder: elsewhere a file's owner and mode say nothing Zonewiki reads.
func OwnFolder(path string) bool { return true }

// fileOwner: elsewhere a file's owner says nothing Zonewiki reads.
func fileOwner(path string) (uid int, ok bool) { return 0, false }

// SameDevice: elsewhere unknown, an error: what asks (the format) refuses
// rather than rename across file systems.
func SameDevice(a, b string) (bool, error) { return false, errors.ErrUnsupported }

// CanWrite: not asked on this system: an error, so no caller reads
// "can write" from it.
func CanWrite(path string) error { return errors.ErrUnsupported }
