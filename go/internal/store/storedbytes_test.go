package store

import (
	"os"
	"path/filepath"
	"testing"
)

// A repository that was there stays, whatever its attributes are.
func TestGitSetupKeepsARepositoryThatWasThere(t *testing.T) {
	t.Parallel()
	st := mainByHand(t)
	dir := filepath.Join(st.Cfg.Data, "main")
	makeRepoGit(t, dir, "init", "-q")
	info := filepath.Join(dir, ".git", "info")
	if err := os.MkdirAll(filepath.Join(info, "attributes"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(info, "attributes")); err != nil {
		t.Errorf("the repository went: %v", err)
	}
}
