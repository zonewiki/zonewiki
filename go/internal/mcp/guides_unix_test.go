//go:build unix

package mcp

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/wiki/wikitest"
)

// A folder that can't be read hides only itself from read_guides' list of
// the folders with guides (guidedFolders): the others are still named.
func TestAnUnreadableFolderHidesNoOtherGuidedFolder(t *testing.T) {
	wk := wikitest.New(t, mcpGuidesPages)
	wikitest.WithUsers(t, wk, "alice", "bob")
	shut := filepath.Join(wk.Store.Cfg.Data, "main", "shut")
	if err := os.MkdirAll(shut, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
	var folders []string
	found, _ := toolsFor(wk).guidedFolders(access.AsUser("alice"))
	for _, f := range found {
		folders = append(folders, f[0])
	}
	if !slices.Equal(folders, []string{"main", "main/garden"}) {
		t.Errorf("guided folders beside an unreadable one: %q, want main and its garden", folders)
	}
}
