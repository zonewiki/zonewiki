//go:build sqlitestore

package web

import (
	"context"
	"io"
	"path/filepath"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// A hand's version on the SQLite store, through a handle of its own, as
// "alice <other@x>" (ownChangeByHand).
func init() {
	ownChangeSQLiteLand = func(t *testing.T, data, rel, text string) {
		t.Helper()
		all := func(string) bool { return true }
		s, err := storetest.OpenerInUse().Open(filepath.Join(data, store.DBName), storage.NameRules{Page: all, File: all}, false)
		if err != nil {
			t.Fatal(err)
		}
		defer s.(io.Closer).Close()
		l := storage.Landing{User: "alice", Email: "other@x", Message: "by hand", Writes: []storage.Write{{Rel: rel, Text: &text}}}
		if _, err := s.Land(context.Background(), l); err != nil {
			t.Fatal(err)
		}
	}
}
