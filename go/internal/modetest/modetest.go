// Package modetest says whether a file's mode holds against this process,
// for the tests of a file or folder Zonewiki can't read
// (docs/spec/testing.md, Where tests live). A test file can't be
// imported, so this is a package; it imports nothing of Zonewiki, so
// every package's tests can, the lowest too (atomicfile).
package modetest

import (
	"os"
	"path/filepath"
	"testing"
)

// FolderModeHolds: a folder of mode 000 can't be listed by this process,
// found by trying rather than by who it runs as: root with DAC_OVERRIDE or
// DAC_READ_SEARCH lists it, root without them (./run.sh's setpriv) can't.
// A test of a file or folder Zonewiki can't read skips where it's false.
func FolderModeHolds(t testing.TB) bool {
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

// Unreadable: path (a file or a folder) made mode 000 until the test
// ends, its mode before given back then; the test skips where a mode
// doesn't hold against this process (FolderModeHolds).
func Unreadable(t testing.TB, path string) {
	t.Helper()
	if !FolderModeHolds(t) {
		t.Skip("this process reads past a file's mode")
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, st.Mode().Perm()) })
}
