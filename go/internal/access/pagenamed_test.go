package access

// PageNamed: the page-name gate that asks no file of a store that keeps
// none (B6.8c1a), git's answers SafePath's.

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// pageNamedSQLiteOpen: the SQLite store's opener for a test, set in the
// build with the tag sqlitestore alone (pagenamed_sqlite_test.go); nil:
// the tests on it are skipped.
var pageNamedSQLiteOpen func(t testing.TB) func(db string, rules storage.NameRules, sync bool) (storage.Store, error)

// pageNamedOnSQLite: testAccess on the SQLite store (storetest.OpenerInUse(), put
// back when the test ends); skipped in a build without the tag. Not
// parallel: storetest.OpenerInUse() is the process's.
func pageNamedOnSQLite(t *testing.T, pages map[string]string) *Access {
	t.Helper()
	if pageNamedSQLiteOpen == nil {
		t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
	}
	before := storetest.OpenerInUse()
	o := &store.Opener{Caps: storage.Caps{History: true}, Open: pageNamedSQLiteOpen(t)}
	storetest.UseStore(o)
	t.Cleanup(func() { storetest.UseStore(before) })
	ac := testAccess(t, pages)
	ac.Cfg.Caps = o.Caps
	return ac
}

// pageNamedBad: names no page may have, on any store.
var pageNamedBad = []string{"", "/notes", "../notes", "main/_assets/x", "main/.git/config", "main/a/_tasks/x", "main/a\\b", "\"notes", "x\ny"}

// On git, PageNamed answers as SafePath does: a page there or not yet is
// a page's name; a bad name, and a slug through a link (another place's
// page under this one's name), is not.
func TestOnGitPageNamedAnswersAsSafePath(t *testing.T) {
	accessOnDiskOnly(t, "SafePath and links: git's files")
	ac := testAccess(t, map[string]string{"main/notes": "# Notes\n"})
	outside := t.TempDir()
	mustDo(t, os.WriteFile(filepath.Join(outside, "x.md"), []byte("# X\n"), 0o644))
	mustDo(t, os.Symlink(outside, filepath.Join(ac.Cfg.Data, "main", "linked")))
	for _, slug := range []string{"main/notes", "main/not-yet", "main/a/b/c"} {
		if !ac.PageNamed(slug) || ac.SafePath(slug) == "" {
			t.Errorf("%q: PageNamed %v, SafePath %q", slug, ac.PageNamed(slug), ac.SafePath(slug))
		}
	}
	for _, slug := range append([]string{"main/linked/x", "main/linked/new"}, pageNamedBad...) {
		if ac.PageNamed(slug) || ac.SafePath(slug) != "" {
			t.Errorf("%q: PageNamed %v, SafePath %q", slug, ac.PageNamed(slug), ac.SafePath(slug))
		}
	}
}

// On a SQLite wiki, whose pages are no files, a page's name is one the
// name rules take: the store keeps no file for it (ErrNoFile, SafePath
// ""), which is no refusal of the name; a bad name is still refused.
func TestOnSQLitePageNamedTakesAPagesName(t *testing.T) {
	ac := pageNamedOnSQLite(t, map[string]string{"main/notes": "# Notes\n"})
	for _, slug := range []string{"main/notes", "main/not-yet", "main/a/b/c"} {
		if !ac.PageNamed(slug) {
			t.Errorf("%q refused as a page's name", slug)
		}
		if file, noFiles, err := ac.PageFileOf(slug); !noFiles || err != nil || ac.SafePath(slug) != "" {
			t.Errorf("%q: the file %q, %v, on a store that keeps none", slug, file, err)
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
// storetest.OpenerInUse() is the process's.
func TestPageNamedOnAStoreNotOpenedIsNoPagesName(t *testing.T) {
	ac := testAccess(t, map[string]string{"main/notes": "# Notes\n"})
	before := storetest.OpenerInUse()
	storetest.UseStore(&store.Opener{Open: func(string, storage.NameRules, bool) (storage.Store, error) {
		return nil, errors.New("no database")
	}})
	t.Cleanup(func() { storetest.UseStore(before) })
	ac.Cfg.Data = t.TempDir() // the store opened again, on the folder: refused
	for _, slug := range []string{"main/notes", "main/not-yet", "main/a/b/c"} {
		if ac.PageNamed(slug) {
			t.Errorf("%q taken as a page's name on a store not opened", slug)
		}
		if file, noFiles, err := ac.PageFileOf(slug); err == nil || noFiles {
			t.Errorf("%q on a store not opened: the file %q, %v; want an error, not that it keeps none", slug, file, err)
		}
	}
}

// On git a page's key (PagePathKey) is SafePath's file, there or not, and
// "" where SafePath gives none.
func TestOnGitPagePathKeyIsSafePath(t *testing.T) {
	accessOnDiskOnly(t, "SafePath and links: git's files")
	ac := testAccess(t, map[string]string{"main/notes": "# Notes\n"})
	mustDo(t, os.Symlink(t.TempDir(), filepath.Join(ac.Cfg.Data, "main", "linked")))
	for _, slug := range append([]string{"main/notes", "main/not-yet", "main/a/b/c", "main/linked/x"}, pageNamedBad...) {
		if got, want := ac.PagePathKey(slug), ac.SafePath(slug); got != want {
			t.Errorf("%q: key %q, SafePath %q", slug, got, want)
		}
	}
}

// On a SQLite wiki a page's key is the wiki's root joined with its name
// (WikiRoot, as the guide checks join theirs), there or not; "" for a
// name no page may have.
func TestOnSQLitePagePathKeyIsInTheWikisRoot(t *testing.T) {
	ac := pageNamedOnSQLite(t, map[string]string{"main/notes": "# Notes\n"})
	for _, slug := range []string{"main/notes", "dev/not-yet"} {
		if got, want := ac.PagePathKey(slug), filepath.Join(ac.WikiRoot(), filepath.FromSlash(slug+".md")); got != want {
			t.Errorf("%q: key %q, want %q", slug, got, want)
		}
	}
	for _, slug := range pageNamedBad {
		if got := ac.PagePathKey(slug); got != "" {
			t.Errorf("%q: key %q, want none", slug, got)
		}
	}
}

// On a SQLite wiki a new page is offered in the private space it is
// asked from, not refused for the pages having no file.
func TestOnSQLiteANewPageIsOffered(t *testing.T) {
	ac := pageNamedOnSQLite(t, map[string]string{"dev/a": "# A\n"})
	configAccessTake(t, ac, storetest.EntriesUser("alice", ""))
	writeSpace(t, ac, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	writeSpace(t, ac, "dev", "members = alice:owns\n")
	if target, _ := ac.SharedNewOffer(AsUser("alice"), "main/ideas", "private"); target != "~/alice/home/ideas" {
		t.Errorf("offered %q", target)
	}
}
