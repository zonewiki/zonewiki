//go:build !linux

package wiki

import (
	"os"
	"time"
)

// ChangeTime: elsewhere the modification time stands in for it.
func ChangeTime(st os.FileInfo) time.Time { return st.ModTime() }
