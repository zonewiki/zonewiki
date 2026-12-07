// Whether a folder is the user's own, where file owners and modes say
// nothing (not unix): always.

//go:build !unix

package wiki

// ownFolder: elsewhere a file's owner and mode say nothing Zonewiki reads.
func ownFolder(path string) bool { return true }
