//go:build sqlitestore

package store

import (
	"context"
	"errors"
	"syscall"
	"testing"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
)

// A page of a store other than git's whose way leads through a file is
// no page's name (PagePath: the store's ENOTDIR, not ErrNoFile), as
// SafePath gives it no file on git: its writes go the way of one past a
// file (content's pathUnjudged); any other page has no file
// (ErrNoFile), there or not.
func TestASQLitePagePastAFileIsNoName(t *testing.T) {
	all := func(string) bool { return true }
	setAlone(t, &openStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
			s, err := sqlitestore.Open(context.Background(), db, rules, sqlitestore.Options{NoSync: !sync})
			if err == nil {
				t.Cleanup(func() { s.Close() })
			}
			return s, err
		}})
	st := startedStore(t, nil)
	pages := st.OpenPages(storage.NameRules{Page: all, File: all})
	raw := "raw"
	if _, err := st.LandWrites(context.Background(), Landing{Message: "Add raw", Writes: []storage.Write{{Rel: "main/raw", Text: &raw}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := pages.PagePath(context.Background(), "main/raw/x"); !errors.Is(err, syscall.ENOTDIR) || errors.Is(err, storage.ErrNoFile) {
		t.Errorf("raw/x: %v; want ENOTDIR, not ErrNoFile", err)
	}
	for _, slug := range []string{"main/raw", "main/y", "main/other/y"} {
		if _, err := pages.PagePath(context.Background(), slug); !errors.Is(err, storage.ErrNoFile) {
			t.Errorf("%s: %v; want ErrNoFile", slug, err)
		}
	}
}
