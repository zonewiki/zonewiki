// Whether two paths are on one mount, where no mount id can be read
// (neither Linux nor another unix): unknown.

//go:build !unix

package store

import "errors"

// SameMount: elsewhere unknown, an error: what asks (the format) refuses
// rather than rename across mounts.
// Open to adopt, whose temp folder is to be on the mount of the space's
// place.
//
//zone:door adopt
func SameMount(a, b string) (bool, error) { return false, errors.ErrUnsupported }

// folderID: elsewhere unknown, an error.
func folderID(dir string) (string, error) { return "", errors.ErrUnsupported }
