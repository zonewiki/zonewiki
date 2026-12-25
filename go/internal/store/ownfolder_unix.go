// Whether a folder (of public/ or the docs found from the binary) is the
// user's own: theirs or root's, and nobody else may write to it.

//go:build unix

package store

import (
	"errors"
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

// fileOwner: the uid that owns path (what it links to counts), or why it
// can't be told.
func fileOwner(path string) (uid int, err error) {
	st, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, errors.New("the system names no owner")
	}
	return int(sys.Uid), nil
}
