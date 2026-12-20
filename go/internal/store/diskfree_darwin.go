// The unit macOS counts a file system's free blocks in.

package store

import "syscall"

// blockUnit: what statfs counts free blocks in on macOS, its block size
// (f_bsize, the fundamental one there).
func blockUnit(fs *syscall.Statfs_t) uint64 { return uint64(fs.Bsize) }
