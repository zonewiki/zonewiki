// A file's change time on Linux (st_ctime), the page list's "created".

package store

import (
	"os"
	"syscall"
	"time"
)

// ChangeTime is a file's ctime (st_ctime on Linux, which has no
// st_birthtime): what the page list calls "created".
func ChangeTime(st os.FileInfo) time.Time {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return time.Unix(s.Ctim.Sec, s.Ctim.Nsec)
	}
	return st.ModTime()
}
