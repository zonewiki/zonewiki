//go:build sqlitestore

package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A new wiki's first start on the SQLite store with users in its settings
// names it (NameNow), and so does each start after until its naming ends
// (NoteFormat): the format file, written once the database is there, says
// it is not named yet.
func TestSQLiteUnnamedIsNamedNowUntilItsNaming(t *testing.T) {
	st := dbMissingStore(t)
	withUsers(t, st, "alice")
	for _, start := range []string{"the first start", "the next"} {
		dbMissingDo(t, st.StartFolder(st.Settings()))
		if got := startUnnamedText(t, st); got != "4 unnamed\n" {
			t.Errorf("%s: the format file %q", start, got)
		}
		if kind, err := st.StartKind(); kind != NameNow || err != nil {
			t.Errorf("%s: %v, %v; want NameNow", start, kind, err)
		}
	}
	dbMissingDo(t, st.NoteFormat(WikiFormat))
	if kind, err := st.StartKind(); kind != Named || err != nil {
		t.Errorf("once named: %v, %v; want Named", kind, err)
	}
}

// The database comes before the format file: where it can't be made, no
// file is written; and one not named yet without its database lost it:
// refused, none made.
func TestSQLiteUnnamedDatabaseBeforeTheFile(t *testing.T) {
	st := dbMissingStore(t)
	dbMissingDo(t, os.Mkdir(filepath.Join(st.Cfg.Data, DBName), 0o700))
	if err := st.StartFolder(st.Settings()); err == nil {
		t.Error("a database that can't be made: the start goes on")
	}
	if got := startUnnamedText(t, st); got != "" {
		t.Errorf("no database, and the format file %q", got)
	}
	dbMissingDo(t, os.Remove(filepath.Join(st.Cfg.Data, DBName)))
	dbMissingDo(t, WriteUnnamedIn(st.Cfg.Data))
	if err := st.StartFolder(st.Settings()); err == nil || !strings.Contains(err.Error(), DBName+" is missing") {
		t.Errorf("not named yet, without its database: %v, want refused", err)
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, DBName)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s made: %v", DBName, err)
	}
}
