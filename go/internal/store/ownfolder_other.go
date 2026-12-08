// Whether a folder is the user's own, where file owners and modes say
// nothing (not unix): always.

//go:build !unix

package store

// OwnFolder: elsewhere a file's owner and mode say nothing Zonewiki reads.
func OwnFolder(path string) bool { return true }
