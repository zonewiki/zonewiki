package access

// PageNamed: the page-name gate that asks no file of a store that keeps
// none (B6.8c1a), git's answers SafePath's.

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// pageNamedSQLiteOpen: the SQLite store's opener for a test, set in the
// build with the tag sqlitestore alone (pagenamed_sqlite_test.go); nil:
// the tests on it are skipped.
var pageNamedSQLiteOpen func(t testing.TB) func(db string, rules storage.NameRules, sync bool) (storage.Store, error)

// pageNamedOnSQLite: testAccess on the SQLite store (store.OpenStore, put
// back when the test ends); skipped in a build without the tag. Not
// parallel: OpenStore is the process's.
func pageNamedOnSQLite(t *testing.T, pages map[string]string) *Access {
	t.Helper()
	if pageNamedSQLiteOpen == nil {
		t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
	}
	before := store.OpenStore
	o := &store.Opener{Caps: storage.Caps{History: true}, Open: pageNamedSQLiteOpen(t)}
	store.OpenStore = o
	t.Cleanup(func() { store.OpenStore = before })
	ac := testAccess(t, pages)
	ac.Cfg.Caps = o.Caps
	return ac
}

// pageNamedBad: names no page may have, on any store.
var pageNamedBad = []string{"", "/notes", "../notes", "_assets/x", ".git/config", "a/_tasks/x", "a\\b", "\"notes", "x\ny"}

// On git, PageNamed answers as SafePath does: a page there or not yet is
// a page's name; a bad name, and a slug through a link (another place's
// page under this one's name), is not.
func TestOnGitPageNamedAnswersAsSafePath(t *testing.T) {
	ac := testAccess(t, map[string]string{"notes": "# Notes\n"})
	outside := t.TempDir()
	mustDo(t, os.WriteFile(filepath.Join(outside, "x.md"), []byte("# X\n"), 0o644))
	mustDo(t, os.Symlink(outside, filepath.Join(ac.Cfg.Data, "linked")))
	for _, slug := range []string{"notes", "not-yet", "a/b/c"} {
		if !ac.PageNamed(slug) || ac.SafePath(slug) == "" {
			t.Errorf("%q: PageNamed %v, SafePath %q", slug, ac.PageNamed(slug), ac.SafePath(slug))
		}
	}
	for _, slug := range append([]string{"linked/x", "linked/new"}, pageNamedBad...) {
		if ac.PageNamed(slug) || ac.SafePath(slug) != "" {
			t.Errorf("%q: PageNamed %v, SafePath %q", slug, ac.PageNamed(slug), ac.SafePath(slug))
		}
	}
}

// On a SQLite wiki, whose pages are no files, a page's name is one the
// name rules take: the store keeps no file for it (ErrNoFile, SafePath
// ""), which is no refusal of the name; a bad name is still refused.
func TestOnSQLitePageNamedTakesAPagesName(t *testing.T) {
	ac := pageNamedOnSQLite(t, map[string]string{"notes": "# Notes\n"})
	for _, slug := range []string{"notes", "not-yet", "a/b/c"} {
		if !ac.PageNamed(slug) {
			t.Errorf("%q refused as a page's name", slug)
		}
		if ac.SafePath(slug) != "" {
			t.Errorf("%q: a file %q on a store that keeps none", slug, ac.SafePath(slug))
		}
	}
	for _, slug := range pageNamedBad {
		if ac.PageNamed(slug) {
			t.Errorf("%q taken as a page's name", slug)
		}
	}
}

// A store that couldn't be opened answers PagePath with its error (no
// ErrNoFile): PageNamed is false for every name, a good one too, the gate
// closed rather than opened on a store that said nothing. Not parallel:
// OpenStore is the process's.
func TestPageNamedOnAStoreNotOpenedIsNoPagesName(t *testing.T) {
	ac := testAccess(t, map[string]string{"notes": "# Notes\n"})
	before := store.OpenStore
	store.OpenStore = &store.Opener{Open: func(string, storage.NameRules, bool) (storage.Store, error) {
		return nil, errors.New("no database")
	}}
	t.Cleanup(func() { store.OpenStore = before })
	ac.Cfg.Data = t.TempDir() // the store opened again, on the folder: refused
	for _, slug := range []string{"notes", "not-yet", "a/b/c"} {
		if ac.PageNamed(slug) {
			t.Errorf("%q taken as a page's name on a store not opened", slug)
		}
	}
}
