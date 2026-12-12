//go:build sqlitestore

package sqlitestore

import (
	"os"
	"path/filepath"
	"testing"
)

// folderModeHolds: a folder of mode 000 can't be listed by this process,
// found by trying rather than by who it runs as: root with DAC_OVERRIDE or
// DAC_READ_SEARCH lists it, root without them (./run.sh's setpriv) can't.
// A test of a file or folder Zonewiki can't read skips where it's false.
func folderModeHolds(t *testing.T) bool {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "locked")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	_, err := os.ReadDir(dir)
	if err := os.Chmod(dir, 0o700); err != nil { // for TempDir's cleanup
		t.Fatal(err)
	}
	return err != nil
}
