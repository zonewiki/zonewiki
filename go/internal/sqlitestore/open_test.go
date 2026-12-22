//go:build sqlitestore

package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// sqliteOpenFresh: a store opened in a new database under t's folder, and
// the database's path; closed when t ends.
func sqliteOpenFresh(t *testing.T, o Options) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "wiki?#%.db") // characters a URI would take apart
	s, err := Open(context.Background(), path, storagetest.Rules(), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

// sqliteRaw: the database at path opened by the driver alone, as a store's
// own tables would be seen by someone else; closed when t ends.
func sqliteRaw(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: path}).EscapedPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// sqliteAsk: the one value q answers on db.
func sqliteAsk[T any](t *testing.T, db *sql.DB, q string) T {
	t.Helper()
	var v T
	if err := db.QueryRow(q).Scan(&v); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return v
}

func TestOpenMakesANewStoreAtTheSchemasVersion(t *testing.T) {
	s, path := sqliteOpenFresh(t, Options{})
	if v := sqliteAsk[int](t, s.read, "PRAGMA user_version"); v != SchemaVersion {
		t.Errorf("user_version %d, want %d", v, SchemaVersion)
	}
	rows, err := s.read.Query("SELECT name FROM sqlite_schema WHERE type IN ('table', 'index') AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		names = append(names, n)
	}
	want := []string{"blobs", "changes", "changes_before", "changes_blob", "changes_from", "changes_rel", "chunks", "entries", "entries_blob", "entries_fold", "entries_landed", "entries_unversioned", "meta", "space_moves", "versions"}
	if !slices.Equal(names, want) {
		t.Errorf("tables and indexes %v, want %v", names, want)
	}
	if n := sqliteAsk[int](t, s.read, "SELECT value FROM meta WHERE key = 'stamp'"); n != 0 {
		t.Errorf("a new store's stamp %d, want 0", n)
	}
	if id := sqliteAsk[string](t, s.read, "SELECT value FROM meta WHERE key = 'store'"); !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(id) {
		t.Errorf("store id %q, want 32 hex digits", id)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the database isn't at the path it was given: %v", err)
	}
}

func TestEveryConnectionRunsTheStoresPragmas(t *testing.T) {
	for _, c := range []struct {
		o    Options
		sync string
	}{{Options{}, "2"}, {Options{NoSync: true}, "1"}} {
		s, _ := sqliteOpenFresh(t, c.o)
		for name, db := range map[string]*sql.DB{"writer": s.write, "reader": s.read} {
			for q, want := range map[string]string{
				"PRAGMA journal_mode": "wal", "PRAGMA synchronous": c.sync, "PRAGMA foreign_keys": "1",
				"PRAGMA cache_size": "-2000", "PRAGMA mmap_size": "0", "PRAGMA busy_timeout": "5000",
			} {
				if got := sqliteAsk[string](t, db, q); got != want {
					t.Errorf("%+v %s: %s is %s, want %s", c.o, name, q, got, want)
				}
			}
		}
		if _, err := s.read.Exec("INSERT INTO meta (key, value) VALUES ('x', 1)"); err == nil {
			t.Error("a reader wrote: its connections are query_only")
		}
		if _, err := s.write.Exec("INSERT INTO entries (rel, fold, kind, blob, stamp, modified, created, size) VALUES ('a.md', 'a.md', 1, 99, 1, 0, 0, 0)"); err == nil {
			t.Error("an entry of a blob that isn't there was written: foreign keys are off")
		}
	}
}

func TestOpenAgainKeepsTheStore(t *testing.T) {
	s, path := sqliteOpenFresh(t, Options{})
	id := sqliteAsk[string](t, s.read, "SELECT value FROM meta WHERE key = 'store'")
	if _, err := s.write.Exec("UPDATE meta SET value = 7 WHERE key = 'stamp'"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err := Open(context.Background(), path, storagetest.Rules(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if again := sqliteAsk[string](t, s.read, "SELECT value FROM meta WHERE key = 'store'"); again != id {
		t.Errorf("store id %q after opening again, was %q: the store was made anew", again, id)
	}
	if n := sqliteAsk[int](t, s.read, "SELECT value FROM meta WHERE key = 'stamp'"); n != 7 {
		t.Errorf("stamp %d after opening again, want 7", n)
	}
}

func TestOpenRefusesANewerSchemaAndLeavesIt(t *testing.T) {
	s, path := sqliteOpenFresh(t, Options{})
	s.Close()
	raw := sqliteRaw(t, path)
	if _, err := raw.Exec("PRAGMA user_version = 2"); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(context.Background(), path, storagetest.Rules(), Options{}); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("Open of a newer schema: %v, want ErrNewerSchema", err)
	}
	if v := sqliteAsk[int](t, raw, "PRAGMA user_version"); v != 2 {
		t.Errorf("user_version %d after the refusal, want 2 as it was", v)
	}
}

func TestOpenRefusesADatabaseItDidNotMake(t *testing.T) {
	cases := map[string]string{
		"tables, no version": "CREATE TABLE notes (x)",
		"an older version":   "PRAGMA user_version = -1",
	}
	for name, q := range cases {
		path := filepath.Join(t.TempDir(), "other.db")
		raw := sqliteRaw(t, path)
		if _, err := raw.Exec(q); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(context.Background(), path, storagetest.Rules(), Options{}); err == nil || errors.Is(err, ErrNewerSchema) {
			t.Errorf("%s: Open answered %v, want a refusal", name, err)
		}
		if n := sqliteAsk[int](t, raw, "SELECT count(*) FROM sqlite_schema WHERE name = 'meta'"); n != 0 {
			t.Errorf("%s: the store's tables were written into a database it didn't make", name)
		}
	}
}

func TestOpenRefusesAFileThatIsNoDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "page.md")
	text := []byte("# A page, not a database\n\nwith enough text to fill SQLite's header of 100 bytes, which it reads first, and then some more.\n")
	if err := os.WriteFile(path, text, 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := Open(context.Background(), path, storagetest.Rules(), Options{}); err == nil {
		s.Close()
		t.Fatal("Open took a page for a database")
	}
	if got, _ := os.ReadFile(path); string(got) != string(text) {
		t.Errorf("the file changed: %q", got)
	}
}

// sqliteForeign: a database at a new path in rollback mode (not WAL), as
// another program leaves one, made by qs; its bytes after closing.
func sqliteForeign(t *testing.T, qs ...string) (string, []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "other.db")
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: path}).EscapedPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range qs {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	db.Close()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, b
}

