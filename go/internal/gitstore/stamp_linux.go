// A file's stamp and change time on Linux: from its stat_t, the change
// time (which can't be set by hand), its size and its inode; and how a
// page's file is opened there: never through a link, on the way or in its
// place, never waiting.

package gitstore

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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

// linkInPlace: err is an open's with openFlags (or openInRoot's) that met
// a link.
func linkInPlace(err error) bool { return errors.Is(err, syscall.ELOOP) }

// openInRoot: the file rel (a clean slash path) in the folder root,
// opened with openFlags one part at a time from root (openat), each
// folder on the way with O_NOFOLLOW: a link anywhere on the way is ELOOP,
// never gone through, whatever was swapped in after the path was looked
// at.
func openInRoot(root, rel string) (*os.File, error) {
	dir, err := openAt(-1, root, syscall.O_DIRECTORY) // root is absolute: no folder to be in
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: root, Err: err}
	}
	parts := strings.Split(rel, "/")
	for _, part := range parts[:len(parts)-1] {
		next, err := openAt(dir, part, syscall.O_DIRECTORY|syscall.O_NOFOLLOW)
		syscall.Close(dir)
		if err != nil {
			return nil, &fs.PathError{Op: "open", Path: filepath.Join(root, filepath.FromSlash(rel)), Err: err}
		}
		dir = next
	}
	fd, err := openAt(dir, parts[len(parts)-1], openFlags)
	syscall.Close(dir)
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: p, Err: err}
	}
	return os.NewFile(uintptr(fd), p), nil
}

// openAt: name in the folder dir opened to read with flags, an interrupted
// call made again.
func openAt(dir int, name string, flags int) (int, error) {
	for {
		fd, err := syscall.Openat(dir, name, syscall.O_RDONLY|syscall.O_CLOEXEC|flags, 0)
		if err != syscall.EINTR {
			return fd, err
		}
	}
}
