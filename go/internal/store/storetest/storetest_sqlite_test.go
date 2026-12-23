//go:build sqlitestore

package storetest

import (
	"context"
	"path/filepath"
	"testing"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// TestHeadSHAIsTheStoresOwn on the SQLite store, one history of the whole
// wiki: the key "" gives its newest version, whichever space it is in.
func TestSQLiteHeadSHAIsTheStoresOwn(t *testing.T) {
	before := store.OpenerInUse()
	t.Cleanup(func() { store.UseStore(before) })
	store.UseStore(&store.Opener{Caps: storage.Caps{History: true},
		Open: func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
			return sqlitestore.Open(context.Background(), db, rules, sqlitestore.Options{NoSync: !sync})
		}})
	st, err := store.NewIn(t.TempDir(), nil, "", func(store.Commit) {}, func(_, _ *store.Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	GitOn(t, st, "dev")
	all := func(string) bool { return true }
	db, err := sqlitestore.Open(t.Context(), filepath.Join(st.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, sqlitestore.Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var newest storage.Version
	commit := func(rel string) {
		t.Helper()
		text := "# X\n"
		landed, err := db.Land(t.Context(), storage.Landing{User: "alice", Message: rel, Writes: []storage.Write{{Rel: rel, Text: &text}}})
		if err != nil {
			t.Fatal(err)
		}
		newest = landed.Version
	}
	storetestHeadsByStore(t, st, commit)
	commit("dev/y.md")
	if got := HeadSHA(t, st, ""); got != string(newest) {
		t.Errorf("the whole wiki is at %s, want its newest version %s", got, newest)
	}
}
