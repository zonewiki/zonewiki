// A skip the router wrapped, read through Access, on the SQLite build
// on every system (Windows too): the build's store wrapped through the
// opener, its listings ending with a Skipped named by a store as the
// router names one ("dev: "). joinedskips_test.go has the same subjects
// on a real disk's skips, on unix.

package access

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// joinedSkipsFakeStore: the store the build's opener opened, its page
// listings ending with skipped, named by its store as the router names
// one ("dev: ").
type joinedSkipsFakeStore struct {
	storage.Store
	skipped *storage.Skipped
}

func (s joinedSkipsFakeStore) Names(ctx context.Context, in storage.Scope, see func(string) bool) error {
	if err := s.Store.Names(ctx, in, see); err != nil {
		return err
	}
	return fmt.Errorf("dev: %w", s.skipped)
}

// joinedSkipsFakeOn: ac's pages from now on opened through the build's
// opener wrapped (storetest.UseStore, put back when the test ends), each
// listing ending with skipped (joinedSkipsFakeStore); the pages ac
// opened before closed, so that they open again through it. Skipped on
// the git build, which has no opener to wrap: joinedskips_test.go reads
// a real disk's skips there. Not parallel: the opener is the process's.
func joinedSkipsFakeOn(t *testing.T, ac *Access, skipped *storage.Skipped) {
	t.Helper()
	before := storetest.OpenerInUse()
	if before == nil {
		t.Skip("the git build opens no store through an opener; joinedskips_test.go reads a disk's skips")
	}
	storetest.UseStore(&store.Opener{Caps: before.Caps, Open: func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
		s, err := before.Open(db, rules, sync)
		if err != nil {
			return nil, err
		}
		return joinedSkipsFakeStore{s, skipped}, nil
	}})
	t.Cleanup(func() {
		ac.Store.ClosePages()
		storetest.UseStore(before)
	})
	ac.Store.ClosePages()
}

// SeenPagesStrict reads a Skipped the router wrapped: a page skipped
// alone is left out, the rest handed out; a folder skipped is the error.
func TestSeenPagesStrictReadsAWrappedSkipOfAnyStore(t *testing.T) {
	for _, c := range []struct {
		skipped *storage.Skipped
		fails   bool
	}{
		{&storage.Skipped{Entries: []string{"dev/s.md: no file"}, Pages: []string{"dev/s"}}, false},
		{&storage.Skipped{Entries: []string{"dev/d: denied"}, Folders: []string{"dev/d"}}, true},
	} {
		t.Run(c.skipped.Entries[0], func(t *testing.T) {
			ac := testAccess(t, map[string]string{"main/notes": "# Notes\n"})
			withUsers(t, ac, "bob")
			joinedSkipsFakeOn(t, ac, c.skipped)
			got, err := ac.SeenPagesStrict(AsUser("bob"), "")
			if c.fails != (err != nil) || !c.fails && !slices.ContainsFunc(got, func(p pagefiles.PageFile) bool { return p.Slug == "main/notes" }) {
				t.Errorf("SeenPagesStrict: %v, %v; want an error %v, else main/notes", got, err, c.fails)
			}
		})
	}
}

// The space guides' reading takes a Skipped the router wrapped as the
// folder it names: that user's place unread, another space read.
func TestGuideReadingKeepsAWrappedSkipOfAnyStore(t *testing.T) {
	ac, _ := configAccess(t, storetest.EntriesUser("bob", "")+storetest.EntriesUser("carol", ""))
	writeSpace(t, ac, "garden", "members = carol:owns\n")
	garden, bobs := ac.PlaceOf("garden/x"), ac.PlaceOf("~/bob/home/x")
	if garden.Name != "garden" || bobs.User() != "bob" {
		t.Fatalf("garden's place %+v, bob's %+v", garden, bobs)
	}
	joinedSkipsFakeOn(t, ac, &storage.Skipped{Entries: []string{"~/bob/home: denied"}, Folders: []string{"~/bob/home"}})
	g := ac.spaceGuidesReading()
	if !g.unread(bobs) || g.unread(garden) {
		t.Errorf("a wrapped skip of bob's folder: bob's unread %v, garden's unread %v", g.unread(bobs), g.unread(garden))
	}
}
