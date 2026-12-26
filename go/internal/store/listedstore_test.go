package store

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// One store asked for by itself (listedStore, routerKeys' One) is told as
// the first of its key in the whole list, in each state the table can have
// it in, and refused with the list's error.
func TestListedStoreIsAsTheListHasIt(t *testing.T) {
	t.Parallel()
	notOurs, why := fmt.Errorf("another's: %w", router.ErrNotOurs), errors.New("can't be told")
	type listed = router.Listed
	for name, c := range map[string]struct {
		change func(st *Store) // of a table of main and dev, its lock held
		want   listed          // dev's; its mark not compared but with the list's
		ok     bool
		err    error
	}{
		"plain":            {func(*Store) {}, listed{Key: "dev"}, true, nil},
		"can't be opened":  {func(st *Store) { st.setUnopenableLocked("dev", why) }, listed{Key: "dev"}, true, nil},
		"not ours":         {func(st *Store) { st.setUnopenableLocked("dev", notOurs) }, listed{Key: "dev", Closed: true}, true, nil},
		"closed":           {func(st *Store) { listedStoreDrop(st); listedStoreClose(st, why) }, listed{Key: "dev", Closed: true}, true, nil},
		"a key and closed": {func(st *Store) { listedStoreClose(st, why) }, listed{Key: "dev"}, true, nil},
		"refused":          {func(st *Store) { st.repos.refused = why }, listed{}, false, why},
		"refused, closed":  {func(st *Store) { listedStoreClose(st, why); st.repos.refused = why }, listed{}, false, why},
		"unknown":          {listedStoreDrop, listed{}, false, nil},
		"entered again":    {func(st *Store) { listedStoreDrop(st); st.putKeysLocked([]storage.StoreKey{"dev", "main"}) }, listed{Key: "dev"}, true, nil},
	} {
		st := New(func(Commit) {}, func(_, _ *Settings) {}, func() {})
		st.setStores([]storage.StoreKey{"main", "dev"}, false, false, nil)
		before, _, _ := st.listedStore("dev")
		st.repos.Lock()
		c.change(st)
		st.repos.Unlock()

		got, ok, err := st.listedStore("dev")
		if ok != c.ok || err != c.err || got.Key != c.want.Key || got.Closed != c.want.Closed { //nolint:errorlint // the very error
			t.Errorf("%s: %+v, %v, %v; want %+v, %v, %v", name, got, ok, err, c.want, c.ok, c.err)
		}
		if again := got.Mark != before.Mark; ok && !got.Closed && again != (name == "entered again") {
			t.Errorf("%s: the mark %d, before %d", name, got.Mark, before.Mark)
		}
		for what, stores := range map[string]router.Stores{
			"the pages' router":        {All: st.listedStores, One: st.listedStore},
			"a router of one question": st.routerKeys(),
		} {
			ls, allErr := stores.All()
			for _, key := range []storage.StoreKey{"main", "dev", "none", ""} {
				one, ok, err := stores.One(key)
				i := slices.IndexFunc(ls, func(l router.Listed) bool { return l.Key == key })
				if err != allErr || ok != (i >= 0) || ok && one != ls[i] { //nolint:errorlint // the very error
					t.Errorf("%s, %s: %q alone %+v, %v, %v; the list %+v, %v", name, what, key, one, ok, err, ls, allErr)
				}
			}
		}
	}
}

// listedStoreDrop: dev no key of st's table any more; its lock held.
func listedStoreDrop(st *Store) { st.putKeysLocked([]storage.StoreKey{"main"}) }

// listedStoreClose: dev closed in st's table for why; its lock held.
func listedStoreClose(st *Store, why error) {
	st.repos.closed = map[storage.StoreKey]error{"dev": why}
}
