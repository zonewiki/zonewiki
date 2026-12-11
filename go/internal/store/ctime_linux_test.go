package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// ctimeInfo: a file's facts with no stat_t behind them.
type ctimeInfo struct{ os.FileInfo }

func (ctimeInfo) Sys() any           { return nil }
func (ctimeInfo) ModTime() time.Time { return time.Unix(1_000_000, 0) }

// ChangeTime is the file's ctime, not its mtime: an mtime set back leaves
// the ctime at the time of the change; facts without a stat_t give the
// mtime.
func TestChangeTimeIsTheFilesCtime(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "a.md")
	if err := os.WriteFile(p, []byte("# A\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	old := time.Unix(1_000_000, 0)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := ChangeTime(fi); got.Equal(fi.ModTime()) || time.Since(got) > time.Hour || time.Until(got) > time.Minute {
		t.Errorf("ctime %v, mtime %v", got, fi.ModTime())
	}
	if got := ChangeTime(ctimeInfo{fi}); !got.Equal(old) {
		t.Errorf("without a stat_t: %v", got)
	}
}
