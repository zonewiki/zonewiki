// Whether a folder is the user's own, where file owners and modes say
// nothing (not unix): always.

//go:build !unix

package store

// OwnFolder: elsewhere a file's owner and mode say nothing Zonewiki reads.
func OwnFolder(path string) bool { return true }

// fileOwner: elsewhere a file's owner says nothing Zonewiki reads.
func fileOwner(path string) (uid int, ok bool) { return 0, false }
