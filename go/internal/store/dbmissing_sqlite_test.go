//go:build sqlitestore

package store

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
)

// L-a: a SQLite wiki in ReposFormat always has its database, as a git
// one has main/: a new wiki's start makes wiki.db before it writes the
// format file, and a start whose wiki.db is gone (a restore without it,
// a hand that removed it) is refused, never begun on an empty database
// its users' pages aren't in.
func TestSQLiteStartRefusesFormat4WithoutDatabase(t *testing.T) {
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
	if err := st.StartFolder(st.Settings()); err != nil {
		t.Fatalf("a new wiki's start: %v", err)
	}
	db := filepath.Join(st.Cfg.Data, DBName)
	if _, err := os.Lstat(db); err != nil {
		t.Fatalf("a new wiki in format %d without its database: %v", ReposFormat, err)
	}
	for _, name := range DBFiles() {
		if err := os.Remove(filepath.Join(st.Cfg.Data, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
	err := st.StartFolder(st.Settings())
	if err == nil || !strings.Contains(err.Error(), DBName+" is missing") {
		t.Errorf("a start in format %d without %s: %v, want it refused", ReposFormat, DBName, err)
	}
	if _, err := os.Lstat(db); err == nil {
		t.Errorf("the refused start made %s", DBName)
	}
}
