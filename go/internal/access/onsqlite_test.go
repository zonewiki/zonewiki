package access

// The access tests' own counterparts of wikitest's helpers for a wiki kept
// in a store other than git's (storetest.OpenerInUse(), which
// suiteonsqlite_sqlite_test.go sets under the tag sqlitestore): access
// can't import wikitest (it imports the wiki, which imports access).

import (
	"context"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// accessOnDiskOnly: the test skipped where the wiki is kept in a store
// other than git's, since what it looks at only a disk or git has (why).
func accessOnDiskOnly(t testing.TB, why string) {
	t.Helper()
	if storetest.KeptWhole() {
		t.Skip("only a wiki kept as files on disk has it: " + why)
	}
}

// accessNotYetOnSQLite: the test skipped where the wiki is kept in a store
// other than git's, since Zonewiki doesn't yet do there what it checks
// (why: the gap, and the piece that owes it).
func accessNotYetOnSQLite(t testing.TB, why string) {
	t.Helper()
	if storetest.KeptWhole() {
		t.Skip("not yet on this store: " + why)
	}
}

// accessByHand: text put at rel (nil: removed) as a hand does it, outside
// Zonewiki: the file written or removed in the wiki's folder, or, where
// the wiki is kept in another store, landed in its database through a
// handle of its own, no hook told (wikitest.ByHand).
func accessByHand(t testing.TB, ac *Access, rel string, text *string) {
	t.Helper()
	if !storetest.KeptWhole() {
		p := filepath.Join(ac.Store.Cfg.Data, filepath.FromSlash(rel))
		var err error
		if text == nil {
			err = os.Remove(p)
		} else if err = os.MkdirAll(filepath.Dir(p), 0o777); err == nil {
			err = os.WriteFile(p, []byte(*text), 0o666)
		}
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	all := func(string) bool { return true }
	s, err := storetest.OpenerInUse().Open(filepath.Join(ac.Store.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.(io.Closer).Close()
	if _, err := s.Land(context.Background(), storage.Landing{Message: "By hand", Writes: []storage.Write{{Rel: rel, Text: text}}}); err != nil {
		t.Fatal(err)
	}
}

// accessLandTexts: texts (rel to text; nil removes) landed as user's
// version with message through the wiki's store, whichever keeps it
// (wikitest.LandTexts): in place of files written and committed by path.
func accessLandTexts(t testing.TB, ac *Access, user, message string, texts map[string]*string) {
	t.Helper()
	rels := make([]string, 0, len(texts))
	for rel := range texts {
		rels = append(rels, rel)
	}
	slices.Sort(rels)
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		writes = append(writes, storage.Write{Rel: rel, Text: texts[rel]})
	}
	ac.PageStore()
	if _, err := ac.Store.Land(store.Landing{User: user, Message: message, Writes: writes}); err != nil {
		t.Fatal(err)
	}
}

// accessOpens: whether a page of the name slug is opened: on git, where
// SafePath gives its file; in another store, where PageNamed takes the
// name (SafePath, a path on disk, gives none there).
func accessOpens(ac *Access, slug string) bool {
	if storetest.KeptWhole() {
		return ac.PageNamed(slug)
	}
	return ac.SafePath(slug) != ""
}

// accessStat: nil where the file rel is in the wiki: on git a file on
// disk (os.Stat), in another store a file it holds (Files.Stat).
func accessStat(ac *Access, rel string) error {
	if storetest.KeptWhole() {
		_, err := ac.FileStore().Stat(context.Background(), rel)
		return err
	}
	_, err := os.Stat(filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel)))
	return err
}

// accessByHandAll: texts (rel to text; nil removes) put by hand in the
// wiki's own store at once, in one version through one handle, as
// accessByHand puts one; for another store than git's alone (on git a
// test writes its files itself).
func accessByHandAll(t testing.TB, ac *Access, texts map[string]*string) {
	t.Helper()
	all := func(string) bool { return true }
	s, err := storetest.OpenerInUse().Open(filepath.Join(ac.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.(io.Closer).Close()
	var writes []storage.Write
	for _, rel := range slices.Sorted(maps.Keys(texts)) {
		writes = append(writes, storage.Write{Rel: rel, Text: texts[rel]})
	}
	if _, err := s.Land(context.Background(), storage.Landing{Message: "By hand", Writes: writes}); err != nil {
		t.Fatal(err)
	}
}
