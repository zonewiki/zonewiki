// Rename and Remove: a content write's moves and removals of a file
// (WriteFiles in internal/content), in one place, where a write's fault
// point (Fault) stops them as it stops a write.

package atomicfile

import "os"

// Rename: the file at oldPath moved to newPath, as os.Rename.
func Rename(oldPath, newPath string) error {
	if err := fault("write", newPath); err != nil {
		return err
	}
	return os.Rename(oldPath, newPath)
}

// Remove: the file at path taken away, as os.Remove.
func Remove(path string) error {
	if err := fault("write", path); err != nil {
		return err
	}
	return os.Remove(path)
}

// Fault: what the fault point of a build for the fault matrix (the tag
// faultpoints, ZONE_FAULT) says of a write at step (write, sync, commit,
// tell) for path: nil in every other build. Land asks it at its steps,
// the synced writes, Rename and Remove at write.
func Fault(step, path string) error { return fault(step, path) }
