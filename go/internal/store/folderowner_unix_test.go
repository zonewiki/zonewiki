//go:build linux || darwin

package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The owner check without a Store (the format's): nil on a folder of the
// user who runs, an error naming the folder once another user owns it,
// or the repository its .git file names; a folder not there is left to
// the checks after it.
func TestFolderOwnerErrorWithoutStore(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.Mkdir(repo, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: "+repo+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := FolderOwnerError(dir); err != nil {
		t.Fatalf("own folder: %v", err)
	}
	if err := FolderOwnerError(filepath.Join(dir, "missing")); err != nil {
		t.Errorf("a folder not there: %v", err)
	}
	if err := os.Lchown(repo, 54321, -1); err != nil {
		t.Skipf("can't give a file to another user: %v", err)
	}
	if err := FolderOwnerError(dir); err == nil || !strings.Contains(err.Error(), repo) {
		t.Errorf("another user's repository: %v", err)
	}
}

// Two folders of one file system are on one device; a path that isn't
// there is an error, never "the same".
func TestFolderSameDeviceWithoutStore(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o777); err != nil {
		t.Fatal(err)
	}
	if same, err := SameDevice(dir, sub); err != nil || !same {
		t.Errorf("one file system: %v %v", same, err)
	}
	if _, err := SameDevice(dir, filepath.Join(dir, "missing")); err == nil {
		t.Error("a path not there: no error")
	}
	if _, err := SameDevice(filepath.Join(dir, "missing"), dir); err == nil {
		t.Error("a first path not there: no error")
	}
}

// The free space of a folder's file system is told; a folder not there
// is an error.
func TestFolderFreeBytesWithoutStore(t *testing.T) {
	if n, err := FreeBytes(t.TempDir()); err != nil || n == 0 {
		t.Errorf("free bytes: %d %v", n, err)
	}
	if _, err := FreeBytes(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("a folder not there: no error")
	}
}
