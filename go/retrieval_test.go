package main

import (
	"go/ast"
	"slices"
	"strings"
	"testing"
)

// Search and retrieval (retrieval.go, searchdocs.go, searchindex.go,
// searchrank.go): what the API tests can't reach.

// Search names the shared place where a place's docs differ by what the
// place is, and nowhere else: no index, key or file is everyone's but by
// the mechanism every place's are (PlaceOfDoc, IndexCache.View, PlacePath).
// The list only gets shorter.
func TestSearchKeepsNoIndexForEveryoneApart(t *testing.T) {
	today := map[string]int{
		"internal/wiki/searchindex.go IndexCache.PlacePath": 1, // its files are in the index folder itself, a group's in a folder there
	}
	// The semantic index is a package (go/internal/semantic), which can't
	// name the shared place; semantic.go is what the wiki hands it.
	searchFiles := []string{"internal/wiki/retrieval.go", "internal/web/retrievalweb.go", "internal/wiki/searchdocs.go", "internal/wiki/searchindex.go", "internal/wiki/searchrank.go", "internal/wiki/semantic.go"}
	s := readSource(t)
	found := s.outside(nil, func(n ast.Node) bool {
		return s.named(n, "Everyone", "sharedDocs") || s.of(n, "Place", "Shared")
	})
	for where := range found {
		if file, _, _ := strings.Cut(where, " "); !slices.Contains(searchFiles, file) {
			delete(found, where)
		}
	}
	holdTo(t, []string{"IndexCache.PlacePath (searchindex.go)"}, found, today, "the shared place (Everyone(), Place.Shared, sharedDocs) in search's code",
		"The shared place's docs are one place's among the others: ask the doc's place (PlaceOfDoc) and the place who sees it (Place.Sees), "+
			"and keep its index as every place's is kept, not in a field, key or file of its own.")
}

// A doc is what it is whoever searches: its text, its tokens and its key
// are made once for every reader of its place (taskRefsAsTitles says only
// tasks every reader sees), and kept for all of them. So nothing in
// searchdocs.go names who asks or asks what someone may see; which docs an
// asker's search reads is the index's to say (searchindex.go: SeenBy), and
// what of the results they see is retrieval.go's (DocHider).
func TestADocIsWhatItIsWhoeverSearches(t *testing.T) {
	s := readSource(t)
	if s.files["internal/wiki/searchdocs.go"] == nil {
		t.Fatal("internal/wiki/searchdocs.go isn't there: the test would pass reading nothing")
	}
	ast.Inspect(s.files["internal/wiki/searchdocs.go"], func(n ast.Node) bool {
		if n != nil && (s.named(n, "Asker", "AsUser", "CanSee", "CanSeeTask", "seesTasksAt", "HiddenPage", "HiddenDoc", "DocVisible") ||
			s.of(n, "Req", "User", "Who") || s.of(n, "Place", "member", "Sees", "Own", "Theirs", "Writes")) {
			t.Errorf("%s: searchdocs.go names who asks. A doc is the same for every reader of its place: "+
				"which docs an asker's search reads goes in searchindex.go (DocPlace.SeenBy), what of the results they see in retrieval.go.",
				s.fset.Position(n.Pos()))
		}
		return true
	})
}
