package access

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// unmadeNamedAccess: a wiki in format 4 taken and scanned with no store
// made: the space ops made (its file written), the users alice and bob,
// git on. Skipped where the wiki is kept in another store.
func unmadeNamedAccess(t *testing.T) *Access {
	t.Helper()
	accessOnDiskOnly(t, "the stores of format 4 are folders on disk")
	ac := testAccess(t, nil)
	writeSpace(t, ac, "ops", "title = Ops\n")
	ac.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}, "bob": {Name: "bob"}}
	mustDo(t, os.WriteFile(filepath.Join(ac.Cfg.Data, store.FormatFileName), []byte("4\n"), 0o666))
	mustDo(t, ac.TakeFolder(ac.Cfg))
	storetest.StartUnmade(t, ac.Store, ac.Settings())
	return ac
}

// A page in a listed space or a listed user's home whose store isn't made
// yet has no name (PageNamed, SafePath, PagePathKey), and who sees the place
// is told that it couldn't be judged, not that no page can be there; reads
// find nothing there. A store no list names (a space with no file, a user
// not in the settings) has none either.
func TestUnmadeStoresPageUnjudged(t *testing.T) {
	ac := unmadeNamedAccess(t)
	ctx := context.Background()
	for slug, who := range map[string]string{"~/bob/home/x": "bob", "~/alice/home/x": "alice"} {
		if ac.PageNamed(slug) || ac.SafePath(slug) != "" || ac.PagePathKey(slug) != "" {
			t.Errorf("%s, its store not made: named", slug)
		}
		if n := ac.NameFor(AsUser(who), slug); n != NameUnjudged {
			t.Errorf("%s for %s: %v, want NameUnjudged", slug, who, n)
		}
	}
	if n := ac.NameFor(AsUser("alice"), "~/bob/home/x"); n != NameUnseen {
		t.Errorf("bob's home for alice: %v, want NameUnseen", n)
	}
	for _, slug := range []string{"ops/p", "~/bob/home/x"} {
		if _, _, err := ac.wikiPages().Read(ctx, slug); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Read(%s): %v, want ErrNotExist", slug, err)
		}
		if _, err := ac.wikiPages().Stat(ctx, slug); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Stat(%s): %v, want ErrNotExist", slug, err)
		}
	}
	for _, slug := range []string{"junk/p", "~/carol/home/x", "~/bob/notes/x"} {
		if ac.PageNamed(slug) || ac.SafePath(slug) != "" || ac.PagePathKey(slug) != "" {
			t.Errorf("%s, no list's: named", slug)
		}
	}
}

// alice's home closed, another's repository in its folder: it is a part of
// the wiki whose listing failed, which alice is told of and bob isn't. Her
// clone of it is let through to the store, which refuses it with why; to bob
// it isn't there, as a store on no list.
func TestAClosedStoreIsAPartUnread(t *testing.T) {
	ac := unmadeNamedAccess(t)
	mustDo(t, os.MkdirAll(filepath.Join(ac.Cfg.Data, "~", "alice", "home", ".git"), 0o777))
	storetest.ReadAgain(ac.Store)
	left, err := ac.ByParts(context.Background(), func(in storage.Scope, _ string) error {
		return ac.wikiPages().Names(context.Background(), in, func(string) bool { return true })
	})
	if err != nil || !left.Failed("~/alice/home/x") || !left.SeenBy(AsUser("alice")) || left.SeenBy(AsUser("bob")) {
		t.Errorf("left out %q, %v; told alice %v, bob %v", left.FailedParts(), err, left.SeenBy(AsUser("alice")), left.SeenBy(AsUser("bob")))
	}
	ac.Settings().Clone = true
	if got, _, err := ac.Clone(context.Background(), AsUser("alice"), "~/alice/home", nil, nil, io.Discard); got.Verdict != Clones || !errors.Is(err, store.ErrCloneRefused) {
		t.Errorf("alice's clone: %+v, %v; want ErrCloneRefused", got, err)
	}
	for _, key := range []storage.StoreKey{"~/alice/home", "~/ghost/home"} {
		if got, _, err := ac.Clone(context.Background(), AsUser("bob"), key, nil, nil, io.Discard); got != (CloneAnswer{}) || err != nil {
			t.Errorf("bob's clone of %s: %+v, %v; want none there", key, got, err)
		}
	}
}
