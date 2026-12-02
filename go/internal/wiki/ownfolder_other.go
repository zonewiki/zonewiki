//go:build !unix

package wiki

// ownFolder: elsewhere a file's owner and mode say nothing Zonewiki reads.
func ownFolder(path string) bool { return true }
