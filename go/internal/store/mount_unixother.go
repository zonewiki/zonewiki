// Whether two paths are on one mount on a unix without mount ids (macOS):
// their devices, as there are no bind mounts there.

//go:build unix && !linux

package store

// SameMount: the entries a and b on one device (sameDeviceOf), which
// without bind mounts is one mount; an error where either can't be looked
// at.
// Open to adopt, whose temp folder is to be on the mount of the space's
// place.
//
//zone:door adopt
func SameMount(a, b string) (bool, error) { return sameDeviceOf(a, b) }
