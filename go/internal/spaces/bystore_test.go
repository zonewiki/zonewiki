package spaces

// Spaces' tests on whichever store keeps the wiki: what a hand puts in
// the wiki's folder, and whether a page is there, asked of that store.

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// spacesByHand: text put at rel as a hand does it, outside Zonewiki: the
// file written in the wiki's folder (no commit), or, where the wiki is
// kept in another store (store.OpenStore: the SQLite store), landed in
// it, which keeps no file of a page on disk (wikitest.ByHand's way for
// spaces' wiki, which is no wiki.Wiki).
func spacesByHand(t *testing.T, wk *spacesTestWiki, rel, text string) {
	t.Helper()
	if store.OpenStore == nil {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		return
	}
	wk.PageStore() // opens the pages, which a Landing of Writes lands in
	l := store.Landing{Message: "By hand", Writes: []storage.Write{{Rel: rel, Text: &text}}}
	if _, err := wk.LandWrites(context.Background(), l); err != nil {
		t.Fatal(err)
	}
}

// spacesThere: the page or file rel is there: on disk (pagefiles.Exists)
// where git keeps the wiki, else in its store (a page asked by its slug).
func spacesThere(t *testing.T, wk *spacesTestWiki, rel string) bool {
	t.Helper()
	if store.OpenStore == nil {
		return pagefiles.Exists(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)))
	}
	var err error
	if slug, page := strings.CutSuffix(rel, ".md"); page {
		_, err = wk.PageStore().Stat(context.Background(), slug)
	} else {
		_, err = wk.FileStore().Stat(context.Background(), rel)
	}
	if err != nil && !errors.Is(err, storage.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

// spacesTextOf: the text of the page or file rel, on disk where git keeps
// the wiki, else in its store; "" where it isn't there.
func spacesTextOf(t *testing.T, wk *spacesTestWiki, rel string) string {
	t.Helper()
	if store.OpenStore == nil {
		b, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)))
		return string(b)
	}
	if slug, page := strings.CutSuffix(rel, ".md"); page {
		text, _ := wk.PageText(nil, slug)
		return text
	}
	f, err := wk.FileStore().Open(context.Background(), rel)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(f)
	return string(b)
}

// spacesOnDiskOnly: wikitest.OnDiskOnly for spaces' tests (which can't
// import wikitest: it imports the wiki, which imports spaces): the test
// skipped where the wiki is kept in a store other than git's, since only
// a wiki kept as files on disk has what it checks (why).
func spacesOnDiskOnly(t testing.TB, why string) {
	t.Helper()
	if store.OpenStore != nil {
		t.Skip("only a wiki kept as files on disk has it: " + why)
	}
}

// spacesNotYetOnSQLite: wikitest.NotYetOnSQLite for spaces' tests: the
// test skipped where the wiki is kept in a store other than git's, since
// Zonewiki doesn't yet do there what it checks (why: the gap, and who
// owes it).
func spacesNotYetOnSQLite(t testing.TB, why string) {
	t.Helper()
	if store.OpenStore != nil {
		t.Skip("not yet on this store: " + why)
	}
}
