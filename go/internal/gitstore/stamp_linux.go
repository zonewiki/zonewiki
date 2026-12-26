// A file's change time on Linux, from its stat_t (its stamp is
// storage.FileStamp's); and how a page's file is opened there: never
// through a link, on the way or in its place, never waiting.

package gitstore

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// changeTime: the file's ctime (Linux has no birth time in stat_t): what
// the page list calls "created", as store.ChangeTime.
func changeTime(st fs.FileInfo) time.Time {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return time.Unix(s.Ctim.Sec, s.Ctim.Nsec)
	}
	return st.ModTime()
}

// fileFacts: a file's facts as the kernel gave them (looker): a
// fs.FileInfo, as os.Lstat's is.
type fileFacts struct {
	name string
	st   syscall.Stat_t
}

func (f *fileFacts) Name() string       { return f.name }
func (f *fileFacts) Size() int64        { return f.st.Size }
func (f *fileFacts) ModTime() time.Time { return time.Unix(f.st.Mtim.Sec, f.st.Mtim.Nsec) }
func (f *fileFacts) IsDir() bool        { return f.Mode().IsDir() }
func (f *fileFacts) Sys() any           { return &f.st }

// Mode: the permissions, and whether it is a file, a folder, a link or
// anything else (fs.ModeIrregular).
func (f *fileFacts) Mode() fs.FileMode {
	perm := fs.FileMode(f.st.Mode & 0o777)
	switch f.st.Mode & syscall.S_IFMT {
	case syscall.S_IFREG:
		return perm
	case syscall.S_IFDIR:
		return perm | fs.ModeDir
	case syscall.S_IFLNK:
		return perm | fs.ModeSymlink
	}
	return perm | fs.ModeIrregular
}

// looker: the lstat of an entry of dir, asked of the open folder: no path
// is gone through. dir stays open as long as it is used.
func looker(dir *os.File) func(fs.DirEntry) (fs.FileInfo, error) {
	fd := int(dir.Fd())
	return func(d fs.DirEntry) (fs.FileInfo, error) {
		f := &fileFacts{name: d.Name()}
		for {
			err := unix.Fstatat(fd, f.name, (*unix.Stat_t)(unsafe.Pointer(&f.st)), unix.AT_SYMLINK_NOFOLLOW) // both types are the kernel's struct stat
			switch err {
			case nil:
				return f, nil
			case syscall.EINTR:
				continue
			}
			return nil, &fs.PathError{Op: "lstat", Path: filepath.Join(dir.Name(), f.name), Err: err}
		}
	}
}

// throughNoLink: nothing to ask: openBelow goes through none.
func throughNoLink(*os.File, string) error { return nil }

// openFlags: a page's file opened (readFile) not through a link in its
// place (O_NOFOLLOW: ELOOP) and without waiting where it is a pipe put in
// its place (O_NONBLOCK; nothing changes for a regular file's reads).
const openFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

// linkInPlace: err is an open's with openFlags (or openInRoot's) that met
// a link.
func linkInPlace(err error) bool { return errors.Is(err, syscall.ELOOP) }

// openInRoot: the file rel (a clean slash path) in the folder root,
// opened with openFlags below the root (openBelow) through no link: a
// link in a folder's place on the way, or in the file's, fails as a link
// (ELOOP: linkInPlace). The root's own path is trusted (Open's).
func openInRoot(root, rel string) (*os.File, error) {
	fd, err := openRoot(root)
	if err != nil {
		return nil, err
	}
	defer closeRoot(fd)
	return openBelow(fd, root, rel)
}

// openRoot: the folder root opened to open files below it (openBelow);
// the caller closes it (closeRoot).
func openRoot(root string) (int, error) {
	fd, err := openAt(-1, root, syscall.O_DIRECTORY) // root is absolute: no folder to be in
	if err != nil {
		return -1, &fs.PathError{Op: "open", Path: root, Err: err}
	}
	return fd, nil
}

// closeRoot: the root fd of openRoot closed.
func closeRoot(fd int) { syscall.Close(fd) }

