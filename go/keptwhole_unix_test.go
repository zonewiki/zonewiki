//go:build unix

package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// adopt is the git store's: in a build that keeps the wiki in one store
// (SQLite, here an opener never asked to open) it refuses with that reason alone, writes no lock of adopt's and touches nothing, while
// the git build takes the same folder. Not parallel: the opener is the
// process's.
func TestAdoptIsTheGitStoresOnSQLiteToo(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	run := func() (int, string) {
		code, _, said := adoptFrameRun(getenv, "SRC", "dev", "+alice:owns", "--dry-run")
		return code, said
	}
	t.Cleanup(func() { store.UseStore(nil) })
	store.UseStore(&store.Opener{Caps: storage.Caps{History: true}, Open: func(string, storage.NameRules, bool) (storage.Store, error) {
		t.Error("the store is opened")
		return nil, errors.New("not opened")
	}})
	if code, said := run(); code != 3 || strings.Join(adoptFrameRefused(said), " ") != "store" || !strings.Contains(said, "keeps the wiki in a database") {
		t.Errorf("adopt in a store of its own: %d %q, want store refused alone", code, said)
	}
	if _, err := os.Lstat(store.AdoptLockPath(dir)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("adopt's lock is there (%v), want none made", err)
	}
	store.UseStore(nil)
	if code, said := run(); code != 0 {
		t.Errorf("adopt on git: %d %q, want it to run", code, said)
	}
}

// A folder with no format file is a new wiki to an export, with nothing to
// export, on git alone: in a store that keeps the wiki whole it is no new
// folder, and one whose format can't be read is an error on both.
func TestAnExportsNewFolderIsGitsOnSQLiteToo(t *testing.T) {
	t.Cleanup(func() { store.UseStore(nil) })
	for _, git := range []bool{true, false} {
		if store.UseStore(nil); !git {
			store.UseStore(&store.Opener{})
		}
		wk := wiki.NewWiki()
		c, err := wk.Store.LoadWiki(transferSpacesEnv(t.TempDir()))
		if err != nil {
			t.Fatal(err)
		}
		wk.Store.Cfg = c
		if fresh, err := newFolder(wk); err != nil || fresh != git {
			t.Errorf("git %v: no format file: new %v, %v; want %v", git, fresh, err, git)
		}
		p := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(store.FormatFileName))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("four\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		if _, err := newFolder(wk); err == nil {
			t.Errorf("git %v: an unread format: no error", git)
		}
	}
}
