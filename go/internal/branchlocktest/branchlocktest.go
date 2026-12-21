// Package branchlocktest makes git refuse every commit in a repository,
// for the tests of a commit git refuses: Zonewiki's git runs no hook (a
// pre-commit that fails was the tests' way), so a test locks the branch's
// ref as another git would while it moves it. A test file can't be
// imported, so this is a package; it imports nothing of Zonewiki, so the
// tests of every package, store's too, share it.
package branchlocktest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Lock: dir's repository (dir/.git) refuses every commit from here on,
// until Unlock: its branch's ref is locked, so no commit can move it.
// Files a write placed and git add staged stay as they are.
func Lock(t testing.TB, dir string) {
	t.Helper()
	if err := os.WriteFile(lockFile(t, dir), nil, 0o666); err != nil {
		t.Fatal(err)
	}
}

// Unlock: dir's repository commits again (Lock's lock gone).
func Unlock(t testing.TB, dir string) {
	t.Helper()
	if err := os.Remove(lockFile(t, dir)); err != nil {
		t.Fatal(err)
	}
}

// lockFile: the lock of the branch dir's HEAD names.
func lockFile(t testing.TB, dir string) string {
	t.Helper()
	git := filepath.Join(dir, ".git")
	head, err := os.ReadFile(filepath.Join(git, "HEAD"))
	ref, ok := strings.CutPrefix(strings.TrimSpace(string(head)), "ref: ")
	if err != nil || !ok {
		t.Fatalf("HEAD of %s: %v %q", dir, err, head)
	}
	return filepath.Join(git, filepath.FromSlash(ref)+".lock")
}
