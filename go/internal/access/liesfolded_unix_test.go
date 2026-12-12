//go:build unix

package access

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A folder on the way that can't be listed is no proof that nothing of
// the name lies there: the name reads as taken (fail closed); one that
// isn't there is nothing, and a listed one answers as it holds.
func TestLiesFoldedTakesAFolderItCantList(t *testing.T) {
	if !folderModeHolds(t) {
		t.Skip("root lists any folder")
	}
	dir := t.TempDir()
	locked := filepath.Join(dir, "spaces", "~")
	if err := os.MkdirAll(filepath.Join(locked, "Alice"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !liesFolded(dir, strings.Split("spaces/~/alice", "/")) || liesFolded(dir, strings.Split("spaces/~/bob", "/")) {
		t.Fatal("a listed folder doesn't answer as it holds")
	}
	if liesFolded(dir, strings.Split("nowhere/~/bob", "/")) {
		t.Error("a folder that isn't there holds bob")
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	if !liesFolded(dir, strings.Split("spaces/~/bob", "/")) {
		t.Error("a folder that can't be listed reads as holding nothing")
	}
}

// A spaces/ or spaces/~/ that can't be listed is no proof that nothing
// stray lies there: the start's warnings get the error, not an empty list.
func TestStrayFoldersCantBeListed(t *testing.T) {
	if !folderModeHolds(t) {
		t.Skip("root lists any folder")
	}
	ac := testAccess(t, map[string]string{"spaces/~/carol/c": "# C\n", "spaces/loose": "# L\n"})
	users := filepath.Join(ac.Cfg.Data, "spaces", "~")
	if err := os.Chmod(users, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(users, 0o755) })
	if got, err := ac.StrayPrivate(); err == nil {
		t.Errorf("spaces/~/ unlisted reads as %v", got)
	}
	spaces := filepath.Dir(users)
	if err := os.Chmod(spaces, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(spaces, 0o755) })
	if got, err := ac.StraySpaces(); err == nil {
		t.Errorf("spaces/ unlisted reads as %v", got)
	}
	if got, err := ac.StrayPrivate(); err == nil {
		t.Errorf("spaces/ unlisted reads as %v", got)
	}
}
