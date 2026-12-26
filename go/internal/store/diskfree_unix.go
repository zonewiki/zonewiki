// The free space of a folder's file system.

//go:build linux || darwin

package store

import (
	"os"
	"syscall"
)

// FreeBytes: what an unprivileged writer may still write on the file
// system of dir; an error where it can't be asked.
// Open to adopt, which asks for the room of its stage.
//
//zone:door adopt
func FreeBytes(dir string) (uint64, error) {
	var fs syscall.Statfs_t
	if err := syscall.Statfs(dir, &fs); err != nil {
		return 0, &os.PathError{Op: "statfs", Path: dir, Err: err}
	}
	return freeOf(&fs), nil
}

// freeOf: the bytes an unprivileged writer may still write, by statfs's
// answer: its free blocks in the file system's fragment size (blockUnit).
func freeOf(fs *syscall.Statfs_t) uint64 {
	return uint64(fs.Bavail) * blockUnit(fs)
}
