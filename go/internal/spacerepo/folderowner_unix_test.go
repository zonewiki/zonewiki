//go:build linux || darwin

package spacerepo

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
	if err := FolderOwnerError(dir); err != nil {
		t.Fatalf("own folder: %v", err)
	}
	if err := FolderOwnerError(filepath.Join(dir, "missing")); err != nil {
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
	if err := FolderOwnerError(dir); err == nil || !strings.Contains(err.Error(), other) {
		t.Errorf("another user's repository %s: %v", other, err)
	}
}
