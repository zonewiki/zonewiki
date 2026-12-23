package storetest

import (
	"fmt"
	"strings"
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

// OnDiskOnly and NotYet skip a test where one store keeps the wiki, saying
// why, and let it run on git's. Not parallel: the opener is the process's.
func TestTheSkipsGoByTheStoreInUse(t *testing.T) {
	before := OpenerInUse()
	t.Cleanup(func() { UseStore(before) })
	for _, o := range []*store.Opener{nil, {}} {
		UseStore(o)
		for name, skip := range map[string]func(testing.TB, string){"OnDiskOnly": OnDiskOnly, "NotYet": NotYet} {
			tb := &skipsTB{TB: t}
			if skip(tb, "its reason"); (tb.said != "") != KeptWhole() || KeptWhole() && !strings.HasSuffix(tb.said, ": its reason") {
				t.Errorf("%s, kept whole %v: skipped with %q", name, KeptWhole(), tb.said)
			}
		}
	}
}

// skipsTB: a TB that notes what a Skip says in place of skipping.
type skipsTB struct {
	testing.TB
	said string
}

func (s *skipsTB) Helper()          {}
func (s *skipsTB) Skip(args ...any) { s.said = fmt.Sprint(args...) }
