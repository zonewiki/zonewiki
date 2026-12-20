// What a listing joined of several stores' skips didn't see (the
// router's fan-out joins each store's Skipped): every store's part; and a
// skip the router wrapped, read through Access.

package access

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// placeUnseen names the folders of every Skipped of a join, not only the
// first's: an uploads folder skipped in the second store is kept too.
func TestPlaceUnseenNamesEveryJoinedSkip(t *testing.T) {
	t.Parallel()
	err := errors.Join(fmt.Errorf("main: %w", &storage.Skipped{Entries: []string{"main/a: why"}, Folders: []string{"main/a"}}),
		fmt.Errorf("dev: %w", &storage.Skipped{Entries: []string{"dev/b: why"}, Folders: []string{"dev/b"}}))
	if got := placeUnseen("x", err); !slices.Equal(got, []string{"main/a", "dev/b"}) {
		t.Errorf("placeUnseen: %q; want both stores' folders", got)
	}
}

// joinedSkipsStore: a store whose page listings hand out what st holds
// and end with skipped, named by its store as the router names one
// ("dev: "): what Access reads past where its listing is the router's.
// It lands nothing and holds no bytes: the test reads alone.
type joinedSkipsStore struct {
	store.Pages
	storage.History // st's history, the wiki's kept whole
	skipped         *storage.Skipped
}

func (joinedSkipsStore) Land(context.Context, storage.Landing) (storage.Landed, error) {
	return storage.Landed{}, errors.New("joinedSkipsStore lands nothing")
}

func (joinedSkipsStore) Size(context.Context) (int64, error) { return 0, nil }

func (s joinedSkipsStore) Names(ctx context.Context, in storage.Scope, see func(string) bool) error {
	if err := s.Pages.Names(ctx, in, see); err != nil {
		return err
	}
	return fmt.Errorf("dev: %w", s.skipped)
}

// joinedSkipsOn: ac's pages from now on its store's, each listing ending
// with skipped wrapped (joinedSkipsStore), through another store's
// opener (store.UseStore, put back when the test ends) and the wiki's
// folder named otherwise, so OpenPages opens again. Not parallel: the
// opener is the process's.
func joinedSkipsOn(t *testing.T, ac *Access, skipped *storage.Skipped) {
	t.Helper()
	// Held by a store of its own over the same folder: ac's pages are
	// closed when ac opens again, and a closed router would open its
	// store anew, through this opener.
	own := store.New(func(store.Commit) {}, func() {}, func(_, _ *store.Settings) {})
	own.Cfg = ac.Cfg
	held := own.OpenPages(ac.pageRules())
	h, err := held.HistoryOf("")
	if err != nil {
		t.Fatal(err)
	}
	before := store.OpenerInUse()
	store.UseStore(&store.Opener{Open: func(string, storage.NameRules, bool) (storage.Store, error) {
		return joinedSkipsStore{held, h, skipped}, nil
	}})
	t.Cleanup(func() { store.UseStore(before) })
	ac.Cfg.Data += string(filepath.Separator) + "."
}

// IterPagesStrict reads a Skipped the router wrapped: a page skipped
// alone is left out, the rest handed out; a folder skipped is the error.
func TestIterPagesStrictReadsAWrappedSkip(t *testing.T) {
	for _, c := range []struct {
		skipped *storage.Skipped
		fails   bool
	}{
		{&storage.Skipped{Entries: []string{"dev/s.md: no file"}, Pages: []string{"dev/s"}}, false},
		{&storage.Skipped{Entries: []string{"dev/d: denied"}, Folders: []string{"dev/d"}}, true},
	} {
		t.Run(c.skipped.Entries[0], func(t *testing.T) {
			ac := testAccess(t, map[string]string{"notes": "# Notes\n"})
			joinedSkipsOn(t, ac, c.skipped)
			got, err := ac.IterPagesStrict()
			if c.fails != (err != nil) || !c.fails && !slices.ContainsFunc(got, func(p pagefiles.PageFile) bool { return p.Slug == "notes" }) {
				t.Errorf("IterPagesStrict: %v, %v; want an error %v", got, err, c.fails)
			}
		})
	}
}

// The space guides' reading takes a Skipped the router wrapped as the
// folder it names: that user's place unread, another space read.
func TestGuideReadingKeepsAWrappedSkip(t *testing.T) {
	ac, _ := configAccess(t, entriesUser("bob", "")+entriesUser("carol", ""))
	writeSpace(t, ac, "garden", "members = carol:owns\n")
	garden := ac.PlaceOf("spaces/garden/x")
	bobs := ac.PlaceOf("spaces/~/bob/x")
	joinedSkipsOn(t, ac, &storage.Skipped{Entries: []string{"spaces/~/bob: denied"}, Folders: []string{"spaces/~/bob"}})
	g := ac.spaceGuidesReading()
	if !g.unread(bobs) || g.unread(garden) {
		t.Errorf("a wrapped skip of bob's folder: bob's unread %v, garden's unread %v", g.unread(bobs), g.unread(garden))
	}
}
