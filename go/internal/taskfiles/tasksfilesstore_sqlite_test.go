//go:build sqlitestore

package taskfiles_test

import (
	"context"
	"database/sql"
	"net/url"
	"testing"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
)

// Under the tag sqlitestore the tests' store is a SQLite store in a
// database beside the fixture's root (root + ".db"), closed when the test
// ends: every test of the package then runs on it, those that look at the
// disk skipped (tasksFilesOnDiskOnly). A hand's text is landed: the
// database has no other way in; a file it can't read, a row broken
// through a second handle on the database (the driver the store
// registered).
func init() {
	taskfiles.OpenTasksFilesStore = func(t testing.TB, root string, rules storage.NameRules) (storage.Store, error) {
		s, err := sqlitestore.Open(context.Background(), root+".db", rules, sqlitestore.Options{})
		if err == nil {
			t.Cleanup(func() { s.Close() })
		}
		return s, err
	}
	taskfiles.TasksFilesByHand = func(st storage.Store, _, rel string, text *string) error {
		_, err := st.Land(context.Background(), storage.Landing{Writes: []storage.Write{{Rel: rel, Text: text}}})
		return err
	}
	taskfiles.TasksFilesUnreadable = func(t testing.TB, _ storage.Store, root, rel string) {
		t.Helper()
		db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: root + ".db"}).EscapedPath()+"?_pragma=busy_timeout(10000)")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		r, err := db.Exec("UPDATE entries SET stamp = 'broken', size = 'broken' WHERE rel = ?", rel)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := r.RowsAffected(); n != 1 || err != nil {
			t.Fatalf("%s: %d entries broken, %v: want its one", rel, n, err)
		}
	}
}
