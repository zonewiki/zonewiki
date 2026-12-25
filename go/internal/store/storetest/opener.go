// Which store the tests' wikis are kept in, set and asked: the build's
// opener, for tests alone, and the skips that go by it. What turns a
// wiki's git on is in storetest.go.

package storetest

import (
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// inUse: the opener a test set (UseStore), nil for the git store. Kept
// here, for tests alone: package store hands its opener to nobody, since
// who holds it could open a wiki's database a second time.
var inUse *store.Opener

// UseStore: the wikis of the tests from now on are kept in the store o
// opens, nil the git store (store.UseStore). A test sets it here, not in
// store, so that OpenerInUse gives it back; not in parallel, as the store
// is the process's.
func UseStore(o *store.Opener) {
	inUse = o
	store.UseStore(o)
}

// OpenerInUse: the opener UseStore set, nil for the git store: for a test
// that puts it back at its end, wraps it, or changes a wiki's database by
// hand through a handle of its own. It panics where store.UseStore, past
// this package, changed the wikis from git's store to an opener's or back:
// the answer would be another store than the tests run on. One opener set
// there over another goes unseen.
func OpenerInUse() *store.Opener {
	if (inUse != nil) != KeptWhole() {
		panic("storetest: the store was set by store.UseStore: a test sets it by storetest.UseStore")
	}
	return inUse
}

// KeptWhole: the wikis of the tests are kept each in one store, SQLite's
// (store.Store.KeptWhole, which is the build's store alone and so the same
// of every wiki): for a test with no wiki yet.
func KeptWhole() bool { return new(store.Store).KeptWhole() }

// OnDiskOnly: the test skipped where the wiki is kept in one store
// (KeptWhole), since what it looks at only a wiki kept as files on disk,
// or git, has (why).
func OnDiskOnly(t testing.TB, why string) {
	t.Helper()
	if KeptWhole() {
		t.Skip("only a wiki kept as files on disk has it: " + why)
	}
}

// NotYet: the test skipped where the wiki is kept in one store
// (KeptWhole), since Zonewiki doesn't yet do there what it checks (why:
// the gap, and who owes it). Not for what only a disk or git has
// (OnDiskOnly): each of these is a gap to close.
func NotYet(t testing.TB, why string) {
	t.Helper()
	if KeptWhole() {
		t.Skip("not yet on this store: " + why)
	}
}

// WrapOpened: st's pages from now on read from the store the opener in use
// opens, wrapped by wrap, until the test ends: for a store that fails, or
// changes something, in the middle of a call. Fails t on the git store,
// which has no opener. Not in parallel, as UseStore.
func WrapOpened(t testing.TB, st *store.Store, wrap func(storage.Store) storage.Store) {
	t.Helper()
	before := OpenerInUse()
	if before == nil {
		t.Fatal("the git store has no opener to wrap")
	}
	UseStore(&store.Opener{Caps: before.Caps, Open: func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
		s, err := before.Open(db, rules, sync)
		if err != nil {
			return nil, err
		}
		return wrap(s), nil
	}})
	t.Cleanup(func() {
		st.ClosePages()
		UseStore(before)
	})
	st.ClosePages()
}
