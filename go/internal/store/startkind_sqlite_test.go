//go:build sqlitestore

package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
// a user's folder (~/bob/), a space's at its top (garden/), or a folder in
// groups/ (as old wikis kept a group's pages) holds a page, though only
// Zonewiki wrote it (the store is asked, not the disk). Else the first
// visitor to /setup would be admin over every page in it. Zonewiki's own
// versions elsewhere leave it never named.
func TestASQLiteWikiThatLostItsUsersIsNoOnesToSetUp(t *testing.T) {
	st := openStoreSQLite(t)
	startKindSQLiteLand(t, st, "", "main/home.md")
	if kind, err := st.StartKind(); err != nil || kind != NotNamed {
		t.Fatalf("Zonewiki's version alone: %v %v, want never named", kind, err)
	}
	if err := st.HadUsersBefore(); err != nil {
		t.Fatalf("Zonewiki's version alone: can't be named: %v", err)
	}
	for _, c := range []struct{ user, rel, says string }{
		{"alice", "main/ideas.md", "alice made changes"},
		{Visitor, "main/visit.md", "anonymous made changes"},
		{"", "~/bob/home/plan.md", "~ holds a page"},
		{"", "garden/plan.md", "garden holds a page"},
		{"", "groups/team/plan.md", "groups/team holds"},
	} {
		t.Run(c.rel, func(t *testing.T) {
			st := openStoreSQLite(t)
			startKindSQLiteLand(t, st, c.user, c.rel)
			if kind, err := st.StartKind(); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("start: %v %v, want refused, naming %s", kind, err, c.says)
			}
			if err := st.HadUsersBefore(); c.user != "" || strings.HasPrefix(c.rel, "groups/") {
				if err == nil || !strings.Contains(err.Error(), c.says) {
					t.Errorf("naming: %v, want refused, naming %s", err, c.says)
				}
			}
		})
	}
}

// The same wiki.db with its format file (4) but its settings lost: a
// user's folder (~/), a space's at its top or a user's version says the
// users' file is lost; main's pages by Zonewiki alone leave it never named.
func TestASQLiteFormat4WikiThatLostItsUsersIsNoOnesToSetUp(t *testing.T) {
	for _, c := range []struct{ user, rel, says string }{
		{"", "main/home.md", ""},
		{"alice", "main/ideas.md", "a version by alice is there"},
		{"", "~/bob/home/plan.md", "~ is there"},
		{"", "garden/plan.md", "garden is there"},
	} {
		t.Run(c.rel, func(t *testing.T) {
			st := openStoreSQLite(t)
			startKindSQLiteLand(t, st, c.user, c.rel)
			if _, err := st.WriteWikiFormat(ReposFormat); err != nil {
				t.Fatal(err)
			}
			kind, err := st.StartKind()
			switch {
			case c.says == "" && (err != nil || kind != NotNamed):
				t.Errorf("start: %v %v, want never named", kind, err)
			case c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says) || !strings.Contains(err.Error(), "users' file is lost")):
				t.Errorf("start: %v %v, want the users' file said lost, naming %s", kind, err, c.says)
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