func TestOpenLeavesAFileItRefusesByteForByte(t *testing.T) {
	cases := map[string][]string{
		"a newer schema":     {"CREATE TABLE meta (x)", "PRAGMA user_version = 2"},
		"tables, no version": {"CREATE TABLE notes (x)", "INSERT INTO notes VALUES (1)"},
		"an unknown version": {"PRAGMA user_version = -1"},
	}
	for name, qs := range cases {
		path, before := sqliteForeign(t, qs...)
		if _, err := Open(context.Background(), path, storagetest.Rules(), Options{}); err == nil {
			t.Fatalf("%s: Open took it", name)
		} else if name == "a newer schema" && !errors.Is(err, ErrNewerSchema) {
			t.Errorf("%s: %v, want ErrNewerSchema", name, err)
		}
		if after, _ := os.ReadFile(path); string(after) != string(before) {
			t.Errorf("%s: the file changed though Open refused it (bytes 18, 19: %v, were %v)", name, after[18:20], before[18:20])
		}
		for _, side := range []string{"-wal", "-shm", "-journal"} {
			if _, err := os.Stat(path + side); err == nil {
				t.Errorf("%s: Open left %s beside it", name, filepath.Base(path+side))
			}
		}
	}
}

func TestOpenRefusesAStoreWithoutWhatItReadsAtOpen(t *testing.T) {
	path, _ := sqliteForeign(t, "PRAGMA user_version = 1")
	if s, err := Open(context.Background(), path, storagetest.Rules(), Options{}); err == nil {
		s.Close()
		t.Error("a database at the schema's version without its tables was taken as a store")
	}
	s, path := sqliteOpenFresh(t, Options{})
	s.Close()
	if _, err := sqliteRaw(t, path).Exec("DELETE FROM meta WHERE key = 'store'"); err != nil {
		t.Fatal(err)
	}
	if s, err := Open(context.Background(), path, storagetest.Rules(), Options{}); err == nil {
		s.Close()
		t.Error("a store without its id in meta was opened")
	}
}

// A store that lost a version, the newest (which max(id) alone doesn't
// tell) or one between, is refused at open with ErrLostRows, left as it
// is; one with all its versions opens.
func TestOpenRefusesAStoreThatLostAVersion(t *testing.T) {
	t.Parallel()
	for _, lost := range []int{3, 2} {
		s, path := sqliteOpenFresh(t, Options{})
		for _, text := range []string{"1\n", "2\n", "3\n"} {
			if _, err := s.Land(context.Background(), storage.Landing{User: "alice", Message: "m", Writes: []storage.Write{{Rel: "a.md", Text: storagetest.Text(text)}}}); err != nil {
				t.Fatal(err)
			}
		}
		s.Close()
		if s, err := Open(context.Background(), path, storagetest.Rules(), Options{}); err != nil {
			t.Fatalf("a whole store refused: %v", err)
		} else {
			s.Close()
		}
		db := sqliteRaw(t, path)
		for _, q := range []string{"DELETE FROM changes WHERE version = ?", "DELETE FROM versions WHERE id = ?"} {
			if _, err := db.Exec(q, lost); err != nil {
				t.Fatal(err)
			}
		}
		db.Close()
		if s, err := Open(context.Background(), path, storagetest.Rules(), Options{}); !errors.Is(err, ErrLostRows) {
			if err == nil {
				s.Close()
			}
			t.Errorf("the version %d lost: %v, want ErrLostRows", lost, err)
		}
	}
}

// A store whose counter of versions made (its sqlite_sequence row) is
// lost is refused, the error naming the way out; with the row put back
// as it says, it opens.
func TestOpenRefusesAStoreThatLostItsVersionCounter(t *testing.T) {
	t.Parallel()
	s, path := sqliteOpenFresh(t, Options{})
	for _, text := range []string{"1\n", "2\n"} {
		if _, err := s.Land(context.Background(), storage.Landing{User: "alice", Message: "m", Writes: []storage.Write{{Rel: "a.md", Text: storagetest.Text(text)}}}); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	db := sqliteRaw(t, path)
	if _, err := db.Exec("DELETE FROM sqlite_sequence WHERE name = 'versions'"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(context.Background(), path, storagetest.Rules(), Options{})
	if err == nil {
		s.Close()
	}
	const fix = "INSERT INTO sqlite_sequence (name, seq) VALUES ('versions', 2)"
	if !errors.Is(err, ErrLostRows) || !strings.Contains(err.Error(), fix) {
		t.Fatalf("the counter lost: %v, want ErrLostRows naming %q", err, fix)
	}
	db = sqliteRaw(t, path)
	if _, err := db.Exec(fix); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err = Open(context.Background(), path, storagetest.Rules(), Options{})
	if err != nil {
		t.Fatalf("the counter put back: %v", err)
	}
	s.Close()
}
