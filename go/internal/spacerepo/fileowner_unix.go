// Who owns a file (fileOwner), for the check of a repository's folder.

//go:build unix

package spacerepo

import (
	"errors"
	"os"
	"syscall"
)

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
