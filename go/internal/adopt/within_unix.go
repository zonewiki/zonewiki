// Whether an opened folder lies in another, on a system that says so of
// the folder itself.

//go:build unix

package adopt

import (
	"os"

	"golang.org/x/sys/unix"
)

// within: whether the opened folder dir is the folder of, or lies below it:
// dir and each folder up from it, asked of dir itself (".."), whatever its
// path names by now, held against of by device and inode, so in any spelling
// and with any link on the way.
func within(dir, of *os.Root) (bool, error) {
	at, err := dir.Open(".")
	if err != nil {
		return false, err
	}
	defer at.Close()
	top, err := of.Open(".")
	if err != nil {
		return false, err
	}
	defer top.Close()
	var want, last unix.Stat_t
	if err := unix.Fstat(int(top.Fd()), &want); err != nil {
		return false, err
	}
	for up := "."; ; up += "/.." {
		var st unix.Stat_t
		if err := unix.Fstatat(int(at.Fd()), up, &st, 0); err != nil {
			return false, err
		}
		switch {
		case st.Dev == want.Dev && st.Ino == want.Ino:
			return true, nil
		case up != "." && st.Dev == last.Dev && st.Ino == last.Ino: // the system's root, its own parent
			return false, nil
		}
		last = st
	}
}
