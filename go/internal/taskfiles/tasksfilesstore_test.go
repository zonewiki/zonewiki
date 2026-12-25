package taskfiles

import (
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// OpenTasksFilesStore: the tests' store for the folder root, held to
// rules, closed when t ends: a git store on root keeping no history, set
// by tasksfilesstore_ext_test.go, whose package may import the git store
// (this one can't: the git store imports what imports taskfiles); under
// the tag sqlitestore a SQLite store beside root
// (tasksfilesstore_sqlite_test.go), so that every test of this package
// runs on both stores.
var OpenTasksFilesStore func(t testing.TB, root string, rules storage.NameRules) (storage.Store, error)

// TasksFilesByHand: puts text at rel in st (root its folder) as a hand
// does, not as the task store: the git store's file written on the disk
// under root, uncommitted; the SQLite store's landed, the one way to it
// (nil when the text is gone, a removal). Set beside OpenTasksFilesStore.
var TasksFilesByHand func(st storage.Store, root, rel string, text *string) error

// TasksFilesUnreadable: the file rel in st (root its folder) one the
// store can't read until t ends, as a broken disk leaves it: on the git
// store its mode (modetest.Unreadable: t skipped where the process reads
// past it), a folder's too; on the SQLite store its entry's row broken
// (its stamp and size no numbers, as sqlitestore's tests break one),
// files only. Set beside OpenTasksFilesStore.
var TasksFilesUnreadable func(t testing.TB, st storage.Store, root, rel string)

// TasksFilesTakenBack: the error with which the tests' store answers a
// landing taken back in part (storage.ErrTakeBack), in its own wrapping;
// nil on the SQLite store, which has no such answer. Set beside
// OpenTasksFilesStore.
var TasksFilesTakenBack func(t testing.TB) error

// TasksFilesOnDisk: whether the tests' store keeps its files on the disk
// under the fixture's root (the git store), so a test may look at them,
// hand-edit them, or stop the disk under them; false under the tag
// sqlitestore. Set beside OpenTasksFilesStore.
var TasksFilesOnDisk bool

// tasksFilesOnDiskOnly skips t where the store keeps no files on the
// disk (TasksFilesOnDisk false): why says what the test looks at that
// only a disk has (its syncs, a file's mode, a hand edit's bytes).
func tasksFilesOnDiskOnly(t testing.TB, why string) {
	t.Helper()
	if !TasksFilesOnDisk {
		t.Skip("on the git store only: " + why)
	}
}

// tasksFilesRules: the name rules of the tests' store: the task files and
// registries of the owners keeperOf knows (TaskRel), as the wiki's file
// rule takes them, and a file in no "_" folder (a page's, as the wiki's
// rule takes one put by hand in a page's folder), and anything in a
// task's files folder (_tasks/files/<id>/, the uploads the wiki's rule
// takes there); a page anywhere.
var tasksFilesRules = storage.NameRules{
	Page: func(string) bool { return true },
	File: func(rel string) bool {
		return TaskRel(rel, keeperOf) || !strings.Contains("/"+rel, "/_") || strings.Contains("/"+rel, "/_tasks/files/")
	},
}

// tasksFilesStore: the tests' store for root (OpenTasksFilesStore), whose files a test's Store reads
// through (Storage) and whose Land it lands its writes by, as the wiki's
// does.
func tasksFilesStore(t testing.TB, root string) storage.Store {
	t.Helper()
	st, err := OpenTasksFilesStore(t, root, tasksFilesRules)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// relIn: the path p in the fixture's wiki as the store names it ("" for
// one outside it).
func (f *fixture) relIn(p string) string {
	rel, _ := f.relOf(p)
	return rel
}
