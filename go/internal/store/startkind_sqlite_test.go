//go:build sqlitestore

package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
)

// startKindSQLiteLand: a version by user of rel on st's SQLite store.
func startKindSQLiteLand(t *testing.T, st *Store, user, rel string) {
	t.Helper()
	text := "# P\n"
	if _, err := st.LandWrites(context.Background(), Landing{User: user, Message: "Add " + rel,
		Writes: []storage.Write{{Rel: rel, Text: &text}}, Expect: []storage.Expect{{Rel: rel}}}); err != nil {
		t.Fatal(err)
	}
}

// A wiki.db whose .zone and .zone-format were lost (the database copied
// alone) doesn't start as a wiki never named, nor can it be named
// (HadUsersBefore: /setup, a reload), where its history holds a user's
// version, a visitor's (only a named wiki has visitors) too; nor where
// its spaces/, private/ or groups/ hold a page, though only Zonewiki
// wrote it (the store is asked, not the disk). Else the first visitor
// to /setup would be admin over every page in it. Zonewiki's own
// versions elsewhere leave it never named.
func TestASQLiteWikiThatLostItsUsersIsNoOnesToSetUp(t *testing.T) {
	st := openStoreSQLite(t)
	startKindSQLiteLand(t, st, "", "home.md")
	if kind, err := st.StartKind(); err != nil || kind != NotNamed {
		t.Fatalf("Zonewiki's version alone: %v %v, want never named", kind, err)
	}
	if err := st.HadUsersBefore(); err != nil {
		t.Fatalf("Zonewiki's version alone: can't be named: %v", err)
	}
	for _, c := range []struct{ user, rel, says string }{
		{"alice", "ideas.md", "alice made changes"},
		{Visitor, "visit.md", "anonymous made changes"},
		{"", layouttest.Own("bob", "plan.md"), "spaces/~ holds a page"},
		{"", layouttest.Space("garden", "plan.md"), "spaces/garden holds a page"},
		{"", "private/carol/plan.md", "private/carol holds"},
		{"", "groups/team/plan.md", "groups/team holds"},
	} {
		t.Run(c.rel, func(t *testing.T) {
			st := openStoreSQLite(t)
			startKindSQLiteLand(t, st, c.user, c.rel)
			if kind, err := st.StartKind(); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("start: %v %v, want refused, naming %s", kind, err, c.says)
			}
			if err := st.HadUsersBefore(); c.user != "" || strings.HasPrefix(c.rel, "private/") || strings.HasPrefix(c.rel, "groups/") {
				if err == nil || !strings.Contains(err.Error(), c.says) {
					t.Errorf("naming: %v, want refused, naming %s", err, c.says)
				}
			}
		})
	}
}

// The store's own reads at a start or a naming make no database where
// none is (a first start's folder, checked before: OtherStoreError): a
// folder without wiki.db has no version and no folder, and is left
// without one.
func TestASQLiteStartsReadsMakeNoDatabase(t *testing.T) {
	set(t, &openStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
			s, err := sqlitestore.Open(context.Background(), db, rules, sqlitestore.Options{NoSync: !sync})
			if err == nil {
				t.Cleanup(func() { s.Close() })
			}
			return s, err
		}})
	st := testStore(t, nil)
	st.Cfg.Caps = openStore.Caps
	if kind, err := st.StartKind(); err != nil || kind != NotNamed {
		t.Errorf("a first start: %v %v, want never named", kind, err)
	}
	if err := st.HadUsersBefore(); err != nil {
		t.Errorf("a first naming: %v", err)
	}
	for _, name := range DBFiles() {
		if _, err := os.Stat(filepath.Join(st.Cfg.Data, name)); err == nil {
			t.Errorf("%s made by the reads", name)
		}
	}
}
