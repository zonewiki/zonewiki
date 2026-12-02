//go:build !unix

package wiki

// LockFile: no lock where there is no flock; the settings commands then
// rely on their check that the file didn't change meanwhile alone.
func LockFile(path string) (unlock func(), err error) { return func() {}, nil }
