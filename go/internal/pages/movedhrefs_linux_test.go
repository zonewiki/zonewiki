package pages

// A folder move's pages with relative links to uploads, landed or stopped
// part way (design 6a, What a stop mid-move leaves): a page's rewritten
// text lands in the same landing as its rename, so no stop leaves a page
// whose links were written for a path it isn't at.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
)

// movedHrefsFolder: a folder f in dev of gitMoveWiki, its pages linking
// to dev's uploads relatively (and c, when big, one no write may hold
// under limitWrites), committed; the texts by their path in dev.
func movedHrefsFolder(t *testing.T, big bool) (*Pages, map[string]string) {
	t.Helper()
	cn, _ := gitMoveWiki(t)
	texts := map[string]string{"f/a.md": "![a](../_assets/a.png)\n", "f/sub/b.md": "<img src=\"../../_assets/b.png\">\n"}
	if big {
		texts["f/c.md"] = "[c](../_assets/c.pdf)\n" + strings.Repeat("x", int(writeLimit+1<<20)) + "\n"
	}
	for rel, s := range texts {
		movesPutFile(t, cn, layouttest.Space("dev", rel), []byte(s))
	}
	movesCommitAll(t, cn, "alice", "Pages")
	return cn, texts
}

// A folder move within a space lands each page's text, its links written
// from its new folder, in the one commit that renames it.
func TestAFolderMovesRewrittenLinksLandWithItsRenames(t *testing.T) {
	storeOnDiskOnly(t, "the commit a folder move makes, read with git")
	t.Parallel()
	cn, _ := movedHrefsFolder(t, false)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	from, to := layouttest.Space("dev", "f"), layouttest.Space("dev", "g/f")
	if _, _, _, err := cn.MoveFolderOp(ph, alice, from, to, "", folderYes(cn, alice, from, to)); err != nil {
		t.Fatal(err)
	}
	for rel, w := range map[string]string{"g/f/a.md": "![a](../../_assets/a.png)\n", "g/f/sub/b.md": "<img src=\"../../../_assets/b.png\">\n"} {
		if got := gitOf(t, cn, layouttest.Space("dev"), "show", "HEAD:"+rel); got != w {
			t.Errorf("%s as committed: %q, want %q", rel, got, w)
		}
	}
	names := gitOf(t, cn, layouttest.Space("dev"), "show", "--name-status", "--format=", "HEAD")
	for _, rel := range []string{"f/a.md", "f/sub/b.md"} {
		if !strings.Contains(names, "D\t"+rel) && !strings.Contains(names, rel+"\t") {
			t.Errorf("%s isn't renamed in the commit that writes its links:\n%s", rel, names)
		}
	}
	if st := gitOf(t, cn, layouttest.Space("dev"), "status", "--porcelain"); strings.TrimSpace(st) != "" {
		t.Errorf("left outside the commit: %s", st)
	}
}

// A folder move stopped by a page that can't be written where it goes
// leaves every page where it was, with the links it had: none moved with
// its links unwritten, none left with links written for where it didn't
// go; nothing committed or left outside git.
func TestAFolderMoveStoppedPartWayLeavesEachPagesLinksAsTheyWere(t *testing.T) {
	storeOnDiskOnly(t, "a write stopped by the process's limit on a file's size on disk")
	t.Parallel()
	if !aloneInAChild(t) {
		return
	}
	cn, texts := movedHrefsFolder(t, true)
	ph := sharedtest.HoldPages(t, cn)
	head := gitOf(t, cn, layouttest.Space("dev"), "rev-parse", "HEAD")
	alice := access.AsUser("alice")
	from, to := layouttest.Space("dev", "f"), layouttest.Space("dev", "g/f")
	var err error
	limitWrites(t, func() { _, _, _, err = cn.MoveFolderOp(ph, alice, from, to, "", folderYes(cn, alice, from, to)) })
	if err == nil {
		t.Fatal("moved")
	}
	for rel, s := range texts {
		if got, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, layouttest.Space("dev", rel))); string(got) != s {
			t.Errorf("%s now %.60q", rel, got)
		}
	}
	if _, err := os.Stat(filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "g"))); err == nil {
		if out := gitOf(t, cn, layouttest.Space("dev"), "status", "--porcelain", "--untracked-files=all"); strings.TrimSpace(out) != "" {
			t.Errorf("left outside git: %s", out)
		}
	}
	if gitOf(t, cn, layouttest.Space("dev"), "rev-parse", "HEAD") != head {
		t.Error("committed")
	}
}
