// Whose a file is, on a system that says it.

//go:build unix

package adopt

import (
	"io/fs"
	"syscall"
)

// ownerOf: the uid that owns the file info describes, read as Lstat read
// it (a symlink's own); false where the system doesn't say.
func ownerOf(info fs.FileInfo) (int, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(st.Uid), true
}
