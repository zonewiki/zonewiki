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
	if os.Geteuid() == 0 {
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
