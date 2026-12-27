//go:build linux || darwin

package spacerepo

import (
	"errors"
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

// A folder whose owner can't be asked is refused, never taken for the
// runner's; a repository named by a relative path is the one beside the
// .git file, and a .git file that names none is left to the check after it.
func TestFolderOwnerErrorAsksWhatGitWouldRead(t *testing.T) {
	t.Parallel()
	loop := filepath.Join(t.TempDir(), "loop")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	mem := "/proc/self/mem" // the runner's own, and even root can't read its first byte
	cases := map[string]struct {
		put  func(git string) error
		want string // the refusal's words, "": none
	}{
		"a .git that can't be looked at": {func(git string) error { return os.Symlink(loop, git) }, "can't be told"},
		"one naming what can't be":       {func(git string) error { return os.WriteFile(git, []byte("gitdir: "+loop), 0o666) }, "can't be told"},
		"one naming it by a relative path": {func(git string) error {
			return errors.Join(os.Symlink(loop, filepath.Join(filepath.Dir(git), "beside")), os.WriteFile(git, []byte("gitdir: beside\n"), 0o666))
		}, "can't be told"},
		"a .git file that can't be read": {func(git string) error { return os.Symlink(mem, git) }, "can't be told"},
		"a .git file naming none":        {func(git string) error { return os.WriteFile(git, []byte("nothing\n"), 0o666) }, ""},
	}
	if _, err := os.Stat(mem); err != nil {
		delete(cases, "a .git file that can't be read") // no /proc
	}
	for name, c := range cases {
		dir := t.TempDir()
		if err := c.put(filepath.Join(dir, ".git")); err != nil {
			t.Fatal(err)
		}
		if err := FolderOwnerError(dir); (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}
