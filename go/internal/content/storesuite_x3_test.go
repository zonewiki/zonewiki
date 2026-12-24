package content

import (
	"context"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// The helpers of the history, changes, grep, guides and lookup tests (piece
// x3) that run on either store; storesuite_test.go holds the shared set.

// x3Version: the version v of the wiki's history, read through its store.
func x3Version(t testing.TB, cn *Content, v string) storage.Change {
	t.Helper()
	c, err := cn.r5History().Change(context.Background(), storage.Version(v))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// x3Files: the rels the version v changed.
func x3Files(t testing.TB, cn *Content, v string) []string {
	t.Helper()
	var rels []string
	for _, f := range x3Version(t, cn, v).Files {
		rels = append(rels, f.Rel)
	}
	return rels
}

// x3FailingWiki: a wiki on the SQLite store (skipped without it) whose
// store fails as *fail names (storetest.FailingStore), users and spaces as config and
// spaces give them (name to its members line).
func x3FailingWiki(t *testing.T, config string, spaces map[string]string) (*Content, *string) {
	t.Helper()
	fail := new(string)
	cn := writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return storetest.FailingStore{Store: s, Fail: fail} })
	configTake(t, cn, config)
	for name, members := range spaces {
		writeSpace(t, cn, name, members)
	}
	return cn, fail
}
