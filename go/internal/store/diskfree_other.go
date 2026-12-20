// The free space of a folder's file system, where it isn't asked.

//go:build !(linux || darwin)

package store

import "errors"

// FreeBytes: elsewhere unknown, an error: what asks (the format) refuses
// rather than run out of disk halfway.
func FreeBytes(dir string) (uint64, error) { return 0, errors.ErrUnsupported }
