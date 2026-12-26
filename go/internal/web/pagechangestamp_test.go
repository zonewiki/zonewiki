package web

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// pageChangeStampWiki: a wiki with git whose page p is committed, its
// server, and p's file.
func pageChangeStampWiki(t *testing.T) (*wiki.Wiki, *Server, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	storetest.GitOn(t, wk.Store)
	path := filepath.Join(wk.Store.Cfg.Data, "main/p.md")
	wikitest.WritePage(t, wk, "main/p.md")
	storetest.Commit(t, wk.Store, "", "Add p", path)
	return wk, web(wk), path
}

// A page rewritten by hand at the same size with its mtime set back is
// asked of git again, and shows its Commit button: what is kept goes by
// the page's stamp from the store (change time, size, inode).
func TestLastChangedAsksAgainAfterARewriteWithItsMtimeSetBack(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a file's mtime set back")
	_, sv, path := pageChangeStampWiki(t)
	if _, commit, _ := sv.lastChanged("main/p", path, "P"); commit != nil {
		t.Fatalf("committed: %v", commit)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# Q\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	before := sv.changeLookups.Load()
	if _, commit, _ := sv.lastChanged("main/p", path, "P"); commit == nil || sv.changeLookups.Load()-before != 1 {
		t.Errorf("after the rewrite: %v, asked %d", commit, sv.changeLookups.Load()-before)
	}
}

// A page the store can't look at (a link put in its file's place, which
// the store reads through none) shows no change and no Commit, and
// nothing is kept for it.
func TestLastChangedShowsNothingForAPageTheStoreCantLookAt(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a link in a page's place")
	wk, sv, path := pageChangeStampWiki(t)
	other := filepath.Join(wk.Store.Cfg.Data, "main/other.md")
	if err := os.Rename(path, other); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, path); err != nil {
		t.Fatal(err)
	}
	if changed, commit, _ := sv.lastChanged("main/p", path, "P"); changed != nil || commit != nil {
		t.Errorf("a link in the page's place: %+v %+v", changed, commit)
	}
	sv.pageChanges.Lock()
	_, kept := sv.pageChanges.pages["main/p"]
	sv.pageChanges.Unlock()
	if kept {
		t.Error("kept a change for it")
	}
}
