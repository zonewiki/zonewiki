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

// dbMissingStore: a store of a new wiki's folder on the SQLite store
// (openStore, put back when the test ends), not started yet.
func dbMissingStore(t *testing.T) *Store {
	t.Helper()
	setAlone(t, &openStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
			s, err := sqlitestore.Open(context.Background(), db, rules, sqlitestore.Options{NoSync: !sync})
			if err == nil {
				t.Cleanup(func() { s.Close() })
			}
			return s, err
		}})
	// Never started: the subject is a new wiki's first start.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	st.Cfg.Caps = openStore.Caps
	return st
}

// L-a: a SQLite wiki in ReposFormat always has its database, as a git
// one has main/: a new wiki's start makes wiki.db before it writes the
// format file, and a start whose wiki.db is gone (a restore without it,
// a hand that removed it) is refused, never begun on an empty database
// its users' pages aren't in.
func TestSQLiteStartRefusesFormat4WithoutDatabase(t *testing.T) {
	st := dbMissingStore(t)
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

// A start in ReposFormat whose wiki.db is no regular file with bytes in
// it (a symlink, dangling or not, a folder, an empty file a restore cut
// off) is refused as one without its database: never begun on an empty
// database, nor on one outside the wiki's folder.
func TestSQLiteStartRefusesFormat4DatabaseThatIsNoFile(t *testing.T) {
	for _, c := range []struct {
		name string
		put  func(t *testing.T, db string)
	}{
		{"dangling symlink", func(t *testing.T, db string) { dbMissingDo(t, os.Symlink(filepath.Join(t.TempDir(), "gone.db"), db)) }},
		{"symlink", func(t *testing.T, db string) {
			to := filepath.Join(t.TempDir(), "other.db")
			dbMissingDo(t, os.WriteFile(to, []byte("SQLite format 3\x00"), 0o600))
			dbMissingDo(t, os.Symlink(to, db))
		}},
		{"folder", func(t *testing.T, db string) { dbMissingDo(t, os.Mkdir(db, 0o700)) }},
		{"empty", func(t *testing.T, db string) { dbMissingDo(t, os.WriteFile(db, nil, 0o600)) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := dbMissingStore(t)
			if err := st.StartFolder(st.Settings()); err != nil {
				t.Fatalf("a new wiki's start: %v", err)
			}
			for _, name := range DBFiles() {
				if err := os.Remove(filepath.Join(st.Cfg.Data, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
					t.Fatal(err)
				}
			}
			c.put(t, filepath.Join(st.Cfg.Data, DBName))
			if err := st.StartFolder(st.Settings()); err == nil || !strings.Contains(err.Error(), DBName) {
				t.Errorf("a start in format %d on a %s %s: %v, want it refused", ReposFormat, c.name, DBName, err)
			}
		})
	}
}

// dbMissingDo: the test fails where err isn't nil.
func dbMissingDo(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A start stopped between the database and the format file (wiki.db
// made, empty of pages, no .zone-format yet) is a new wiki's start at
// the next: it finishes the wiki in ReposFormat, never named.
func TestSQLiteStartAfterADatabaseWithoutFormatFileFinishesTheNewWiki(t *testing.T) {
	st := dbMissingStore(t)
	s, err := openStore.Open(filepath.Join(st.Cfg.Data, DBName), storage.NameRules{Page: func(string) bool { return true }}, false)
	if err != nil {
		t.Fatal(err)
	}
	dbMissingDo(t, s.(interface{ Close() error }).Close())
	if n, err := st.ReadWikiFormat(); err != nil || n != 0 {
		t.Fatalf("before the start: format %d, %v; want none", n, err)
	}
	if err := st.StartFolder(st.Settings()); err != nil {
		t.Fatalf("the start after the stop: %v", err)
	}
	if n, err := st.ReadWikiFormat(); err != nil || n != ReposFormat {
		t.Errorf("after the start: format %d, %v; want %d", n, err, ReposFormat)
	}
	if kind, err := st.StartKind(); err != nil || kind != NotNamed {
		t.Errorf("after the start: %v, %v; want never named", kind, err)
	}
}

// A new wiki's first start (no format file yet) on a wiki.db that is no
// regular file (a symlink, dangling or not, a folder), or with a
// wiki.db-wal or -shm and no wiki.db (a stray SQLite would take up into
// the new database), is refused, nothing written: never a database
// opened outside the wiki's folder, nor a format file over it.
func TestSQLiteFirstStartRefusesADatabaseThatIsNoFile(t *testing.T) {
	for _, c := range []struct {
		name string
		put  func(t *testing.T, data string)
	}{
		{"dangling symlink", func(t *testing.T, data string) {
			dbMissingDo(t, os.Symlink(filepath.Join(t.TempDir(), "gone.db"), filepath.Join(data, DBName)))
		}},
		{"symlink", func(t *testing.T, data string) {
			to := filepath.Join(t.TempDir(), "other.db")
			dbMissingDo(t, os.WriteFile(to, nil, 0o600))
			dbMissingDo(t, os.Symlink(to, filepath.Join(data, DBName)))
		}},
		{"folder", func(t *testing.T, data string) { dbMissingDo(t, os.Mkdir(filepath.Join(data, DBName), 0o700)) }},
		{"stray wal", func(t *testing.T, data string) {
			dbMissingDo(t, os.WriteFile(filepath.Join(data, DBName+"-wal"), []byte("wal"), 0o600))
		}},
		{"stray shm", func(t *testing.T, data string) {
			dbMissingDo(t, os.WriteFile(filepath.Join(data, DBName+"-shm"), []byte("shm"), 0o600))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := dbMissingStore(t)
			c.put(t, st.Cfg.Data)
			if err := st.StartFolder(st.Settings()); err == nil || !strings.Contains(err.Error(), DBName) {
				t.Errorf("a first start on a %s: %v, want it refused", c.name, err)
			}
			if n, err := st.ReadWikiFormat(); err != nil || n != 0 {
				t.Errorf("the refused start wrote format %d (%v)", n, err)
			}
		})
	}
}

// A start in ReposFormat whose wiki.db-wal or -shm is a symlink (which
// SQLite would follow outside the wiki's folder) is refused.
func TestSQLiteStartRefusesASymlinkedWAL(t *testing.T) {
	for _, name := range DBFiles()[1:] {
		t.Run(name, func(t *testing.T) {
			st := dbMissingStore(t)
			if err := st.StartFolder(st.Settings()); err != nil {
				t.Fatalf("a new wiki's start: %v", err)
			}
			at := filepath.Join(st.Cfg.Data, name)
			if err := os.Remove(at); err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Fatal(err)
			}
			dbMissingDo(t, os.Symlink(filepath.Join(t.TempDir(), "elsewhere"), at))
			if err := st.StartFolder(st.Settings()); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("a start with %s a symlink: %v, want it refused", name, err)
			}
		})
	}
}
