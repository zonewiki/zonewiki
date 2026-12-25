package pages

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// A page that can't be read in a space its asker sees leaves them the
// other hits and says that they aren't all, with git's grep and with Go's;
// who doesn't see it is told nothing.
func TestGrepSaysAPageItCouldntRead(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("only a wiki kept as files on disk has a file with a mode")
	}
	cn := grepStoresWiki(t, map[string]string{"main/a.md": "needle\n", "~/alice/home/b.md": "needle\n", "~/alice/home/shut.md": "needle\n"})
	shut := filepath.Join(cn.Cfg.Data, "~", "alice", "home", "shut.md")
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(shut); err == nil {
		t.Skip("a file of mode 0 is read all the same here")
	}
	for _, git := range []bool{true, false} {
		cn.Cfg.Caps.History = git
		hits, err := cn.GrepPages(t.Context(), access.AsUser("alice"), "needle", false)
		if !errors.Is(err, ErrGrepPartUnread) || fmt.Sprint(hits) != "[{main/a 1 needle} {~/alice/home/b 1 needle}]" {
			t.Errorf("git %v: alice's grep: %v, %v; want the hits of the others and ErrGrepPartUnread", git, hits, err)
		}
		if hits, err := cn.GrepPages(t.Context(), access.AsUser("bob"), "needle", false); err != nil || fmt.Sprint(hits) != "[{main/a 1 needle}]" {
			t.Errorf("git %v: bob's grep: %v, %v", git, hits, err)
		}
	}
}

// grepUnreadStore: a store whose texts, all handed out, end with *skip: a
// page or a folder gone unreadable after the listing.
type grepUnreadStore struct {
	storage.Store
	skip *error
}

// Texts: the store's, then *skip.
func (s grepUnreadStore) Texts(ctx context.Context, in storage.Scope, see func(storage.PageInfo, string) bool) error {
	return errors.Join(s.Store.Texts(ctx, in, see), *s.skip)
}

// Close: the store's.
func (s grepUnreadStore) Close() error { return s.Store.(interface{ Close() error }).Close() }

// The grep's own answer, after a listing that found nothing wrong: a folder
// it skipped refuses it, a page it couldn't read is said beside the hits,
// an entry that is no page isn't.
func TestOnSQLiteTheGrepsOwnSkips(t *testing.T) {
	var skip error
	cn := grepSeenOnSQLite(t, func(s storage.Store) storage.Store { return grepUnreadStore{s, &skip} })
	for name, c := range map[string]struct {
		skip error
		hits int
		want func(error) bool
	}{
		"a folder": {&storage.Skipped{Entries: []string{"main/x: denied"}, Folders: []string{"main/x"}}, 0,
			func(err error) bool { _, refused := refusal.RefusalOf(err); return refused }},
		"a page unread": {&storage.Skipped{Entries: []string{"main/x: denied"}, Pages: []string{"main/x"}, Unread: []string{"main/x"}}, 2,
			func(err error) bool { return errors.Is(err, ErrGrepPartUnread) }},
		"no page": {&storage.Skipped{Entries: []string{"main/x: no file"}, Pages: []string{"main/x"}}, 2, func(err error) bool { return err == nil }},
	} {
		skip = c.skip
		if hits, err := cn.GrepPages(t.Context(), access.AsUser("bob"), "needle", false); len(hits) != c.hits || !c.want(err) {
			t.Errorf("%s: %v, %v; want %d hits", name, hits, err, c.hits)
		}
	}
	skip = nil
}
