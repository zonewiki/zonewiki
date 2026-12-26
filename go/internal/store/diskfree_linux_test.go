package store

import (
	"syscall"
	"testing"
)

// The free blocks are counted in the fragment size, not the block size
// a file system may set apart from it.
func TestFolderFreeBytesInFragments(t *testing.T) {
	t.Parallel()
	fs := syscall.Statfs_t{Bavail: 10, Bsize: 4096, Frsize: 1024}
	if got := freeOf(&fs); got != 10240 {
		t.Errorf("freeOf = %d, want 10240", got)
	}
}
