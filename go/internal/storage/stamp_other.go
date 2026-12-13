// A file's stamp elsewhere than Linux: the modification time and size.

//go:build !linux

package storage

import "io/fs"

// FileStampNumbers: the file's mtime in nanoseconds and its size; no
// inode.
func FileStampNumbers(st fs.FileInfo) (a, b, c int64) { return st.ModTime().UnixNano(), st.Size(), 0 }
