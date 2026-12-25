package mcp

// Who may change what, asked of replace_in_pages' two looks where the
// answer changes meanwhile (replacelock_test.go has the pages' texts).

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// replacelockStore: the build's store, read asked after each page's Read
// (its error is the Read's), and its listings failing while unlisted.
type replacelockStore struct {
	storage.Store
	read     func(slug string) error
	unlisted *bool
}

func (s replacelockStore) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	text, at, err := s.Store.Read(ctx, slug)
	if failed := s.read(slug); failed != nil {
		return "", storage.Stamp{}, failed
	}
	return text, at, err
}

func (s replacelockStore) Names(ctx context.Context, in storage.Scope, see func(string) bool) error {
	if *s.unlisted {
		return errors.New("the store can't be listed now")
	}
	return s.Store.Names(ctx, in, see)
}

// replacelockSearch: alice's dry run of BUG by ISSUE over dev/a and her own
// page c, read and unlisted those of the store it reads (replacelockStore).
// On the SQLite build alone. Not parallel: the store's opener is the
// process's.
func replacelockSearch(t *testing.T, read func(wk *wiki.Wiki, slug string) error, unlisted *bool) (string, error) {
	t.Helper()
	wk, tl := mcpOnSQLite(t, map[string]string{"dev/a": "BUG-1\n", "~/alice/home/c": "BUG-2\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev")
	storetest.WrapOpened(t, wk.Store, func(s storage.Store) storage.Store {
		return replacelockStore{s, func(slug string) error { return read(wk, slug) }, unlisted}
	})
	if !wk.Access.CanWrite(access.AsUser("alice"), "dev/a") {
		t.Fatal("alice doesn't write dev/a to begin with")
	}
	got, write, err := tl.replaceInPages(storeReadsArgs("find", "BUG", "replace", "ISSUE"), "", access.AsUser("alice"))
	if write != nil {
		t.Error("a dry run has something to write")
	}
	return got, err
}

// A dry run names and counts no page the user lost while it searched, after
// the page was read: the rights are asked again before the answer.
func TestOnSQLiteAReplaceNamesNoPageLostWhileItSearched(t *testing.T) {
	got, err := replacelockSearch(t, func(wk *wiki.Wiki, slug string) error {
		if slug == "~/alice/home/c" { // the last page searched
			wk.Store.Settings().Users["alice"].Role = people.RoleViewer
		}
		return nil
	}, new(bool))
	if err != nil || !strings.HasPrefix(got, `Nothing matches "BUG"`) {
		t.Errorf("%q, %v; want nothing named", got, err)
	}
}

// A page gone while the search ran is passed over, but not where the pages
// can't be listed any more: then it may not be gone at all.
func TestOnSQLiteAReplacePassesOverAPageGoneWhileItSearched(t *testing.T) {
	for _, unlisted := range []bool{false, true} {
		failing := false
		got, err := replacelockSearch(t, func(_ *wiki.Wiki, slug string) error {
			if slug != "dev/a" {
				return nil
			}
			failing = unlisted
			return storage.ErrNotExist
		}, &failing)
		if unlisted && (err == nil || err.Error() != pagesUnlisted) {
			t.Errorf("the listing failing: %q, %v; want refused as unlisted", got, err)
		} else if !unlisted && (err != nil || !strings.Contains(got, "replace 1 occurrence on 1 page") || strings.Contains(got, "dev/a")) {
			t.Errorf("%q, %v; want her own page alone", got, err)
		}
	}
}

// A guide that can't be read by the time the search comes to a page keeps
// alice from it: the whole is refused, never her own page alone found and
// the answer called whole.
func TestOnSQLiteAReplaceRefusesAGuideUnreadWhileItSearched(t *testing.T) {
	wk, tl := mcpOnSQLite(t, map[string]string{"dev/a": "Nothing.\n", "dev/b": "BUG-1\n",
		"dev/notes/AGENTS": "@style.md\n", "dev/notes/style": "# Style\n", "~/alice/home/c": "BUG-2\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev")
	searching, shut := false, false
	storetest.WrapOpened(t, wk.Store, func(s storage.Store) storage.Store {
		return replacelockStore{s, func(slug string) error {
			if searching && slug == "dev/a" { // the first page searched
				searching, shut = false, true
				time.Sleep(time.Second) // the guides are read anew after a second
			}
			if shut && slug == "dev/notes/style" {
				return errors.New("the page can't be read now")
			}
			return nil
		}, new(bool)}
	})
	alice := access.AsUser("alice")
	if !wk.Access.CanWrite(alice, "dev/b") {
		t.Fatal("alice doesn't write dev/b to begin with")
	}
	searching = true
	got, _, err := tl.replaceInPages(storeReadsArgs("find", "BUG", "replace", "ISSUE"), "", alice)
	if !shut || wk.Access.CanWrite(alice, "dev/b") {
		t.Fatal("alice still writes dev/b")
	}
	if err == nil || err.Error() != pagesUnlisted {
		t.Errorf("%q, %v; want refused as unlisted", got, err)
	}
}

// A guide that came between the search and the lock is asked for: the write
// without its id is refused with its text, and nothing is written.
func TestReplaceAsksForAGuideThatCameBeforeTheLock(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/notes/a": "BUG-1\n", "main/b": "BUG-2\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	got, err := replacelockBetween(t, wk, access.AsUser("alice"), func() {
		guide := "# G\n\nRule-G-end.\n"
		wikitest.LandTexts(t, wk, "bob", "Add a guide", map[string]*string{"main/notes/AGENTS.md": &guide})
	})
	if got != "" || err == nil || !strings.Contains(err.Error(), "Rule-G-end") {
		t.Errorf("%q, %v; want the guide asked for", got, err)
	}
	for slug, want := range map[string]string{"main/notes/a": "BUG-1\n", "main/b": "BUG-2\n"} {
		if text := replaceStopsText(t, wk, slug); text != want {
			t.Errorf("%s was written: %q", slug, text)
		}
	}
}

// The wiki's folder not there by the time of the write (a mount that went)
// is no wiki whose pages were all deleted: an error, never "Nothing matches".
func TestReplaceRefusesAWikiGoneUnderTheLock(t *testing.T) {
	wikitest.OnDiskOnly(t, "the wiki's folder moved away")
	wk := wikitest.New(t, map[string]string{"main/a": "BUG-1\n"})
	_, write, err := toolsFor(wk).replaceInPages(replacelockArgs(), "", access.AsUser(""))
	if err != nil || write == nil {
		t.Fatalf("the search: %v", err)
	}
	data := wk.Store.Cfg.Data
	if err := os.Rename(data, data+"-away"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(data+"-away", data) })
	var got string
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { got, err = write(ph) })
	if err == nil {
		t.Errorf("%q; want an error", got)
	}
}
