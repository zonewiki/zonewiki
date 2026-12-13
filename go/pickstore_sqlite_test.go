//go:build sqlitestore

package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/storage"
)

// The tagged build keeps the git store unless ZONE_STORE says sqlite, and
// refuses any other word; sqlite sets the SQLite store's opener (its
// database wiki.db in the wiki's folder, with a history and no remote or
// transfer) and is refused for now: the access checks still need git's
// history, so neither a command nor the server opens the wiki on it.
func TestZoneStorePicksSQLiteAndRefusesItForNow(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string { return map[string]string{"ZONE_STORE": v}[k] }
	}
	for _, v := range []string{"", "git", " Git "} {
		if o, err := pickStore(env(v)); err != nil || o != nil {
			t.Errorf("ZONE_STORE=%q: %v, opener %v; want the git store", v, err, o)
		}
	}
	if o, err := pickStore(env("postgres")); err == nil || o != nil {
		t.Errorf("ZONE_STORE=postgres: %v, opener %v; want refused", err, o)
	}
	o, err := pickStore(env("sqlite"))
	if !errors.Is(err, errSQLiteNotYet) || err.Error() != "the SQLite store can't serve yet: access checks still need git's history" {
		t.Errorf("ZONE_STORE=sqlite: %v; want refused for now", err)
	}
	if o == nil || !o.Caps.History || o.Caps.Remote || o.Caps.Transfer || o.Caps.Upkeep {
		t.Fatalf("the SQLite opener: %+v", o)
	}
	db := filepath.Join(t.TempDir(), "wiki.db")
	s, err := o.Open(db, storage.NameRules{Page: func(string) bool { return true }}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.(interface{ Close() error }).Close()
	if _, err := os.Stat(db); err != nil {
		t.Errorf("no database made: %v", err)
	}
}
