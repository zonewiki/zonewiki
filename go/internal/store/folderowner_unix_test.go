//go:build linux || darwin

package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The owner check without a Store: nil on a folder of the
// user who runs, an error naming the folder once another user owns it,
// or the repository its .git file names; a folder not there is left to
// the checks after it.
func TestFolderOwnerErrorWithoutStore(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.Mkdir(repo, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: "+repo+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := folderOwnerError(dir); err != nil {
		t.Fatalf("own folder: %v", err)
	}
	if err := folderOwnerError(filepath.Join(dir, "missing")); err != nil {
		t.Errorf("a folder not there: %v", err)
	}
	other := "/" // root's: another user's for a user
	if os.Geteuid() == 0 {
		if err := os.Lchown(repo, 54321, -1); err != nil {
			t.Fatal(err)
		}
		other = repo
	}
	if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: "+other+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := folderOwnerError(dir); err == nil || !strings.Contains(err.Error(), other) {
		t.Errorf("another user's repository %s: %v", other, err)
	}
}

// The free space of a folder's file system is told; a folder not there
// is an error.
func TestFolderFreeBytesWithoutStore(t *testing.T) {
	t.Parallel()
	if n, err := FreeBytes(t.TempDir()); err != nil || n == 0 {
		t.Errorf("free bytes: %d %v", n, err)
	}
	if _, err := FreeBytes(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("a folder not there: no error")
	}
}
