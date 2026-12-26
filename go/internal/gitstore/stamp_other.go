// A file's change time elsewhere than Linux: the modification time (its
// stamp is storage.FileStamp's); and a page's file opened as os.Open
// opens it (Read's os.SameFile keeps a link swapped in
// from being read).

//go:build !linux

package gitstore

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// changeTime: elsewhere the modification time stands in for it.
func changeTime(st fs.FileInfo) time.Time { return st.ModTime() }

// looker: the lstat of an entry of dir, by its path: whoever uses it asks
// throughNoLink afterwards.
func looker(*os.File) func(fs.DirEntry) (fs.FileInfo, error) { return fs.DirEntry.Info }

// throughNoLink: nil where p leads to the open folder dir and through no
// link; ENOTDIR where a link was swapped in on the way (openBelow follows
// it here).
func throughNoLink(dir *os.File, p string) error {
	if resolved, err := resolveStrictly(p); err != nil {
		return err
	} else if resolved != p {
		return &fs.PathError{Op: "open", Path: p, Err: syscall.ENOTDIR}
	}
	at, err := os.Lstat(p)
	if err != nil {
		return err
	}
	if is, err := dir.Stat(); err != nil {
		return err
	} else if !os.SameFile(at, is) {
		return &fs.PathError{Op: "open", Path: p, Err: syscall.ENOTDIR}
	}
	return nil
}

// openFlags: none beside O_RDONLY.
const openFlags = 0

// linkInPlace: an open with no flags tells no link apart.
func linkInPlace(error) bool { return false }

// openInRoot: the file rel (a clean slash path) in the folder root, as
// os.Open opens it: a folder on the way swapped for a link after the path
// was looked at is gone through here (Read's os.SameFile still keeps a
// file other than the one judged from being read).
func openInRoot(root, rel string) (*os.File, error) {
	return os.Open(filepath.Join(root, filepath.FromSlash(rel)))
}

// openRoot: no folder held elsewhere (openBelow opens by the path).
func openRoot(string) (int, error) { return -1, nil }

// closeRoot: nothing to close (openRoot).
func closeRoot(int) {}

// openBelow: openInRoot; rootFd is not used.
func openBelow(_ int, root, rel string) (*os.File, error) { return openInRoot(root, rel) }
