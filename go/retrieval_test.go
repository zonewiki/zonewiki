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
		"internal/search/searchindex.go IndexCache.PlacePath":  1, // its files are in the index folder itself, a group's in a folder there
		"internal/search/searchindex.go IndexCache.startFiles": 1, // every owner's place, to find its index file where PlacePath keeps it
	}
	// The semantic index is a package (go/internal/semantic), which can't
	// name the shared place; semantic.go is what the wiki hands it. Every
	// file of package search is read, a new one too.
	searchFiles := append(packageFilesOnDisk("internal/search"), "internal/web/retrievalweb.go")
	if len(searchFiles) < 7 {
		t.Fatalf("only %q found: the test would pass whatever search's other files name", searchFiles)
	}
	s := readSource(t)
	for _, f := range searchFiles {
		if s.files[f] == nil {
			t.Fatalf("%s isn't read: the test would keep only what the files read say, and pass whatever search's code names", f)
		}
	}
	found := s.outside(nil, func(n ast.Node) bool {
		return s.named(n, "Everyone") || s.of(n, "Place", "Shared") || s.taskfilesEveryone(n) || s.taskfilesReadsEveryone(n)
	})
	for where := range found {
		if file, _, _ := strings.Cut(where, " "); !slices.Contains(searchFiles, file) {
			delete(found, where)
		}
	}
	holdTo(t, []string{"IndexCache.PlacePath (searchindex.go)"}, found, today, "the shared place (Everyone(), Place.Shared) or every owner's tasks (taskfiles.Everyone, the Store's reads that ask no one) in search's code",
		"The shared place's docs are one place's among the others: ask the doc's place (PlaceOfDoc) and who sees the place (Sees), "+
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
	for _, f := range []string{"internal/search/searchdocs.go", "internal/content/taskrecords.go"} {
		if s.files[f] == nil {
			t.Fatalf("%s isn't there: the test would pass reading nothing", f)
		}
		ast.Inspect(s.files[f], func(n ast.Node) bool {
			if n != nil && (s.named(n, "Asker", "AsUser", "CanSee", "CanSeeTask", "SeesTasksAt", "HiddenPage", "HiddenDoc", "DocVisible") ||
				s.of(n, "Req", "User", "Who") || s.of(n, "Access", "Member", "Sees", "Own", "Theirs", "Writes")) {
				t.Errorf("%s: %s names who asks. A doc, and the task record it is made of, is the same for every reader of its place: "+
					"which docs an asker's search reads goes in searchindex.go (DocPlace.SeenBy), what of the results they see in retrieval.go, "+
					"which tasks a reader gets in the readers of tasklogic.go.",
					s.fset.Position(n.Pos()), f)
			}
			return true
		})
	}
}
