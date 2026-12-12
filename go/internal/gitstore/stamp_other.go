// A file's stamp and change time elsewhere than Linux: the modification
// time and size, as the caches compare them today; and a page's file
// opened as os.Open opens it (Read's os.SameFile keeps a link swapped in
// from being read).

//go:build !linux

package gitstore

import (
	"io/fs"
	"time"
)

// stampNumbers: the file's mtime in nanoseconds and its size; no inode.
func stampNumbers(st fs.FileInfo) (a, b, c int64) { return st.ModTime().UnixNano(), st.Size(), 0 }

// changeTime: elsewhere the modification time stands in for it.
func changeTime(st fs.FileInfo) time.Time { return st.ModTime() }

// openFlags: none beside O_RDONLY.
const openFlags = 0

// linkInPlace: an open with no flags tells no link apart.
func linkInPlace(error) bool { return false }
