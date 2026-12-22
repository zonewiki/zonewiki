package main

// searchForDoors: the names declared at package search's top that the doors
// (web, mcp, main, wikitest, and every other package but the wiki and
// search itself) may name as search.X. They are the 11 names the wiki
// forwarded to them as wiki.X (searchnames.go, gone since Wiki holds its
// Search as a named field): the docs and indexes a door or its test reads,
// the limits a search answer keeps to, and pure functions of a result.
// Search's methods and fields aren't listed: a door reaches them on the
// wiki's own Search (wk.Search.X), as it reached them as wk.X before.
var searchForDoors = []string{
	// Types a door is handed by the wiki's search, or its tests read.
	"DocIndex", "IndexCache", "SearchDoc",
	// Why a search is refused, which each door says in its own words.
	"ErrPartUnread",
	// The limits of a search's answer, which the web and the tools keep to.
	"NotesFilterLimit", "SearchLimit", "SearchMaxLimit", "SearchPageLimit",
	// Pure functions of a result or a doc (the eval, the tools, the web).
	"BySimilarity", "DocMeta", "SeesNoTask", "TaskStatus",
}

// searchForTestWikis: names of package search that wikitest alone may name
// besides searchForDoors': RestartSearch empties the caches of a test's
// wiki's Search as a start finds them, and SharedDocs and SharedIn name the
// shared place's docs among an index's places. Values of a cache or a key,
// no limit or lock.
var searchForTestWikis = []string{"DocPlace", "PageCache", "PlaceDocs", "TextCache"}

// searchNotForDoors: the rest of package search's exported top-level names,
// which only the wiki (and search's own code and tests) may name.
var searchNotForDoors = []string{
	// The constructor and the type: a door that made a Search of its own
	// (search.New, or &search.Search{}) would have its own caches and
	// semantic index beside the wiki's, which the wiki's writes don't keep
	// current. A door uses the wiki's, wk.Search, without naming its type.
	"New", "Search",
	// Exported for search's own tests (package search_test): no door
	// names them.
	"DocFile", "DocKey", "DocSet", "MaxChanges", "MetaVersion", "PerPage", "QueryLogMax", "SectionAnchorOf",
	// Values of a cache or a key that wikitest names (searchForTestWikis).
	"DocPlace", "PageCache", "PlaceDocs", "TextCache",
}
