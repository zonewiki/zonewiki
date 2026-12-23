package storetest

import (
	"testing"
	"zonewiki/internal/store"
)

// UseStore is read back by OpenerInUse, and KeptWhole says the same of it;
// a store set past it, by store.UseStore, panics rather than answer git's.
// Not parallel: the opener is the process's.
func TestTheOpenerATestSetIsReadBack(t *testing.T) {
	before := OpenerInUse()
	t.Cleanup(func() { UseStore(before) })
	o := &store.Opener{}
	if UseStore(o); OpenerInUse() != o || !KeptWhole() {
		t.Errorf("set: %p, kept whole %v; want %p, true", OpenerInUse(), KeptWhole(), o)
	}
	if UseStore(nil); OpenerInUse() != nil || KeptWhole() {
		t.Errorf("git's: %p, kept whole %v", OpenerInUse(), KeptWhole())
	}
	store.UseStore(o)
	defer func() {
		if recover() == nil {
			t.Error("a store set past UseStore: no panic")
		}
	}()
	OpenerInUse()
}
