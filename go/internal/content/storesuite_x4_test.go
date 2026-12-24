package content

import (
	"slices"
	"sync"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// The SQLite store made to fail one read or write at a time: the fail-
// closed tests of a store's failure that git's tests make with a mode, a
// broken .git or a failing git (which only a disk has), here through a
// double around the store, the failure the store itself would answer
// with. The tests themselves are in x4onsqlite_test.go. It fails only
// the files' reads (Files()) and the history's, and the landing: the
// pages' own reads (Pages: Read, Stat, Names, List, Texts, Folders) and
// Taken pass through unfailed, so a page read through them is read even
// where x4Unreadable names it (pageWritesFailing fails a page's Stat).

// x4OnSQLite: storetest.OpenerInUse() wrapped for the rest of the test
// (x4WrapStores), each store it opens an storetest.FaultStore asking *fault (nil: none
// fails); skipped on git's store, whose tests are the disk's (of:
// which). inner: the store under the double opened last and still open,
// to land on beside the wiki's own landings.
func x4OnSQLite(t *testing.T, of string) (fault *storetest.Fault, inner func() storage.Store) {
	t.Helper()
	fault = new(storetest.Fault)
	inner = x4WrapStores(t, "the SQLite store's case of "+of+", which is git's", func(s storage.Store) storage.Store {
		return storetest.FaultStore{Store: s, Fault: fault}
	})
	return fault, inner
}

// x4WrapStores: storetest.OpenerInUse() (the SQLite store's opener, set under the
// tag sqlitestore) wrapped for the rest of the test, each store it opens
// handed out as wrap makes it (a test's double around it), closed when
// the test ends; skipped with skip where storetest.OpenerInUse() is nil (git's store).
// Not parallel: storetest.OpenerInUse() is the process's. The one swap of the store's opener
// for a double in content's tests (x4OnSQLite, writersOnSQLiteAs). inner:
// the store under the double opened last and still open.
func x4WrapStores(t *testing.T, skip string, wrap func(storage.Store) storage.Store) (inner func() storage.Store) {
	t.Helper()
	before := storetest.OpenerInUse()
	if before == nil {
		t.Skip(skip)
	}
	var mu sync.Mutex
	var open []storage.Store
	closed := func(s storage.Store) {
		mu.Lock()
		defer mu.Unlock()
		open = slices.DeleteFunc(open, func(o storage.Store) bool { return o == s })
	}
	o := *before
	o.Open = func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
		s, err := before.Open(db, rules, sync)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		open = append(open, s)
		return storetest.ClosingStore{Store: wrap(s), Closer: func() error {
			closed(s)
			return s.(interface{ Close() error }).Close()
		}}, nil
	}
	storetest.UseStore(&o)
	t.Cleanup(func() {
		storetest.UseStore(before)
		mu.Lock()
		left := slices.Clone(open)
		mu.Unlock()
		for _, s := range left {
			_ = s.(interface{ Close() error }).Close()
		}
	})
	return func() storage.Store {
		mu.Lock()
		defer mu.Unlock()
		if len(open) == 0 {
			t.Fatal("no store open")
		}
		return open[len(open)-1]
	}
}

// x4FailingOn: a fault failing op on arg alone.
func x4FailingOn(op, arg string) storetest.Fault {
	return func(o, a string) error {
		if o == op && a == arg {
			return storetest.ErrFault
		}
		return nil
	}
}
