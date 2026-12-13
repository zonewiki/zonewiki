// A file's stamp on Linux: from its stat_t, the change time (which can't
// be set by hand), its size and its inode.

package storage

import (
	"io/fs"
	"syscall"
)

// FileStampNumbers: the file's change time in nanoseconds, its size and
// its inode (every write of Zonewiki's is a rename of a new file: a new
// inode; a file copied with its times kept still changes its ctime).
// Where there is no stat_t, the mtime and size stand in, and no inode
// (FileStamp).
func FileStampNumbers(st fs.FileInfo) (a, b, c int64) {
	if s, ok := st.Sys().(*syscall.Stat_t); ok && s.Ino != 0 {
		return s.Ctim.Sec*1e9 + s.Ctim.Nsec, st.Size(), int64(s.Ino)
	}
	return st.ModTime().UnixNano(), st.Size(), 0
}
