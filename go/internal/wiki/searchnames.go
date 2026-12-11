// Search's names the packages above the wiki read through it: the web,
// the tools (mcp) and main name them wiki.X. Search is package search
// (go/internal/search), which Wiki embeds beside content; its methods come
// by promotion. The wiki's own code names package search. Each name here is
// used above the wiki (TestTheWikisForwardedNamesAreUsedAbove).

package wiki

import "zonewiki/internal/search"

// Search's types (package search).
type (
	// DocIndex: package search's DocIndex.
	DocIndex = search.DocIndex
	// IndexCache: package search's IndexCache.
	IndexCache = search.IndexCache
	// SearchDoc: package search's SearchDoc.
	SearchDoc = search.SearchDoc
)

// Search's constants (package search).
const (
	// NotesFilterLimit: package search's NotesFilterLimit.
	NotesFilterLimit = search.NotesFilterLimit
	// SearchLimit: package search's SearchLimit.
	SearchLimit = search.SearchLimit
	// SearchMaxLimit: package search's SearchMaxLimit.
	SearchMaxLimit = search.SearchMaxLimit
	// SearchPageLimit: package search's SearchPageLimit.
	SearchPageLimit = search.SearchPageLimit
)

// Search's functions (package search).
var (
	// BySimilarity: package search's BySimilarity.
	BySimilarity = search.BySimilarity
	// DocMeta: package search's DocMeta.
	DocMeta = search.DocMeta
	// SeesNoTask: package search's SeesNoTask.
	SeesNoTask = search.SeesNoTask
	// TaskStatus: package search's TaskStatus.
	TaskStatus = search.TaskStatus
)
