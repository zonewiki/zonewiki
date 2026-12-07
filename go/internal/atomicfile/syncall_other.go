//go:build !unix

package atomicfile

// syncAll: nothing where there is no sync(2) for the whole disk.
func syncAll() {}
