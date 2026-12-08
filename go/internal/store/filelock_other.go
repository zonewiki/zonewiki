// The settings file's lock where there is no flock (not unix): none.

//go:build !unix

package store

// LockFile: no lock where there is no flock; the settings commands then
// rely on their check that the file didn't change meanwhile alone.
func LockFile(path string) (unlock func(), err error) { return func() {}, nil }
