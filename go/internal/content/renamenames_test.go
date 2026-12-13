package content

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
)

// A rename given a page's name through "." and ".." moves that page and
// re-points its links to the clean name, as every door's cleaned name
// does: content cleans it where it enters (entryName), never trusting
// the door to have.
func TestARenameOfADirtyNameMovesItsLinks(t *testing.T) {
	cn, _ := gitMoveWiki(t)
	alice := access.AsUser("alice")
	putFile(t, cn, "spaces/dev/links.md", []byte("See [[spaces/dev/x]].\n"))
	if err := cn.GitCommit("alice", "The link", cn.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cn.RenamePageOp(alice, "spaces/ops/../dev/./x", "spaces/dev/./y2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, filepath.Join(cn.Cfg.Data, "spaces/dev/links.md")); got != "See [[spaces/dev/y2]].\n" {
		t.Errorf("the link: %q", got)
	}
	if log := strings.TrimSpace(gitOf(t, cn, "log", "-1", "--format=%s")); strings.Contains(log, "..") || strings.Contains(log, "/./") {
		t.Errorf("the commit's message names the dirty name: %s", log)
	}
}

// A folder's move given through "." and ".." moves the clean folder, its
// commit naming only the clean names.
func TestAFolderMoveOfADirtyNameNamesTheCleanOne(t *testing.T) {
	cn, _ := gitMoveWiki(t)
	alice := access.AsUser("alice")
	putFile(t, cn, "spaces/dev/f/a.md", []byte("# A\n"))
	if err := cn.GitCommit("alice", "The folder", cn.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := cn.MoveFolderOp(alice, "spaces/ops/../dev/f/", "spaces/dev/./g", "", ""); err != nil {
		t.Fatal(err)
	}
	if fileText(t, filepath.Join(cn.Cfg.Data, "spaces/dev/g/a.md")) != "# A\n" {
		t.Error("the page didn't move")
	}
	if log := strings.TrimSpace(gitOf(t, cn, "log", "-1", "--format=%s")); strings.Contains(log, "..") || strings.Contains(log, "/./") || log != "Move spaces/dev/f/ to spaces/dev/g/" {
		t.Errorf("the commit's message names the dirty name: %s", log)
	}
}
