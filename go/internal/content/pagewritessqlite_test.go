package content

// The page writes on a wiki kept in the SQLite store, which keeps no page
// as a file: each gate asks a page's name of the store (PagePathKey,
// PageNamed), never whether a file is there; whether the page is there is
// the store's answer, its error returned, never "not there".

import (
	"context"
	"errors"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// pageWritesWiki: writersOnSQLite with alice, who owns the space garden,
// bob, an editor who writes in it, and vera, a viewer; the page notes
// (main space) committed by alice. fail: the store's Stat fails while set
// (pageWritesFailing); inner: the store under the double, to land on
// beside the wiki's own landings.
func pageWritesWiki(t *testing.T) (cn *Content, fail *bool, inner *storage.Store) {
	t.Helper()
	fail, inner = new(bool), new(storage.Store)
	cn = writersOnSQLiteAs(t, func(s storage.Store) storage.Store {
		*inner = s
		return pageWritesFailing{Store: s, fail: fail}
	})
	configTake(t, cn, storetest.EntriesUser("alice", "")+storetest.EntriesUser("bob", "")+storetest.EntriesUser("vera", "role = viewer\n"))
	writeSpace(t, cn, "garden", "members = alice:owns, bob:writes, vera:reads\n")
	writersLand(t, cn, "alice", "main/notes.md", "# Notes\n\nOne.\n", false)
	return cn, fail, inner
}

// pageWritesFailing: a store whose Stat fails while *fail is set.
type pageWritesFailing struct {
	storage.Store
	fail *bool
}

// errPageWritesFailing: what pageWritesFailing's Stat fails with.
var errPageWritesFailing = errors.New("the page can't be looked at")

// Stat: errPageWritesFailing while *fail is set, else the store's.
func (f pageWritesFailing) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	if *f.fail {
		return storage.PageInfo{}, errPageWritesFailing
	}
	return f.Store.Stat(ctx, slug)
}

// Close: the store's.
func (f pageWritesFailing) Close() error { return f.Store.(interface{ Close() error }).Close() }

// pageWritesText: the page slug's text in the store, "" where it isn't
// there.
func pageWritesText(t *testing.T, cn *Content, slug string) string {
	t.Helper()
	text, _, err := cn.PageStore().Read(context.Background(), slug)
	if err != nil && !errors.Is(err, storage.ErrNotExist) {
		t.Fatal(err)
	}
	return text
}

// On SQLite a change's page has its diff's link.
func TestOnSQLiteAChangesPageLinksItsDiff(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	items := cn.ChangeItems(history.LogEntry{Sha: storage.VersionAt{ID: "abc1234"}, Files: []string{"main/notes.md"}}, history.ChangedTasks{})
	if len(items) != 1 || items[0].Href == "" {
		t.Errorf("the change's items: %+v; want notes with its diff's link", items)
	}
}
