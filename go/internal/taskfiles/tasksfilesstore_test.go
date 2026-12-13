package taskfiles

import (
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// OpenTasksFilesStore: a git store on the folder root that keeps no
// history, held to rules: set by tasksfilesstore_ext_test.go, whose
// package may import the git store (this one can't: the git store imports
// what imports taskfiles).
var OpenTasksFilesStore func(root string, rules storage.NameRules) (storage.Store, error)

// tasksFilesRules: the name rules of the tests' store: the task files and
// registries of the owners keeperOf knows (TaskRel), as the wiki's file
// rule takes them, and a file in no "_" folder (a page's, as the wiki's
// rule takes one put by hand in a page's folder); a page anywhere.
var tasksFilesRules = storage.NameRules{
	Page: func(string) bool { return true },
	File: func(rel string) bool { return TaskRel(rel, keeperOf) || !strings.Contains("/"+rel, "/_") },
}

// tasksFilesStore: a git store on root, whose files a test's Store reads
// through (Storage) and whose Land it lands its writes by, as the wiki's
// does.
func tasksFilesStore(t testing.TB, root string) storage.Store {
	t.Helper()
	st, err := OpenTasksFilesStore(root, tasksFilesRules)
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
