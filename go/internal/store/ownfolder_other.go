// Whether a folder is the user's own, where file owners and modes say
// nothing (not unix): always.

//go:build !unix

package store

import "os"

// OwnFolder: elsewhere a file's owner and mode say nothing Zonewiki reads.
func OwnFolder(path string) bool { return true }

// fileOwner: elsewhere a file's owner says nothing Zonewiki reads: always
// the runner's.
func fileOwner(path string) (uid int, err error) { return os.Geteuid(), nil }
