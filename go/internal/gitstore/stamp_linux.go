// A file's stamp and change time on Linux: from its stat_t, the change
// time (which can't be set by hand), its size and its inode; and how a
// page's file is opened there: never through a link, never waiting.

package gitstore

import (
	"errors"
	"io/fs"
	"syscall"
	"time"
)

// stampNumbers: the file's change time in nanoseconds, its size and its
// inode (every write of Zonewiki's is a rename of a new file: a new inode;
// a file copied with its times kept still changes its ctime). Where there
// is no stat_t, the mtime and size stand in, and no inode (stampOf).
func stampNumbers(st fs.FileInfo) (a, b, c int64) {
	if s, ok := st.Sys().(*syscall.Stat_t); ok && s.Ino != 0 {
		return s.Ctim.Sec*1e9 + s.Ctim.Nsec, st.Size(), int64(s.Ino)
	}
	return st.ModTime().UnixNano(), st.Size(), 0
}

// changeTime: the file's ctime (Linux has no birth time in stat_t): what
// the page list calls "created", as store.ChangeTime.
func changeTime(st fs.FileInfo) time.Time {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return time.Unix(s.Ctim.Sec, s.Ctim.Nsec)
	}
	return st.ModTime()
}

// openFlags: a page's file opened (readFile) not through a link in its
// place (O_NOFOLLOW: ELOOP) and without waiting where it is a pipe put in
// its place (O_NONBLOCK; nothing changes for a regular file's reads).
const openFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

// linkInPlace: err is an open's with openFlags that met a link.
func linkInPlace(err error) bool { return errors.Is(err, syscall.ELOOP) }
