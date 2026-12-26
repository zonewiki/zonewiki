package store

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// The device compare macOS's SameMount is: another device differs, the
// same one doesn't; by lstat, a link is its own entry, /proc (a mount
// point) another device, a path not there an error.
func TestFolderSameDeviceOfWithoutStore(t *testing.T) {
	t.Parallel()
	if sameDevice(&syscall.Stat_t{Dev: 1}, &syscall.Stat_t{Dev: 2}) {
		t.Error("two devices: the same")
	}
	if !sameDevice(&syscall.Stat_t{Dev: 3, Ino: 1}, &syscall.Stat_t{Dev: 3, Ino: 2}) {
		t.Error("one device: not the same")
	}
	dir := t.TempDir()
	link := filepath.Join(dir, "l")
	if err := os.Symlink("/proc", link); err != nil {
		t.Fatal(err)
	}
	if same, err := sameDeviceOf(link, dir); err != nil || !same {
		t.Errorf("a link beside its folder: %v %v", same, err)
	}
	if same, err := sameDeviceOf("/proc", dir); err != nil || same {
		t.Errorf("/proc, a mount point: %v %v", same, err)
	}
	if _, err := sameDeviceOf(dir, filepath.Join(dir, "missing")); err == nil {
		t.Error("a path not there: no error")
	}
	if _, err := sameDeviceOf(filepath.Join(dir, "missing"), dir); err == nil {
		t.Error("a first path not there: no error")
	}
}