// openBelowPartWise: openat2 was refused in this process (openat2Refused):
// openBelow opens part-wise from then on.
var openBelowPartWise atomic.Bool

// openat2Refused: e is the answer of a kernel without openat2 (ENOSYS,
// before Linux 5.6) or of a sandbox that refuses it (EPERM, older
// container seccomp profiles).
func openat2Refused(e syscall.Errno) bool { return e == syscall.ENOSYS || e == syscall.EPERM }

// openHow: openat2's struct open_how.
type openHow struct{ flags, _, resolve uint64 } // mode unset: no file is made

const (
	sysOpenat2          = 437 // on every Linux architecture but MIPS (4437, 5437, 6437: ENOSYS there, so part-wise)
	resolveNoMagiclinks = 0x02
	resolveNoSymlinks   = 0x04
	resolveBeneath      = 0x08
	openBelowTries      = 3 // EAGAIN: a rename raced the walk below the root
)

// openBelow: the file rel (a clean slash path) below the folder rootFd
// (root its path, for the file's name), opened with openFlags in one call
// (openat2) that goes through no link on the way or at the file (ELOOP:
// linkInPlace) and never out of the root (a ".." that leaves it, an
// absolute rel: EXDEV).
// An interrupted call is made again; a call a rename raced (EAGAIN) up to
// openBelowTries times, then part-wise; and where openat2 is refused
// (openat2Refused), part-wise (openPartWise) from then on.
func openBelow(rootFd int, root, rel string) (*os.File, error) {
	if openBelowPartWise.Load() {
		return openPartWise(rootFd, root, rel)
	}
	p, err := syscall.BytePtrFromString(rel)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: rel, Err: err}
	}
	how := openHow{flags: uint64(syscall.O_RDONLY | syscall.O_CLOEXEC | openFlags), resolve: resolveBeneath | resolveNoSymlinks | resolveNoMagiclinks}
	for again := 0; ; {
		fd, _, e := syscall.Syscall6(sysOpenat2, uintptr(rootFd), uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&how)), unsafe.Sizeof(how), 0, 0)
		switch {
		case e == 0:
			return os.NewFile(fd, root+"/"+rel), nil
		case e == syscall.EINTR:
			continue
		case e == syscall.EAGAIN && again < openBelowTries:
			again++
			continue
		case e == syscall.EAGAIN:
			return openPartWise(rootFd, root, rel)
		case openat2Refused(e):
			openBelowPartWise.Store(true)
			return openPartWise(rootFd, root, rel)
		}
		return nil, &fs.PathError{Op: "open", Path: root + "/" + rel, Err: e}
	}
}

// openPartWise: openBelow one part at a time from rootFd (openat), each
// folder on the way with O_DIRECTORY|O_NOFOLLOW: a link is never gone
// through, whatever was swapped in after the path was looked at. A link
// in a folder's place on the way fails as no folder (ENOTDIR, which
// Linux gives O_DIRECTORY|O_NOFOLLOW on a link), one in the file's place
// as a link (ELOOP: linkInPlace). An absolute rel and every part ".."
// are refused (EXDEV), stricter than openat2, which refuses only a ".."
// that leaves the root. rootFd stays open.
func openPartWise(rootFd int, root, rel string) (*os.File, error) {
	p := filepath.Join(root, filepath.FromSlash(rel))
	parts := strings.Split(rel, "/")
	if parts[0] == "" || slices.Contains(parts, "..") {
		return nil, &fs.PathError{Op: "open", Path: p, Err: syscall.EXDEV}
	}
	dir := rootFd
	for _, part := range parts[:len(parts)-1] {
		next, err := openAt(dir, part, syscall.O_DIRECTORY|syscall.O_NOFOLLOW)
		if dir != rootFd {
			syscall.Close(dir)
		}
		if err != nil {
			return nil, &fs.PathError{Op: "open", Path: p, Err: err}
		}
		dir = next
	}
	fd, err := openAt(dir, parts[len(parts)-1], openFlags)
	if dir != rootFd {
		syscall.Close(dir)
	}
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
