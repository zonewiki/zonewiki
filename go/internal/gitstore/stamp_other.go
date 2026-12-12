// A file's stamp and change time elsewhere than Linux: the modification
// time and size, as the caches compare them today.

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
