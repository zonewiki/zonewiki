// Who owns a file (fileOwner), where file owners say nothing (not unix):
// always the runner.

//go:build !unix

package spacerepo

import "os"

// fileOwner: elsewhere a file's owner says nothing Zonewiki reads: always
// the runner's.
func fileOwner(path string) (uid int, err error) { return os.Geteuid(), nil }
