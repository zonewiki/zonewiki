// Rename and Remove: a content write's moves and removals of a file
// (WriteFiles in internal/content), in one place, where a write's fault
// point is to stop them as it stops a write.

package atomicfile

import "os"

// Rename: the file at oldPath moved to newPath, as os.Rename.
func Rename(oldPath, newPath string) error { return os.Rename(oldPath, newPath) }

// Remove: the file at path taken away, as os.Remove.
func Remove(path string) error { return os.Remove(path) }
