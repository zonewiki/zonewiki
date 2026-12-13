package taskfiles

import (
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// OpenTasksFilesStore: a git store's files on the folder root, held to
// rules: set by tasksfilesstore_ext_test.go, whose package may import the
// git store (this one can't: the git store imports what imports
// taskfiles).
var OpenTasksFilesStore func(root string, rules storage.NameRules) (storage.Files, error)

// tasksFilesRules: the name rules of the tests' store: the task files and
// registries of the owners keeperOf knows (TaskRel), as the wiki's file
// rule takes them, and a file in no "_" folder (a page's, as the wiki's
// rule takes one put by hand in a page's folder); a page anywhere.
var tasksFilesRules = storage.NameRules{
	Page: func(string) bool { return true },
	File: func(rel string) bool { return TaskRel(rel, keeperOf) || !strings.Contains("/"+rel, "/_") },
}

// tasksFilesStore: the files of a git store on root, what a test's Store
// reads through (Storage), as the wiki's does.
func tasksFilesStore(t testing.TB, root string) func() storage.Files {
	t.Helper()
	files, err := OpenTasksFilesStore(root, tasksFilesRules)
	if err != nil {
		t.Fatal(err)
	}
	return func() storage.Files { return files }
}

// relIn: the path p in the fixture's wiki as the store names it ("" for
// one outside it).
func (f *fixture) relIn(p string) string {
	rel, _ := f.relOf(p)
	return rel
}
