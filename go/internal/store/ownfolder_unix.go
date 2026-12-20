// Whether a folder (of public/ or the docs found from the binary) is the
// user's own: theirs or root's, and nobody else may write to it.

//go:build unix

package store

import (
	"os"
	"syscall"
)

// OwnFolder: path (a folder or a file) is whoever runs Zonewiki's or root's,
// and nobody else may write to it (its group may: a user's own group, with
// a umask of 002). What it links to is what counts.
func OwnFolder(path string) bool {
	st, err := os.Stat(path)
	if err != nil {
		return false
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return (sys.Uid == 0 || int(sys.Uid) == os.Geteuid()) && st.Mode().Perm()&0o002 == 0
}

// fileOwner: the uid that owns path (what it links to counts); ok false
// where it can't be read.
func fileOwner(path string) (uid int, ok bool) {
	st, err := os.Stat(path)
	if err != nil {
		return 0, false
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(sys.Uid), true
}

// SameDevice: the paths a and b (what they link to counts) are on one
// file system, so that a rename between them can't fail with EXDEV; an
// error where either can't be looked at.
func SameDevice(a, b string) (bool, error) {
	var sa, sb syscall.Stat_t
	if err := syscall.Stat(a, &sa); err != nil {
		return false, &os.PathError{Op: "stat", Path: a, Err: err}
	}
	if err := syscall.Stat(b, &sb); err != nil {
		return false, &os.PathError{Op: "stat", Path: b, Err: err}
	}
	return sa.Dev == sb.Dev, nil
}

// CanWrite: nil where the user who runs may write in path (a folder: make
// and remove entries in it, which a rename of the folder to another
// parent needs too, for its ".."); else why not.
func CanWrite(path string) error {
	if err := syscall.Access(path, 0x2); err != nil { // W_OK
		return &os.PathError{Op: "access", Path: path, Err: err}
	}
	return nil
}
