package pages

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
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
	accesstest.Land(t, cn.Access, "alice", "The link", map[string]string{layouttest.Space("dev", "links.md"): "See [[/dev/x]].\n"})
	if _, _, err := cn.RenamePageOp(ph, alice, "ops/../dev/./x", "dev/./y2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "links.md"))); got != "See [[/dev/y2]].\n" {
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
	accesstest.Land(t, cn.Access, "alice", "The folder", map[string]string{layouttest.Space("dev", "f/a.md"): "# A\n"})
	if _, _, _, err := cn.MoveFolderOp(ph, alice, "ops/../dev/f/", "dev/./g", "", ""); err != nil {
		t.Fatal(err)
	}
	if accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "g/a.md"))) != "# A\n" {
		t.Error("the page didn't move")
	}
	if log := movesLast(t, cn, layouttest.Space("dev", "g/a.md")).Msg; strings.Contains(log, "..") || strings.Contains(log, "/./") || log != "Move dev/f/ to dev/g/" {
		t.Errorf("the commit's message names the dirty name: %s", log)
	}
}
