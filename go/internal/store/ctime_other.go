// A file's change time elsewhere than Linux: its modification time.

//go:build !linux

package store

import (
	"os"
	"time"
)

// ChangeTime: elsewhere the modification time stands in for it.
func ChangeTime(st os.FileInfo) time.Time { return st.ModTime() }
