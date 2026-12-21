package branchlocktest

import (
	"os/exec"
	"testing"
)

// branchLockGit: git with args in dir, without hooks, as Zonewiki runs it;
// whether it succeeded.
func branchLockGit(t *testing.T, dir string, args ...string) bool {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=/dev/null", "-c", "user.name=T", "-c", "user.email=t@example.com"}, args...)...)
	cmd.Dir = dir
	return cmd.Run() == nil
}

// A locked repository refuses a commit and keeps its branch; unlocked, the
// same commit is made.
func TestLockRefusesCommitsUntilUnlock(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	if !branchLockGit(t, dir, "init", "-q") || !branchLockGit(t, dir, "commit", "-q", "--allow-empty", "-m", "A") {
		t.Fatal("no repository")
	}
	Lock(t, dir)
	if branchLockGit(t, dir, "commit", "-q", "--allow-empty", "-m", "B") {
		t.Fatal("a locked repository committed")
	}
	Unlock(t, dir)
	if !branchLockGit(t, dir, "commit", "-q", "--allow-empty", "-m", "B") {
		t.Fatal("an unlocked repository refused")
	}
}
