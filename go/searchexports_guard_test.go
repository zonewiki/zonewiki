package main

import "testing"

// searchNotUsedAbove: the exported names of package search
// (go/internal/search) that no file outside it but a test uses, in
// contentNotUsedAbove's form, each with why it is exported all the same.
var searchNotUsedAbove = map[string]string{
	"Search.TaskSearchDocs": forWebsTests,
	"Search.DropSpace":      "Close 9: the deletion of a space hands it to the spaces' DropSpacePlaces; till then the wiki's test alone does",
	"DocFile":               forSearchsTests, "DocFile.Path": forSearchsTests, "DocIndex.Count": forSearchsTests,
	"DocIndex.Doc": forSearchsTests, "DocIndex.Ix": forSearchsTests, "DocIndex.Search": forSearchsTests,
	"DocKey": forSearchsTests, "DocPlace": forSearchsTests, "DocPlace.SeenBy": forSearchsTests,
	"DocPlace.Tasks": forSearchsTests, "DocSet": forSearchsTests, "DocSet.Base": forSearchsTests,
	"DocSet.Dead": forSearchsTests, "DocSet.Delta": forSearchsTests, "DocSet.Load": forSearchsTests,
	"DocSet.Path": forSearchsTests, "DocSet.Reordered": forSearchsTests, "IndexCache.File": forSearchsTests,
	"IndexCache.Get": forSearchsTests, "IndexCache.Mu": forSearchsTests, "IndexCache.PlacePath": forSearchsTests,
	"IndexCache.Places": forSearchsTests, "IndexCache.View": forSearchsTests, "MaxChanges": forSearchsTests,
	"MetaVersion": forSearchsTests, "PageCache": forSearchsTests, "PerPage": forSearchsTests,
	"PlaceDocs": forSearchsTests, "QueryLogMax": forSearchsTests, "Search.Bm25": forSearchsTests,
	"Search.ChunkDocCache": forSearchsTests, "Search.ChunkDocs": forSearchsTests,
	"Search.ChunkIndexCache": forSearchsTests, "Search.DocFromMeta": forSearchsTests,
	"Search.DocTexts": forSearchsTests, "Search.DocVisible": forSearchsTests, "Search.HiddenDoc": forSearchsTests,
	"Search.NewDocIndex": forSearchsTests, "Search.PageChunks": forSearchsTests, "Search.PageReads": forSearchsTests,
	"Search.PageSearchDocs": forSearchsTests, "Search.PlaceOfDoc": forSearchsTests,
	"Search.ResultTarget": forSearchsTests, "Search.SearchDocCache": forSearchsTests,
	"Search.SearchIndexCache": forSearchsTests, "Search.SearchText": forSearchsTests,
	"Search.SemanticSource": forSearchsTests, "Search.SemanticText": forSearchsTests,
	"Search.TaskDocs": forSearchsTests, "Search.TaskDocs.Docs": forSearchsTests,
	"Search.TaskDocs.Done": forSearchsTests, "Search.TaskDocs.Mu": forSearchsTests, "SearchDoc.File": forSearchsTests,
	"SearchDoc.HasPhrase": forSearchsTests, "SearchDoc.Indexed": forSearchsTests, "SearchDoc.Key": forSearchsTests,
	"SearchDoc.Mtime": forSearchsTests, "SearchDoc.Nth": forSearchsTests, "SearchDoc.Section": forSearchsTests,
	"SearchDoc.SemKey": forSearchsTests, "SearchDoc.TaskRefs": forSearchsTests, "SearchDoc.TaskText": forSearchsTests,
	"SearchDoc.Tk": forSearchsTests, "SearchDoc.Tokens": forSearchsTests, "SectionAnchorOf": forSearchsTests,
	"TextCache": forSearchsTests,
	"DocIndex":  forWebsTests, "DocMeta": forWebsTests, "IndexCache": forWebsTests,
	"DocIndex.Own": forWebsTests, "DocSet.Moved": forWebsTests, "Search.SearchDocs": forWebsTests,
	"queryLogEntry.At": keptInAFile, "queryLogEntry.Q": keptInAFile, "queryLogEntry.Results": keptInAFile,
	"queryLogEntry.Under": keptInAFile,
	"PlaceDocs.DocSet":    anEmbeddedType,
}

// Why an export of searchNotUsedAbove stays one.
const (
	forSearchsTests = "search's own tests use it: they are package search_test (the wiki's external tests, moved down in T1a), which sees exported names alone"
	forWebsTests    = "the web's tests use it, as search.X or on the wiki's Search (wk.Search.X)"
	anEmbeddedType  = "an embedded field, whose name is its type's (DocSet, which search's tests name)"
)

// TestEverySearchExportIsUsedAbove: TestEveryContentExportIsUsedAbove for
// package search: each name it exports is used by a file outside
// go/internal/search that go build takes (the wiki, web, mcp, main), or
// is on searchNotUsedAbove with why.
func TestEverySearchExportIsUsedAbove(t *testing.T) {
	s := readTypedSource(t)
	checkExportsUsedAbove(t, s, s.search, "Search", "internal/search", "searchNotUsedAbove", searchNotUsedAbove)
}
