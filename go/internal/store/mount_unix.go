// Whether two paths are on one file system by their devices: what a
// system without bind mounts (macOS) asks for SameMount
// (mount_unixother.go); built on Linux too, so its tests run there.

//go:build unix

package store

import (
	"fmt"
	"os"
	"syscall"
)

// sameDeviceOf: the entries a and b (a link itself, not what it links to)
// on one device, by lstat; an error where either can't be looked at.
func sameDeviceOf(a, b string) (bool, error) {
	var sa, sb syscall.Stat_t
	if err := syscall.Lstat(a, &sa); err != nil {
		return false, &os.PathError{Op: "lstat", Path: a, Err: err}
	}
	if err := syscall.Lstat(b, &sb); err != nil {
		return false, &os.PathError{Op: "lstat", Path: b, Err: err}
	}
	return sameDevice(&sa, &sb), nil
}

// sameDevice: two stat answers of one device. Without bind mounts, a mount
// point or another file system has a device of its own.
func sameDevice(a, b *syscall.Stat_t) bool { return a.Dev == b.Dev }

// folderID: the device and inode of the folder dir (through a link), which
// no other folder has at the same time.
func folderID(dir string) (string, error) {
	var s syscall.Stat_t
	if err := syscall.Stat(dir, &s); err != nil {
		return "", &os.PathError{Op: "stat", Path: dir, Err: err}
	}
	return fmt.Sprintf("%d:%d", s.Dev, s.Ino), nil
}
