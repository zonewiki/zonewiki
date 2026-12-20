// Whether two paths are on one mount, where no mount id can be read
// (not Linux): unknown.

//go:build !linux

package store

import "errors"

// SameMount: elsewhere unknown, an error: what asks (the format) refuses
// rather than rename across mounts.
func SameMount(a, b string) (bool, error) { return false, errors.ErrUnsupported }
