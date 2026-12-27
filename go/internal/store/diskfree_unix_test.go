//go:build linux || darwin

package store

import (
	"path/filepath"
	"testing"
)

// The free space of a folder's file system is told; a folder not there
// is an error.
func TestFolderFreeBytesWithoutStore(t *testing.T) {
	t.Parallel()
	if n, err := FreeBytes(t.TempDir()); err != nil || n == 0 {
		t.Errorf("free bytes: %d %v", n, err)
	}
	if _, err := FreeBytes(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("a folder not there: no error")
	}
}
