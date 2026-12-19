package pages

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
)

// A rename given a page's name through "." and ".." moves that page and
// re-points its links to the clean name, as every door's cleaned name
// does: content cleans it where it enters (entryName), never trusting
// the door to have.
func TestARenameOfADirtyNameMovesItsLinks(t *testing.T) {
	cn, _ := gitMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	storeLand(t, cn, "alice", "The link", map[string]string{layouttest.Space("dev", "links.md"): "See [[spaces/dev/x]].\n"})
	if _, _, err := cn.RenamePageOp(ph, alice, "spaces/ops/../dev/./x", "spaces/dev/./y2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "links.md"))); got != "See [[spaces/dev/y2]].\n" {
		t.Errorf("the link: %q", got)
	}
	if log := movesLast(t, cn, layouttest.Space("dev", "y2.md")).Msg; strings.Contains(log, "..") || strings.Contains(log, "/./") {
		t.Errorf("the commit's message names the dirty name: %s", log)
	}
}

// A folder's move given through "." and ".." moves the clean folder, its
// commit naming only the clean names.
func TestAFolderMoveOfADirtyNameNamesTheCleanOne(t *testing.T) {
	cn, _ := gitMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	storeLand(t, cn, "alice", "The folder", map[string]string{layouttest.Space("dev", "f/a.md"): "# A\n"})
	if _, _, _, err := cn.MoveFolderOp(ph, alice, "spaces/ops/../dev/f/", "spaces/dev/./g", "", ""); err != nil {
		t.Fatal(err)
	}
	if storeFile(t, cn, filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "g/a.md"))) != "# A\n" {
		t.Error("the page didn't move")
	}
	if log := movesLast(t, cn, layouttest.Space("dev", "g/a.md")).Msg; strings.Contains(log, "..") || strings.Contains(log, "/./") || log != "Move spaces/dev/f/ to spaces/dev/g/" {
		t.Errorf("the commit's message names the dirty name: %s", log)
	}
}
