// The free space of a folder's file system.

//go:build linux || darwin

package store

import (
	"os"
	"syscall"
)

// FreeBytes: what an unprivileged writer may still write on the file
// system of dir; an error where it can't be asked.
func FreeBytes(dir string) (uint64, error) {
	var fs syscall.Statfs_t
	if err := syscall.Statfs(dir, &fs); err != nil {
		return 0, &os.PathError{Op: "statfs", Path: dir, Err: err}
	}
	return uint64(fs.Bavail) * uint64(fs.Bsize), nil
}
