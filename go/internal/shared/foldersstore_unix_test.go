//go:build unix

package shared

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/taskmodel"
)

// One folder of a user's that can't be read hides only itself: the
// closed lists of the user's other removed private spaces are still
// found (ClosedPrivateOwners), so a page's move re-points their links.
func TestAnUnreadableFolderHidesNoOtherClosedLists(t *testing.T) {
	cn := testShared(t, map[string]string{"main/index": "# Home\n"})
	accesstest.Users(t, cn.Access, "alice")
	cn.PageStore()
	accesstest.ByHand(t, cn.Access, layouttest.Private("alice", "old", "_tasks/tasks.json"), plaintest.TextPtr("[]\n"))
	foldersStoresSplit(t, cn)
	locked := filepath.Join(cn.Cfg.Data, "~", "alice", "locked")
	if err := os.MkdirAll(filepath.Join(locked, "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	got := cn.closedPrivateOwners(cn.TaskFiles.EveryOwner())
	if !slices.Contains(got, taskmodel.PrivateSpaceOwner("alice", "old")) {
		t.Errorf("closed owners %v: alice's removed space old is lost to an unreadable folder beside it", got)
	}
}
