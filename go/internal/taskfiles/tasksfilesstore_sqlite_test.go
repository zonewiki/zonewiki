//go:build sqlitestore

package taskfiles_test

import (
	"context"
	"testing"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
)

// Under the tag sqlitestore the tests' store is a SQLite store in a
// database beside the fixture's root (root + ".db"), closed when the test
// ends: every test of the package then runs on it, those that look at the
// disk skipped (tasksFilesOnDiskOnly). A hand's text is landed: the
// database has no other way in.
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
}
