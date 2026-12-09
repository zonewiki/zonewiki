// The fault point of Zonewiki's own build: none (faultpoints.go has the
// matrix's).

//go:build !faultpoints

package atomicfile

// fault: nothing stops a write in a build without the tag faultpoints.
func fault(string, string) error { return nil }
