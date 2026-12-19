package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
)

// historyStoreToday: each Go file that names HistoryStore (Access's, the
// history of the wiki kept whole: one store's, failing with several) or
// store.WholeHistory (which it answers), with how many times, its tests
// too. The callers left read the whole
// wiki's history (Changes, the latest versions, the pages' last commits,
// the deleted pages, the tasks' mark, the page view's stamp) until it is
// asked per store and merged (the router design's R5, which takes
// HistoryStore away); the tests read their one store's.
var historyStoreToday = map[string]int{
	"internal/access/joinedskips_test.go":       1,
	"internal/access/pagepaths.go":              1,
	"internal/content/changeslog.go":            1,
	"internal/content/storesuite_test.go":       3,
	"internal/content/storesuite_x1_test.go":    3,
	"internal/content/storesuite_x2_test.go":    1,
	"internal/content/storesuite_x3_test.go":    1,
	"internal/content/storesuite_x5_test.go":    2,
	"internal/content/tagundolanding_test.go":   2,
	"internal/pages/appendlanding_test.go":      1,
	"internal/pages/deletedpages.go":            1,
	"internal/pages/helpers_test.go":            5,
	"internal/pages/lastchange.go":              2,
	"internal/pages/moves_test.go":              1,
	"internal/pages/pagewritemeanwhile_test.go": 2,
	"internal/shared/latestversions.go":         1,
	"internal/shared/unversioned.go":            1,
	"internal/tasks/helpers_test.go":            12,
	"internal/tasks/tasksetup.go":               2,
}

// HistoryStore's callers only get fewer (historyStoreToday): a question
// by a rel, a version or a scope asks the history of the store that
// holds it (HistoryOfRel, HistoryOfVersion, HistoriesIn, HistoryRels), so that
// once the wiki is kept in a store per space it reaches the right one.
// Every Go file is read, tests included; a use is a selector named
// HistoryStore or WholeHistory (store.WholeHistory, which HistoryStore
// answers: a way round it), called or not (a method value: f :=
// ac.HistoryStore), of any receiver (an embedding's too). Package store's
// own calls of WholeHistory, by its bare name, aren't counted.
func TestHistoryStoreCallersOnlyGetFewer(t *testing.T) {
	found := map[string][]string{}
	for _, dir := range goFolders(t) {
		files, err := filepath.Glob(dir + "/*.go")
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok && (sel.Sel.Name == "HistoryStore" || sel.Sel.Name == "WholeHistory") {
					where := filepath.ToSlash(file)
					found[where] = append(found[where], fset.Position(sel.Pos()).String())
				}
				return true
			})
		}
	}
	holdTo(t, nil, found, historyStoreToday, "a use of HistoryStore or store.WholeHistory (the history of the wiki kept whole)",
		"Ask the history of the store that holds what you read: HistoryOfRel(rel), HistoryOfVersion(version), HistoriesIn(scope) or HistoryRels(rels).")
}
