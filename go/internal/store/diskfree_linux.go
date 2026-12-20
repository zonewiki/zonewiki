// The unit Linux counts a file system's free blocks in.

package store

import "syscall"

// blockUnit: what statfs counts free blocks in on Linux, the fragment
// size (f_frsize), which some file systems (network, FUSE) keep apart
// from the block size they like to be written in.
func blockUnit(fs *syscall.Statfs_t) uint64 { return uint64(fs.Frsize) }
